// Package hookfile adds an agent's hooks to a JSON file and removes them again.
// The file is one the caller names, with the hooks in its "hooks" member. All
// other bytes are left as they are.
package hookfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ErrChanged means the file is no longer the one the plan was made from.
var ErrChanged = errors.New("The settings file changed. Show the plan again.")

// permissionEvent is the event whose handlers answer permission prompts.
const permissionEvent = "PermissionRequest"

// Event is one hook to add.
type Event struct {
	Name, Matcher, Command, Status string // Matcher and Status are left out when empty
	Timeout                        int    // seconds
	Async                          bool   // the agent doesn't wait for the command
	Rewake                         bool   // runs in the background; exit code 2 wakes the agent
}

// Plan is a change to a settings file that has not been made yet.
type Plan struct {
	Path          string
	Before, After []byte
	Added         []string // the events that get a handler, each named once
	Foreign       []string // other tools that answer permission prompts
}

type hookGroup struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []hookHandler `json:"hooks"`
}

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	Status  string `json:"statusMessage,omitempty"`
	Async   bool   `json:"async,omitempty"`
	Rewake  bool   `json:"asyncRewake,omitempty"`
}

// PlanInstall works out how the file at path changes when events are added.
// mark is a text that every command of events holds and no other tool's does;
// handlers that hold it are ours and are replaced. It writes nothing.
func PlanInstall(path, mark string, events []Event) (Plan, error) {
	before, err := readSettings(path)
	if err != nil {
		return Plan{}, err
	}
	doc := document(before)
	root, err := parseSettings(doc)
	if err != nil {
		return Plan{}, err
	}
	_, foreign := inspect(doc, root, mark)
	after, err := addHooks(doc, mark, events)
	if err != nil {
		return Plan{}, err
	}
	var added []string
	for _, e := range events {
		if !slices.Contains(added, e.Name) {
			added = append(added, e.Name)
		}
	}
	return Plan{Path: path, Before: before, After: after, Added: added, Foreign: foreign}, nil
}

// Install makes the planned change and returns the path of the backup, which is
// "" if there was no file.
func Install(p Plan) (backup string, err error) {
	return writeSettings(p.Path, p.Before, p.After)
}

// Uninstall removes our handlers from the file at path and says how many there
// were.
func Uninstall(path, mark string) (removed int, err error) {
	before, err := readSettings(path)
	if err != nil {
		return 0, err
	}
	after, removed, err := removeHooks(document(before), mark)
	if err != nil || removed == 0 {
		return 0, err
	}
	if _, err := writeSettings(path, before, after); err != nil {
		return 0, err
	}
	return removed, nil
}

// Status says whether any of our handlers is in the file at path, and which
// other tools answer permission prompts.
func Status(path, mark string) (installed bool, foreign []string, err error) {
	before, err := readSettings(path)
	if err != nil {
		return false, nil, err
	}
	doc := document(before)
	root, err := parseSettings(doc)
	if err != nil {
		return false, nil, err
	}
	installed, foreign = inspect(doc, root, mark)
	return installed, foreign, nil
}

// Has says whether one of our handlers in the file at path holds text in its
// command. text is a part that no other tool's command holds, as a mark is.
func Has(path, text string) (bool, error) {
	found, _, err := Status(path, text)
	return found, err
}

// readSettings returns the file's bytes, or nil if there is no file.
func readSettings(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// document treats a missing or empty file as an empty object.
func document(data []byte) []byte {
	if len(bytes.TrimSpace(data)) == 0 {
		return []byte("{}\n")
	}
	return data
}

// parseSettings parses data and checks that the root is an object, hooks an
// object and each event an array.
func parseSettings(data []byte) (*node, error) {
	root, err := parseJSON(data)
	if err != nil {
		return nil, err
	}
	if root.kind != '{' {
		return nil, ErrShape
	}
	hooks := root.get("hooks")
	if hooks == nil {
		return root, nil
	}
	if hooks.kind != '{' {
		return nil, ErrShape
	}
	for _, event := range hooks.items {
		if event.val.kind != '[' {
			return nil, ErrShape
		}
	}
	return root, nil
}

// handlersOf returns the handler array of a group, or nil.
func handlersOf(group *node) *node {
	if handlers := group.get("hooks"); handlers != nil && handlers.kind == '[' {
		return handlers
	}
	return nil
}

// text returns the string member key of a handler, or "".
func text(data []byte, handler *node, key string) string {
	var s string
	if v := handler.get(key); v != nil && v.kind == '"' {
		// The value is a valid JSON string, so this cannot fail.
		_ = json.Unmarshal(data[v.start:v.end], &s)
	}
	return s
}

func isOurs(data []byte, handler *node, mark string) bool {
	return strings.Contains(text(data, handler, "command"), mark)
}

// inspect reports whether one of our handlers is present and names the other
// handlers on permission requests.
func inspect(data []byte, root *node, mark string) (installed bool, foreign []string) {
	hooks := root.get("hooks")
	if hooks == nil {
		return false, nil
	}
	for _, event := range hooks.items {
		if hooks.get(event.key) != event.val {
			continue // a later member of the same name replaces this one
		}
		for _, group := range event.val.items {
			handlers := handlersOf(group.val)
			if handlers == nil {
				continue
			}
			for _, h := range handlers.items {
				switch {
				case isOurs(data, h.val, mark):
					installed = true
				case event.key == permissionEvent:
					if name := foreignName(data, h.val); !slices.Contains(foreign, name) {
						foreign = append(foreign, name)
					}
				}
			}
		}
	}
	return installed, foreign
}

// foreignName names the tool behind a handler without giving away its command.
func foreignName(data []byte, handler *node) string {
	if bytes.Contains(data[handler.start:handler.end], []byte("logi-")) {
		return "Logi Options+"
	}
	kind := text(data, handler, "type")
	if kind == "http" {
		if u, err := url.Parse(text(data, handler, "url")); err == nil && u.Host != "" {
			return u.Host
		}
	} else if word := commandWord(text(data, handler, "command")); word != "" {
		return filepath.Base(word)
	}
	if kind != "" {
		return kind
	}
	return "Another tool"
}

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// commandWord returns the first word of a shell command, without quotes. Leading
// variable assignments are skipped, because their values may be secrets.
func commandWord(command string) string {
	rest := command
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		if rest == "" {
			return ""
		}
		var word strings.Builder
		var quote byte
		i := 0
		for ; i < len(rest); i++ {
			c := rest[i]
			if quote == 0 && strings.IndexByte(" \t\r\n;&|<>()", c) >= 0 {
				break
			}
			switch {
			case c == quote:
				quote = 0
			case quote == 0 && (c == '\'' || c == '"'):
				quote = c
			case quote != '\'' && c == '\\' && i+1 < len(rest):
				i++
				word.WriteByte(rest[i])
			default:
				word.WriteByte(c)
			}
		}
		if !assignment.MatchString(rest[:i]) {
			return word.String()
		}
		rest = rest[i:]
	}
}

// addHooks removes our old handlers, then appends one group per event.
func addHooks(doc []byte, mark string, events []Event) ([]byte, error) {
	style := layoutOf(doc)
	doc, _, err := removeHooks(doc, mark)
	if err != nil {
		return nil, err
	}
	root, err := parseSettings(doc)
	if err != nil {
		return nil, err
	}
	if root.get("hooks") == nil {
		if doc, err = appendItem(doc, root, 0, style, "hooks", []byte("{}")); err != nil {
			return nil, err
		}
	}
	for _, e := range events {
		if root, err = parseSettings(doc); err != nil {
			return nil, err
		}
		hooks := root.get("hooks")
		if hooks.get(e.Name) == nil {
			if doc, err = appendItem(doc, hooks, 1, style, e.Name, []byte("[]")); err != nil {
				return nil, err
			}
			if root, err = parseSettings(doc); err != nil {
				return nil, err
			}
			hooks = root.get("hooks")
		}
		group, err := encode(hookGroup{Matcher: e.Matcher, Hooks: []hookHandler{
			{Type: "command", Command: e.Command, Timeout: e.Timeout, Status: e.Status, Async: e.Async, Rewake: e.Rewake},
		}})
		if err != nil {
			return nil, err
		}
		if doc, err = appendItem(doc, hooks.get(e.Name), 2, style, "", group); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// removeHooks deletes our handlers, one edit at a time.
func removeHooks(doc []byte, mark string) ([]byte, int, error) {
	removed := 0
	for {
		root, err := parseSettings(doc)
		if err != nil {
			return nil, 0, err
		}
		next, n := removeOne(doc, root, mark)
		if n == 0 {
			return doc, removed, nil
		}
		doc, removed = next, removed+n
	}
}

// removeOne makes the first removal it finds and returns the number of handlers
// it took out. A group, event array or hooks object that this empties goes too.
func removeOne(doc []byte, root *node, mark string) ([]byte, int) {
	hooks := root.get("hooks")
	if hooks == nil {
		return doc, 0
	}
	for e, event := range hooks.items {
		for g, group := range event.val.items {
			handlers := handlersOf(group.val)
			if handlers == nil {
				continue
			}
			var ours []int
			for i, h := range handlers.items {
				if isOurs(doc, h.val, mark) {
					ours = append(ours, i)
				}
			}
			switch {
			case len(ours) == 0:
				continue
			case len(ours) < len(handlers.items):
				return removeItem(doc, handlers, ours[0]), 1
			case len(event.val.items) > 1:
				return removeItem(doc, event.val, g), len(ours)
			case len(hooks.items) > 1:
				return removeItem(doc, hooks, e), len(ours)
			}
			for i := len(root.items) - 1; ; i-- {
				if root.items[i].val == hooks {
					return removeItem(doc, root, i), len(ours)
				}
			}
		}
	}
	return doc, 0
}
