package claude

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"deck/internal/agent"
	"deck/internal/model"
)

const (
	maxContext = 3   // unchanged lines on each side of a diff
	maxLabel   = 200 // characters of the label of an "always" choice
	maxChoices = 3   // "always" choices offered for one request

	toolBash     = "Bash"
	toolPlan     = "ExitPlanMode"
	toolQuestion = "AskUserQuestion"
)

// knownFields lists, for each tool with its own view, the fields that view
// takes into account. Any other field that holds something shows the whole
// input.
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

var zeroNumber = regexp.MustCompile(`^-?0(\.0+)?([eE][+-]?[0-9]+)?$`)

// commandTool reports whether a tool runs shell commands.
func commandTool(name string) bool {
	return name == toolBash || name == "PowerShell" || name == "Monitor"
}

// isTrue reports whether the named field is the value true.
func (t toolInput) isTrue(name string) bool { return string(t[name]) == "true" }

// unexpected reports whether the view of the tool would leave something out: a
// field it does not know holds something, or a field it acts on has another
// type than it should.
func (t toolInput) unexpected(tool string) bool {
	known, ok := knownFields[tool]
	if !ok {
		return false
	}
	for name, raw := range t {
		value := string(compactJSON(raw))
		switch {
		case !slices.Contains(known, name):
			switch value {
			case "null", "false", `""`, "[]", "{}":
			default:
				if !zeroNumber.MatchString(value) {
					return true
				}
			}
		case name == "dangerouslyDisableSandbox" || name == "run_in_background" || name == "replace_all":
			if value != "true" && value != "false" {
				return true
			}
		case name == "edit_mode" || name == "cell_id":
			if _, ok := t.str(name); !ok {
				return true
			}
		}
	}
	return false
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
	// written are the places in body where a hidden character is written out
	// already, and files the words of its lines that name a file.
	var written []int
	var files []string
	tap := false
	// incomplete shows the whole input when an expected field is missing, or
	// the view would leave something out. Such a request never gets tier tap.
	incomplete := false
	whole := func() {
		body, bodyKind, incomplete = indentJSON(in.ToolInput), model.BodyJSON, true
		written, files = nil, nil
	}
	field := func(name, kind string) {
		v, ok := fields.str(name)
		if !ok {
			whole()
			return
		}
		body, bodyKind = v, kind
	}

	command, isCommand := fields.str("command")
	isCommand = isCommand && commandTool(in.ToolName)
	switch {
	case in.ToolName == toolQuestion:
		var ok bool
		if a.Questions, questionTexts, ok = questions(fields["questions"], s.At(model.PartQuestion)); !ok {
			return agent.Request{}, false
		}
		a.Kind, title, bodyKind, tap = model.KindQuestion, "Question", model.BodyText, true
	case in.ToolName == toolPlan:
		a.Kind, title, tap, why = model.KindPlan, "Approve this plan", true, model.WhyPlan
		field("plan", model.BodyText)
	case isCommand:
		title, body, bodyKind = "Run a command", command, model.BodyCommand
		reason, _ = fields.str("description")
		tap = in.ToolName == toolBash && safeCommand(in.Cwd, command)
		why = model.WhyListed
		if tap {
			why = model.WhyHarmless
		}
		switch {
		case fields.isTrue("dangerouslyDisableSandbox"):
			title, tap, why = "Run a command outside the sandbox", false, model.WhySandbox
		case fields.isTrue("run_in_background"):
			title = "Run a command in the background"
		}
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
			files, written = []string{model.FileUpdated}, nameAt(shown)
			tap = !everyMatch && safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(path, tap)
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
			files, written = []string{word}, nameAt(shown)
			tap = safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(path, tap)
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
				source, ok2 = "", true // the removed cell has no new text
			}
			if !known || !ok1 || !ok2 {
				whole()
				break
			}
			shown := shownPath(in.Cwd, path)
			header := addedLines(shown, "")
			added := strings.TrimPrefix(addedLines(shown, source), header)
			files, written = []string{model.FileUpdated}, nameAt(shown)
			if id, ok := fields.str("cell_id"); ok && id != "" {
				header += "\n cell "
				cell, at := agent.OneLineAt(id)
				for _, i := range at {
					written = append(written, len(header)+i)
				}
				header += cell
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
				body, written = agent.OneLineAt(body)
			}
			tap = safePath(in.Cwd, path) && plainName(path)
			why = pathWhy(path, tap)
		case "Glob", "Grep":
			title, body, bodyKind = "Search files", indentJSON(in.ToolInput), model.BodyJSON
			tap = fields != nil && optionalPathSafe(in.Cwd, fields, "path") && searchPatternSafe(in.ToolName, fields)
			why = model.WhyOutside
			if tap {
				why = model.WhyInside
			}
		case "WebFetch":
			title, why = "Open a web page", model.WhyWeb
			field("url", model.BodyText)
			if _, ok := fields.str("url"); ok {
				body, written = agent.OneLineAt(body)
			}
		case "WebSearch":
			title, tap, why = "Search the web", true, model.WhySearch
			field("query", model.BodyText)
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

	if fields.unexpected(in.ToolName) {
		whole()
	}
	if incomplete {
		why = model.WhyUnknown
	}

	a.Title = s.At(model.PartTitle).ShowLine(title)
	a.Body = s.At(model.PartBody).ShowBody(body, written...)
	a.BodyKind = bodyKind
	a.Reason = s.At(model.PartReason).Show(reason)
	a.Raw, a.Files = incomplete, files
	if a.Kind == model.KindTool {
		a.Always, rules = alwaysChoices(in, command, s.At(""))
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
func pathWhy(path string, tap bool) string {
	switch {
	case !plainName(path):
		return model.WhyHidden
	case tap:
		return model.WhyInside
	}
	return model.WhyOutside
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

// shownPath is path relative to cwd if it is inside cwd, else path itself.
func shownPath(cwd, path string) string {
	rel, err := filepath.Rel(cwd, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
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
	return strings.Join(out, "\n")
}

// editDiff shows the replacement of before by after.
func editDiff(path, before, after string) string {
	a, b := lines(before), lines(after)
	// If only one side ends with a newline, keep that difference visible.
	endsA, endsB := strings.HasSuffix(before, "\n"), strings.HasSuffix(after, "\n")
	if before != "" && after != "" && endsA != endsB {
		a, b = strings.Split(before, "\n"), strings.Split(after, "\n")
	}
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	out := []string{"@ " + agent.OneLine(path)}
	add := func(prefix string, ls []string) {
		for _, l := range ls {
			out = append(out, prefix+l)
		}
	}
	add(" ", a[head-min(head, maxContext):head])
	add("-", a[head:len(a)-tail])
	add("+", b[head:len(b)-tail])
	add(" ", a[len(a)-tail:len(a)-tail+min(tail, maxContext)])
	return strings.Join(out, "\n")
}
