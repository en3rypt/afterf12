package claude

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"deck/internal/agent"
	"deck/internal/model"
)

const (
	maxLabel   = 200 // characters of the label of an "always" choice
	maxChoices = 3   // "always" choices offered for one request

	toolBash     = "Bash"
	toolPlan     = "ExitPlanMode"
	toolQuestion = "AskUserQuestion"

	// noBreak is the line of a diff after a text that ends without a line break.
	// It has no sign, so no line of a file reads the same.
	noBreak = "No line break at the end"
)

// knownFields lists, for each tool with its own view, the fields that view
// says. Any other field, whatever it holds, shows the whole input.
var knownFields = func() map[string][]string {
	command := []string{"command", "description", "timeout", "run_in_background", "dangerouslyDisableSandbox"}
	return map[string][]string{
		toolBash:       command,
		"PowerShell":   command,
		"Monitor":      command,
		"Edit":         {"file_path", "old_string", "new_string", "replace_all"},
		"Write":        {"file_path", "content"},
		"NotebookEdit": {"notebook_path", "new_source", "cell_id", "cell_type", "edit_mode"},
		"Read":         {"file_path", "offset", "limit", "pages"},
		"WebFetch":     {"url", "prompt"},
		"WebSearch":    {"query", "allowed_domains", "blocked_domains"},
		toolPlan:       {"plan", "planFilePath", "allowedPrompts"},
	}
}()

// countPattern is a whole number above 0 that is safe to add to another.
var countPattern = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

// commandTool reports whether a tool runs shell commands.
func commandTool(name string) bool {
	return name == toolBash || name == "PowerShell" || name == "Monitor"
}

// isTrue reports whether the named field is the value true.
func (t toolInput) isTrue(name string) bool { return string(t[name]) == "true" }

// unexpected reports whether the view of the tool would leave something out: a
// field it does not know, or a switch that is neither on nor off.
func (t toolInput) unexpected(tool string) bool {
	known, ok := knownFields[tool]
	if !ok {
		return false
	}
	for name, raw := range t {
		switch {
		case !slices.Contains(known, name):
			return true
		case name == "dangerouslyDisableSandbox" || name == "run_in_background" || name == "replace_all":
			if value := string(raw); value != "true" && value != "false" {
				return true
			}
		}
	}
	return false
}

// words returns a field of text, "" if it is not there or null. It reports false
// if the field is something else.
func (t toolInput) words(name string) (string, bool) {
	if v := string(t[name]); v == "" || v == "null" {
		return "", true
	}
	return t.str(name)
}

// number returns a field that counts something, 0 if it is not there or null. It
// reports false if it is anything but a whole number above 0.
func (t toolInput) number(name string) (int, bool) {
	v := string(t[name])
	if v == "" || v == "null" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && countPattern.MatchString(v)
}

// domains returns a list of domains. It reports false if one of them could read
// as none or as two on a line.
func (t toolInput) domains(name string) ([]string, bool) {
	var list []string
	if v := t[name]; len(v) > 0 && json.Unmarshal(v, &list) != nil {
		return nil, false
	}
	return list, !slices.ContainsFunc(list, func(d string) bool {
		return d == "" || strings.ContainsFunc(d, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	})
}

// permissions returns the permissions that come with a plan, each as the tool
// and what it may do. It reports false if one holds anything else.
func (t toolInput) permissions() ([][2]string, bool) {
	var list []toolInput
	if v := t["allowedPrompts"]; len(v) > 0 && json.Unmarshal(v, &list) != nil {
		return nil, false
	}
	var out [][2]string
	for _, entry := range list {
		tool, _ := entry.str("tool")
		prompt, _ := entry.str("prompt")
		if len(entry) != 2 || tool == "" || prompt == "" {
			return nil, false
		}
		out = append(out, [2]string{tool, prompt})
	}
	return out, true
}

// written is a body and the places in it, in bytes, where a hidden character is
// written out already.
type written struct {
	body   string
	marked []int
}

// line adds a line: label, then the values with ", " between them, none of which
// can start a line of its own.
func (t *written) line(label string, values ...string) {
	t.body += "\n" + label
	for i, v := range values {
		if i > 0 {
			t.body += ", "
		}
		one, at := agent.OneLineAt(v)
		for _, n := range at {
			t.marked = append(t.marked, len(t.body)+n)
		}
		t.body += one
	}
}

// rest adds to t what the view of the tool says after its main text, so that
// every field is read. It reports false if a field holds what no line can say.
func (t toolInput) rest(tool string, to *written) bool {
	switch {
	case commandTool(tool):
		// The description is the reason, and the time limit is in the title.
		_, described := t.words("description")
		_, limited := t.number("timeout")
		return described && limited
	case tool == "Read":
		first, ok1 := t.number("offset")
		count, ok2 := t.number("limit")
		pages, ok3 := t.words("pages")
		switch {
		case first > 0 && count > 0:
			to.line(fmt.Sprintf("Lines %d to %d", first, first+count-1))
		case first > 0:
			to.line(fmt.Sprintf("From line %d", first))
		case count > 0:
			to.line(fmt.Sprintf("Lines 1 to %d", count))
		}
		if pages != "" {
			to.line("Pages ", pages)
		}
		return ok1 && ok2 && ok3
	case tool == "WebFetch":
		prompt, ok := t.words("prompt")
		if prompt != "" {
			to.body += "\nAsks: " + prompt // its lines stand as they are, and the last ones
		}
		return ok
	case tool == "WebSearch":
		only, ok1 := t.domains("allowed_domains")
		not, ok2 := t.domains("blocked_domains")
		if len(only) > 0 {
			to.line("Only from: ", only...)
		}
		if len(not) > 0 {
			to.line("Not from: ", not...)
		}
		return ok1 && ok2
	case tool == toolPlan:
		file, ok1 := t.words("planFilePath")
		allowed, ok2 := t.permissions()
		if file != "" {
			to.line("Plan file: ", file)
		}
		if len(allowed) > 0 {
			to.line("Allowed with this plan:")
		}
		for _, p := range allowed {
			one, at := agent.OneLineAt(p[0])
			to.line("")
			for _, n := range at {
				to.marked = append(to.marked, len(to.body)+n)
			}
			to.body += one + ": "
			one, at = agent.OneLineAt(p[1])
			for _, n := range at {
				to.marked = append(to.marked, len(to.body)+n)
			}
			to.body += one
		}
		return ok1 && ok2
	}
	return true
}

// unshownQuestion reports whether the questions hold a field that the phone does
// not show.
func (t toolInput) unshownQuestion() bool {
	var questions []toolInput
	if json.Unmarshal(t["questions"], &questions) != nil || len(t) != 1 {
		return true
	}
	for _, q := range questions {
		for name := range q {
			if name != "question" && name != "header" && name != "multiSelect" && name != "options" {
				return true
			}
		}
		var options []toolInput
		if v := q["options"]; len(v) > 0 && json.Unmarshal(v, &options) != nil {
			return true
		}
		for _, o := range options {
			for name := range o {
				if name != "label" && name != "description" {
					return true
				}
			}
		}
	}
	return false
}

// lasting says a time limit in ms.
func lasting(ms int) string {
	n, unit := ms, "ms"
	switch {
	case ms%60000 == 0:
		n, unit = ms/60000, "minute"
	case ms%1000 == 0:
		n, unit = ms/1000, "second"
	}
	if unit != "ms" && n != 1 {
		unit += "s"
	}
	return strconv.Itoa(n) + " " + unit
}

// asked keeps the texts of one question as shown and as received.
type asked struct {
	text, shown         string
	multi               bool
	labels, shownLabels []string
}

// toolInput gives access to the fields of a tool_input object.
type toolInput map[string]json.RawMessage

// str returns the named field if it is a string.
func (t toolInput) str(name string) (string, bool) {
	raw := t[name]
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func compactJSON(raw json.RawMessage) []byte {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return nil
	}
	return buf.Bytes()
}

func indentJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	compact := compactJSON(raw)
	if json.Indent(&buf, compact, "", "  ") != nil {
		return string(compact)
	}
	return buf.String()
}

// inputHash identifies a tool call.
func inputHash(tool string, input json.RawMessage) [sha256.Size]byte {
	return sha256.Sum256(append([]byte(tool+"\n"), compactJSON(input)...))
}

// newRequest builds the approval for a permission request and the replies to
// it. It reports false if the request cannot be shown, which leaves it to the
// computer.
func newRequest(in model.HookInput) (agent.Request, bool) {
	var s agent.Shower
	var a model.Approval
	var questionTexts []asked
	var rules map[int]model.PermissionUpdate
	a.Kind = model.KindTool
	a.Tool = s.At(model.PartTitle).ShowLine(in.ToolName)
	a.Cwd = s.At(model.PartFolder).ShowLine(in.Cwd)
	a.Agent = s.At(model.PartAgent).ShowLine(in.AgentType)

	var fields toolInput
	if json.Unmarshal(in.ToolInput, &fields) != nil {
		fields = nil
	}

	var title, body, reason, bodyKind, why string
	// marks are the places in body where a hidden character is written out
	// already, and files the words of its lines that name a file.
	var marks []int
	var files []string
	tap := false
	// incomplete shows the whole input when an expected field is missing, or
	// the view would leave something out. Such a request never gets tier tap.
	incomplete := false
	whole := func() {
		body, bodyKind, incomplete = indentJSON(in.ToolInput), model.BodyJSON, true
		marks, files = nil, nil
	}
	field := func(name, kind string) {
		v, ok := fields.str(name)
		if !ok {
			whole()
			return
		}
		body, bodyKind = v, kind
	}

	command, isString := fields.str("command")
	isCommand := isString && commandTool(in.ToolName)
	if !isCommand {
		command = ""
	}
	switch {
	case in.ToolName == toolQuestion:
		var ok bool
		if a.Questions, questionTexts, ok = questions(fields["questions"], s.At(model.PartQuestion)); !ok {
			return agent.Request{}, false
		}
		a.Kind, title, bodyKind, tap = model.KindQuestion, "Question", model.BodyText, true
	case in.ToolName == toolPlan:
		a.Kind, title, tap, why = model.KindPlan, "Approve this plan", true, model.WhyPlan
		if grants(fields) {
			tap, why = false, model.WhyGrants
		}
		field("plan", model.BodyText)
	case isCommand:
		title, body, bodyKind = "Run a command", command, model.BodyCommand
		reason, _ = fields.str("description")
		tap = in.ToolName == toolBash && safeCommand(in.Cwd, command)
		why = model.WhyListed
		if tap {
			why = model.WhyHarmless
		}
		// Each thing that is set apart from a plain command is in the title.
		background := fields.isTrue("run_in_background")
		switch {
		case fields.isTrue("dangerouslyDisableSandbox"):
			title, tap, why = "Run a command outside the sandbox", false, model.WhySandbox
			if background {
				title += ", in the background"
			}
		case background:
			title = "Run a command in the background"
		}
		if ms, _ := fields.number("timeout"); ms > 0 {
			title += ", for at most " + lasting(ms)
		}
	case commandTool(in.ToolName):
		title = "Use " + in.ToolName
		whole()
	default:
		switch in.ToolName {
		case "Edit":
			title = "Edit a file"
			everyMatch := fields.isTrue("replace_all")
			if everyMatch {
				title = "Edit every match in a file"
			}
			path, ok1 := fields.str("file_path")
			before, ok2 := fields.str("old_string")
			after, ok3 := fields.str("new_string")
			if !ok1 || !ok2 || !ok3 {
				whole()
				break
			}
			shown := shownPath(in.Cwd, path)
			body, bodyKind = editDiff(shown, before, after), model.BodyDiff
			files, marks = []string{model.FileUpdated}, nameAt(shown)
			tap = !everyMatch && safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(in.Cwd, path, tap)
			if everyMatch && why != model.WhyHidden {
				why = model.WhySimple
			}
		case "Write":
			title = "Create a file"
			word := model.FileNew
			path, ok1 := fields.str("file_path")
			content, ok2 := fields.str("content")
			if ok1 && exists(in.Cwd, path) {
				title, word = "Replace a file", model.FileReplaced
			}
			if !ok1 || !ok2 {
				whole()
				break
			}
			shown := shownPath(in.Cwd, path)
			body, bodyKind = addedLines(shown, content), model.BodyDiff
			files, marks = []string{word}, nameAt(shown)
			tap = safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(in.Cwd, path, tap)
		case "NotebookEdit":
			title = "Edit a notebook"
			mode, known := "replace", true
			if _, present := fields["edit_mode"]; present {
				mode, known = fields.str("edit_mode")
			}
			switch mode {
			case "replace":
			case "insert":
				title = "Add a notebook cell"
			case "delete":
				title = "Delete a notebook cell"
			default:
				known = false
			}
			path, ok1 := fields.str("notebook_path")
			source, ok2 := fields.str("new_source")
			if mode == "delete" {
				// The removed cell has no new text, so one that is given is not shown.
				given, ok := fields.words("new_source")
				source, ok2 = "", ok && given == ""
			}
			cellType, ok3 := fields.words("cell_type")
			id, isID := fields.str("cell_id")
			if _, present := fields["cell_id"]; present && !isID {
				known = false
			}
			if !known || !ok1 || !ok2 || !ok3 || cellType != "" && cellType != "code" && cellType != "markdown" {
				whole()
				break
			}
			shown := shownPath(in.Cwd, path)
			header := addedLines(shown, "")
			added := strings.TrimPrefix(addedLines(shown, source), header)
			files, marks = []string{model.FileUpdated}, nameAt(shown)
			if id != "" {
				header += "\n cell "
				cell, at := agent.OneLineAt(id)
				for _, i := range at {
					marks = append(marks, len(header)+i)
				}
				header += cell
			}
			if cellType != "" {
				header += "\n Cell: " + cellType
			}
			body, bodyKind = header+added, model.BodyDiff
			why = model.WhySimple
			if !plainName(path) {
				why = model.WhyHidden
			}
		case "Read":
			title = "Read a file"
			field("file_path", model.BodyText)
			path, ok := fields.str("file_path")
			if ok {
				body, marks = agent.OneLineAt(body)
			}
			tap = safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(in.Cwd, path, tap)
		case "Glob", "Grep":
			title, body, bodyKind = "Search files", indentJSON(in.ToolInput), model.BodyJSON
			if !fields.search(in.ToolName) {
				whole()
				break
			}
			tap = optionalPathSafe(in.Cwd, fields, "path") && searchPatternSafe(in.ToolName, fields)
			why = model.WhyInside
			if !tap {
				why = searchWhy(in.Cwd, in.ToolName, fields)
			}
		case "WebFetch":
			title, why = "Open a web page", model.WhyWeb
			field("url", model.BodyText)
			if _, ok := fields.str("url"); ok {
				body, marks = agent.OneLineAt(body)
			}
		case "WebSearch":
			title, tap, why = "Search the web", true, model.WhySearch
			field("query", model.BodyText)
			// A query of several lines could write the lines about its domains.
			if _, ok := fields.str("query"); ok {
				body, marks = agent.OneLineAt(body)
			}
		default:
			title, why = "Use "+in.ToolName, model.WhyUnknown
			if rest, ok := strings.CutPrefix(in.ToolName, "mcp__"); ok {
				why = model.WhyService
				if server, tool, ok := strings.Cut(rest, "__"); ok {
					title = "Use " + server + ": " + tool
				}
			}
			body, bodyKind = indentJSON(in.ToolInput), model.BodyJSON
		}
	}

	// Approving sends the input back as it is, so nothing of it is left unseen:
	// what the view can't say shows the whole input.
	unsaid := fields.unexpected(in.ToolName) || agent.Repeats(in.ToolInput) ||
		in.ToolName == toolQuestion && fields.unshownQuestion()
	if !unsaid && !incomplete {
		view := written{body, marks}
		if fields.rest(in.ToolName, &view) {
			body, marks = view.body, view.marked
		} else {
			unsaid = true
		}
	}
	if unsaid {
		whole()
	}
	if incomplete {
		why = model.WhyUnknown
	}

	a.Title = s.At(model.PartTitle).ShowLine(title)
	a.Body = s.At(model.PartBody).ShowBody(body, marks...)
	a.BodyKind = bodyKind
	a.Reason = s.At(model.PartReason).Show(reason)
	a.Raw, a.Files = incomplete, files
	if a.Kind == model.KindTool {
		a.Always, rules = alwaysChoices(in, command, s.At(model.PartRule))
	}

	a.Truncated, a.Cut, a.Hidden = s.Cut, s.Parts, s.Hidden
	if a.Truncated {
		a.Always, rules = nil, nil
	}
	a.Tier = model.TierHold
	if tap && !incomplete && !a.Truncated {
		a.Tier = model.TierTap
	}
	if !a.Truncated {
		a.Why = why
	}
	return replies(a, in.ToolInput, questionTexts, rules), true
}

// replies returns the request for a, with what Claude is told for each answer.
func replies(a model.Approval, input json.RawMessage, questionTexts []asked, rules map[int]model.PermissionUpdate) agent.Request {
	plan := a.Kind == model.KindPlan
	return agent.Request{
		Approval: a,
		Allow: func() []byte {
			if plan {
				return allowReply(nil, input)
			}
			return allowReply(nil, nil)
		},
		Always: func(index int) ([]byte, bool) {
			rule, ok := rules[index]
			if !ok {
				return nil, false
			}
			return allowReply([]model.PermissionUpdate{rule}, nil), true
		},
		Answer: func(answers map[string]string) ([]byte, bool) {
			out, ok := matchAnswers(questionTexts, answers)
			if !ok {
				return nil, false
			}
			return answerReply(input, out), true
		},
		Deny: func(message string, stop bool) []byte {
			if message == "" {
				switch a.Kind {
				case model.KindPlan:
					message = "Keep planning"
				case model.KindQuestion:
					message = "The user skipped this question"
				default:
					message = "Denied from phone"
				}
			}
			return denyReply(message, stop)
		},
	}
}

// questions reads the questions of AskUserQuestion.
func questions(raw json.RawMessage, s *agent.Shower) (model.List[model.Question], []asked, bool) {
	var in []struct {
		Question string `json:"question"`
		Header   string `json:"header"`
		Multi    bool   `json:"multiSelect"`
		Options  []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in) == 0 {
		return nil, nil, false
	}
	var out model.List[model.Question]
	var keep []asked
	for _, q := range in {
		view := model.Question{Question: s.Show(q.Question), Header: s.Show(q.Header), Multi: q.Multi}
		k := asked{text: q.Question, shown: view.Question, multi: q.Multi}
		for _, o := range q.Options {
			opt := model.Option{Label: s.Show(o.Label), Description: s.Show(o.Description)}
			view.Options = append(view.Options, opt)
			k.labels = append(k.labels, o.Label)
			k.shownLabels = append(k.shownLabels, opt.Label)
		}
		out = append(out, view)
		keep = append(keep, k)
	}
	return out, keep, true
}

// matchAnswers checks the answers of a phone, which saw the shown texts, and
// returns them with the texts Claude sent.
func matchAnswers(questions []asked, answers map[string]string) (map[string]string, bool) {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, q := range questions {
		value, ok := answers[q.shown]
		if !ok {
			return nil, false
		}
		seen[q.shown] = true
		var picked []int
		if q.multi {
			picked, ok = splitChoices(q.shownLabels, value, 0)
		} else {
			i := slices.Index(q.shownLabels, value)
			picked, ok = []int{i}, i >= 0
		}
		if !ok {
			return nil, false
		}
		labels := make([]string, len(picked))
		for n, i := range picked {
			labels[n] = q.labels[i]
		}
		out[q.text] = strings.Join(labels, ", ")
	}
	if len(answers) != len(seen) {
		return nil, false
	}
	return out, true
}

// splitChoices reads value as labels from position from onwards, in order,
// joined by ", ".
func splitChoices(labels []string, value string, from int) ([]int, bool) {
	for i := from; i < len(labels); i++ {
		if value == labels[i] {
			return []int{i}, true
		}
		if rest, ok := strings.CutPrefix(value, labels[i]+", "); ok {
			if more, ok := splitChoices(labels, rest, i+1); ok {
				return append([]int{i}, more...), true
			}
		}
	}
	return nil, false
}

// alwaysChoices returns the suggestions that may be offered, and for each the
// rule that is sent back. command is that of the request, if it has one.
func alwaysChoices(in model.HookInput, command string, s *agent.Shower) (model.List[model.AlwaysChoice], map[int]model.PermissionUpdate) {
	var choices model.List[model.AlwaysChoice]
	rules := map[int]model.PermissionUpdate{}
suggestions:
	for i, u := range in.Suggestions {
		var label string
		var rule model.PermissionUpdate
		switch {
		case u.Type == "addRules" && u.Behavior == "allow" && len(u.Rules) > 0:
			offered := make([]model.PermissionRule, len(u.Rules))
			names := make([]string, len(u.Rules))
			for n, r := range u.Rules {
				var ok bool
				if offered[n], ok = offeredRule(r, in.ToolName, command); !ok {
					continue suggestions
				}
				names[n] = ruleLabel(offered[n], in.ToolName)
			}
			label = strings.Join(names, ", ")
			rule = model.PermissionUpdate{Type: u.Type, Rules: offered, Behavior: u.Behavior}
		case u.Type == "setMode" && u.Mode == "acceptEdits":
			label = "file edits, and commands such as mv and cp"
			rule = model.PermissionUpdate{Type: u.Type, Mode: u.Mode}
		default:
			continue
		}
		// A rule too long to read on the phone is not offered, and neither is a
		// second one that reads the same.
		label = s.ShowLine(label)
		if utf8.RuneCountInString(label) > maxLabel || len(choices) == maxChoices ||
			slices.ContainsFunc(choices, func(c model.AlwaysChoice) bool { return c.Label == label }) {
			continue
		}
		rule.Destination = "session"
		rules[i] = rule
		choices = append(choices, model.AlwaysChoice{Index: i, Label: label})
	}
	return choices, rules
}

// offeredRule returns the rule that may be offered for r, or false. A rule for
// commands allows exactly one command: with an open end it would allow options
// that nobody has read, such as "make test -f other.mk". So a rule that ends in
// "*" is replaced by the command of this request, if that is a plain one.
func offeredRule(r model.PermissionRule, tool, command string) (model.PermissionRule, bool) {
	if !commandTool(r.ToolName) {
		return r, !broadRule(r)
	}
	content := strings.TrimSpace(r.RuleContent)
	if content == "" {
		return r, false
	}
	if !strings.Contains(content, "*") {
		return r, true
	}
	prefix, ok := strings.CutSuffix(content, " *")
	if !ok {
		prefix, ok = strings.CutSuffix(content, ":*")
	}
	if !ok || r.ToolName != tool || !all(strings.Split(command, " "), plainToken.MatchString) ||
		command != prefix && !strings.HasPrefix(command, prefix+" ") {
		return r, false
	}
	r.RuleContent = command
	return r, true
}

// ruleLabel is how a rule is shown. tool is the tool of the request: a rule for
// another one names it.
func ruleLabel(r model.PermissionRule, tool string) string {
	switch {
	case r.RuleContent == "":
		return "every " + r.ToolName + " call"
	case r.ToolName == tool:
		return r.RuleContent
	}
	return r.ToolName + " " + r.RuleContent
}

// broadRule reports whether a rule for a tool that runs no commands allows too
// much to be offered.
func broadRule(r model.PermissionRule) bool {
	if r.RuleContent == "" {
		if r.ToolName == "WebSearch" {
			return false
		}
		rest, ok := strings.CutPrefix(r.ToolName, "mcp__")
		server, tool, cut := strings.Cut(rest, "__")
		return !ok || !cut || server == "" || tool == "" || strings.Contains(r.ToolName, "*")
	}
	return strings.Contains(r.RuleContent, "*") && !folderRule(r.RuleContent)
}

// folderRule reports whether content names all of one folder, as "src/**", and
// that folder is neither the home folder nor above it.
func folderRule(content string) bool {
	folder, ok := strings.CutSuffix(content, "/**")
	if !ok || strings.ContainsAny(folder, "*?[") || slices.Contains(strings.Split(folder, "/"), "..") {
		return false
	}
	if absolute, ok := strings.CutPrefix(folder, "//"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		// The disk makes no difference between upper and lower case.
		_, above := relInside(strings.ToLower(filepath.Clean("/"+absolute)), strings.ToLower(home))
		return !above
	}
	folder = filepath.Clean(folder)
	return folder != "." && folder != "/" && folder != "~"
}

// plainName reports whether a name is shown as it is. One with a hidden
// character needs a hold, wherever the file is.
func plainName(path string) bool { return agent.OneLine(path) == path }

// pathWhy says why a request about one file takes a tap or a hold.
func pathWhy(cwd, path string, tap bool) string {
	switch {
	case !plainName(path):
		return model.WhyHidden
	case tap:
		return model.WhyInside
	}
	return placeWhy(cwd, path)
}

// nameAt is where the name on the first line of a diff has a character written
// out, in bytes.
func nameAt(path string) []int {
	_, at := agent.OneLineAt(path)
	for i := range at {
		at[i] += len("@ ")
	}
	return at
}

// shownPath is path relative to cwd if it is inside cwd, else path itself. A
// path that cleaning would change, as Rel does, is shown as it came.
func shownPath(cwd, path string) string {
	rel, err := filepath.Rel(cwd, path)
	if err != nil || path != filepath.Clean(path) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}

func exists(cwd, path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	_, err := os.Stat(path)
	return err == nil
}

// lines splits s, which may end with a newline.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func addedLines(path, content string) string {
	out := []string{"@ " + agent.OneLine(path)}
	for _, l := range lines(content) {
		out = append(out, "+"+l)
	}
	if unended(content) {
		out = append(out, noBreak)
	}
	return strings.Join(out, "\n")
}

// unended reports whether s has a last line that no line break ends.
func unended(s string) bool { return s != "" && !strings.HasSuffix(s, "\n") }

// editDiff shows the replacement of before by after: every line of both, as what
// stays says which place of the file is meant. A side that ends without a line
// break says so where that tells something: where the other side ends with one,
// or is empty. Two sides that end alike change no line break.
func editDiff(path, before, after string) string {
	a, b := lines(before), lines(after)
	openA, openB := unended(before), unended(after)
	// Then the last lines differ, whatever their words: neither may stand as one
	// that stays.
	differ := before != "" && after != "" && openA != openB
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] && !(differ && (head == len(a)-1 || head == len(b)-1)) {
		head++
	}
	tail := 0
	for !differ && tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	out := []string{"@ " + agent.OneLine(path)}
	add := func(prefix string, ls []string) {
		for _, l := range ls {
			out = append(out, prefix+l)
		}
	}
	add(" ", a[:head])
	add("-", a[head:len(a)-tail])
	if openA && (differ || after == "") {
		out = append(out, noBreak)
	}
	add("+", b[head:len(b)-tail])
	if openB && (differ || before == "") {
		out = append(out, noBreak)
	}
	add(" ", a[len(a)-tail:])
	return strings.Join(out, "\n")
}
