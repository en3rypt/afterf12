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
	a.Tool = s.Show(in.ToolName)
	a.Cwd = s.Show(in.Cwd)
	a.Agent = s.Show(in.AgentType)

	var fields toolInput
	if json.Unmarshal(in.ToolInput, &fields) != nil {
		fields = nil
	}

	var title, body, reason, bodyKind string
	tap := false
	// incomplete shows the whole input when an expected field is missing, or
	// the view would leave something out. Such a request never gets tier tap.
	incomplete := false
	whole := func() {
		body, bodyKind, incomplete = indentJSON(in.ToolInput), model.BodyJSON, true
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
		if a.Questions, questionTexts, ok = questions(fields["questions"], &s); !ok {
			return agent.Request{}, false
		}
		a.Kind, title, bodyKind, tap = model.KindQuestion, "Question", model.BodyText, true
	case in.ToolName == toolPlan:
		a.Kind, title, tap = model.KindPlan, "Approve this plan", true
		field("plan", model.BodyText)
	case isCommand:
		title, body, bodyKind = "Run a command", command, model.BodyCommand
		reason, _ = fields.str("description")
		tap = in.ToolName == toolBash && safeCommand(in.Cwd, command)
		switch {
		case fields.isTrue("dangerouslyDisableSandbox"):
			title, tap = "Run a command outside the sandbox", false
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
			body, bodyKind = editDiff(shownPath(in.Cwd, path), before, after), model.BodyDiff
			tap = !everyMatch && safePath(in.Cwd, path)
		case "Write":
			title = "Create a file"
			path, ok1 := fields.str("file_path")
			content, ok2 := fields.str("content")
			if ok1 && exists(in.Cwd, path) {
				title = "Replace a file"
			}
			if !ok1 || !ok2 {
				whole()
				break
			}
			body, bodyKind = addedLines(shownPath(in.Cwd, path), content), model.BodyDiff
			tap = safePath(in.Cwd, path)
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
			header := addedLines(shownPath(in.Cwd, path), "")
			added := strings.TrimPrefix(addedLines(shownPath(in.Cwd, path), source), header)
			if id, ok := fields.str("cell_id"); ok && id != "" {
				header += "\n cell " + id
			}
			body, bodyKind = header+added, model.BodyDiff
		case "Read":
			title = "Read a file"
			field("file_path", model.BodyText)
			path, _ := fields.str("file_path")
			tap = safePath(in.Cwd, path)
		case "Glob", "Grep":
			title, body, bodyKind = "Search files", indentJSON(in.ToolInput), model.BodyJSON
			tap = fields != nil && optionalPathSafe(in.Cwd, fields, "path") && searchPatternSafe(in.ToolName, fields)
		case "WebFetch":
			title = "Open a web page"
			field("url", model.BodyText)
		case "WebSearch":
			title, tap = "Search the web", true
			field("query", model.BodyText)
		default:
			title = "Use " + in.ToolName
			if rest, ok := strings.CutPrefix(in.ToolName, "mcp__"); ok {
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

	a.Title = s.Show(title)
	a.Body = s.ShowBody(body)
	a.BodyKind = bodyKind
	a.Reason = s.Show(reason)
	if a.Kind == model.KindTool {
		a.Always, rules = alwaysChoices(in.Suggestions, &s)
	}

	a.Truncated = s.Cut
	if a.Truncated {
		a.Always, rules = nil, nil
	}
	a.Tier = model.TierHold
	if tap && !incomplete && !a.Truncated {
		a.Tier = model.TierTap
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
// rule that is sent back.
func alwaysChoices(suggestions []model.PermissionUpdate, s *agent.Shower) (model.List[model.AlwaysChoice], map[int]model.PermissionUpdate) {
	var choices model.List[model.AlwaysChoice]
	rules := map[int]model.PermissionUpdate{}
	for i, u := range suggestions {
		var label string
		var rule model.PermissionUpdate
		switch {
		case u.Type == "addRules" && u.Behavior == "allow" && len(u.Rules) > 0 &&
			!slices.ContainsFunc(u.Rules, broadRule):
			names := make([]string, len(u.Rules))
			for n, r := range u.Rules {
				names[n] = r.RuleContent
				if r.RuleContent == "" {
					names[n] = "every " + r.ToolName + " call"
				}
			}
			label = strings.Join(names, ", ")
			rule = model.PermissionUpdate{Type: u.Type, Rules: u.Rules, Behavior: u.Behavior}
		case u.Type == "setMode" && u.Mode == "acceptEdits":
			label = "file edits, and commands such as mv and cp"
			rule = model.PermissionUpdate{Type: u.Type, Mode: u.Mode}
		default:
			continue
		}
		// A rule too long to read on the phone is not offered.
		label = s.Show(label)
		if utf8.RuneCountInString(label) > maxLabel || len(choices) == maxChoices {
			continue
		}
		rule.Destination = "session"
		rules[i] = rule
		choices = append(choices, model.AlwaysChoice{Index: i, Label: label})
	}
	return choices, rules
}

// Commands whose arguments say what really runs, so a rule that leaves those
// open allows nearly anything.
var openCommands = strings.Fields(`bash sh zsh fish dash pwsh powershell cmd python python3 node deno ruby perl php
	osascript sudo doas env xargs eval exec command nohup time ssh npx bunx uvx pipx find awk sed curl wget docker kubectl`)

// broadRule reports whether a rule allows too much to be offered.
func broadRule(r model.PermissionRule) bool {
	content := r.RuleContent
	if commandTool(r.ToolName) {
		content = strings.TrimSpace(content)
		if content == "" {
			return true
		}
		if !strings.Contains(content, "*") {
			return false
		}
		// Only one "*", at the end, after at least two words.
		prefix, ok := strings.CutSuffix(content, " *")
		if !ok {
			prefix, ok = strings.CutSuffix(content, ":*")
		}
		words := strings.Split(prefix, " ")
		return !ok || len(words) < 2 || slices.Contains(openCommands, words[0]) ||
			!all(words, plainToken.MatchString)
	}
	switch content {
	case "":
		if r.ToolName == "WebSearch" {
			return false
		}
		rest, ok := strings.CutPrefix(r.ToolName, "mcp__")
		server, tool, cut := strings.Cut(rest, "__")
		return !ok || !cut || server == "" || tool == "" || strings.Contains(r.ToolName, "*")
	case "*", "**", "/**", "//**", "~/**", "domain:*":
		return true
	}
	return false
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
	out := []string{"@ " + path}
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
	out := []string{"@ " + path}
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
