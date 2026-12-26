package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrChanged means the file is no longer the one the plan was made from.
var ErrChanged = errors.New("The settings file changed. Show the plan again.")

const permissionEvent = "PermissionRequest"

// Plan is a change to a settings file that has not been made yet.
type Plan struct {
	Path          string
	Before, After []byte
	Added         []string // the events that get a handler
	Foreign       []string // other tools that answer permission prompts
}

type hookEvent struct {
	name    string
	matcher string // left out when empty
	curlMax int    // seconds
	timeout int    // seconds
}

func hookEvents() []hookEvent {
	return []hookEvent{
		{permissionEvent, "*", 590, 600},
		{"PreToolUse", "*", 3, 5},
		{"PostToolUse", "*", 3, 5},
		{"PostToolUseFailure", "*", 3, 5},
		{"UserPromptSubmit", "", 3, 5},
		{"Stop", "", 3, 5},
		{"StopFailure", "", 3, 5},
		{"Interrupt", "", 3, 5},
		{"SessionStart", "", 3, 5},
		{"Notification", "permission_prompt|elicitation_dialog", 3, 5},
		{"SessionEnd", "", 1, 2},
	}
}

type hookGroup struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []hookHandler `json:"hooks"`
}

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// Events returns the names of the events that get a hook.
func Events() []string {
	var names []string
	for _, e := range hookEvents() {
		names = append(names, e.name)
	}
	return names
}

// HookCommand returns the shell command Claude Code runs for event. It sends the
// payload to the agent and always succeeds.
func HookCommand(event, hdrPath string, port int) string {
	curlMax := 3
	for _, e := range hookEvents() {
		if e.name == event {
			curlMax = e.curlMax
		}
	}
	return "/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m " + strconv.Itoa(curlMax) +
		" -H 'Content-Type: application/json' -H @" + shellQuote(hdrPath) +
		` -H "X-Deck-Ppid: $PPID" -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT" --data-binary @- ` +
		shellQuote("http://"+marker(port)+event) + "; exit 0"
}

// PlanInstall works out how settingsPath changes when the hooks are added. It
// writes nothing.
func PlanInstall(settingsPath, hdrPath string, port int) (Plan, error) {
	before, err := readSettings(settingsPath)
	if err != nil {
		return Plan{}, err
	}
	doc := document(before)
	root, err := parseSettings(doc)
	if err != nil {
		return Plan{}, err
	}
	_, foreign := inspect(doc, root, marker(port))
	after, err := addHooks(doc, hdrPath, port)
	if err != nil {
		return Plan{}, err
	}
	return Plan{Path: settingsPath, Before: before, After: after, Added: Events(), Foreign: foreign}, nil
}

// Install makes the planned change and returns the path of the backup, which is
// "" if there was no file.
func Install(p Plan) (backup string, err error) {
	return writeSettings(p.Path, p.Before, p.After)
}

// Uninstall removes our handlers from settingsPath and says how many there were.
func Uninstall(settingsPath string, port int) (removed int, err error) {
	before, err := readSettings(settingsPath)
	if err != nil {
		return 0, err
	}
	after, removed, err := removeHooks(document(before), marker(port))
	if err != nil || removed == 0 {
		return 0, err
	}
	if _, err := writeSettings(settingsPath, before, after); err != nil {
		return 0, err
	}
	return removed, nil
}

// Status says whether any of our handlers is in settingsPath, and which other
// tools answer permission prompts.
func Status(settingsPath string, port int) (installed bool, foreign []string, err error) {
	before, err := readSettings(settingsPath)
	if err != nil {
		return false, nil, err
	}
	doc := document(before)
	root, err := parseSettings(doc)
	if err != nil {
		return false, nil, err
	}
	installed, foreign = inspect(doc, root, marker(port))
	return installed, foreign, nil
}

// marker is the text that tells our handlers from others.
func marker(port int) string {
	return fmt.Sprintf("127.0.0.1:%d/hook/v1/", port)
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
func addHooks(doc []byte, hdrPath string, port int) ([]byte, error) {
	style := layoutOf(doc)
	doc, _, err := removeHooks(doc, marker(port))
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
	for _, e := range hookEvents() {
		if root, err = parseSettings(doc); err != nil {
			return nil, err
		}
		hooks := root.get("hooks")
		if hooks.get(e.name) == nil {
			if doc, err = appendItem(doc, hooks, 1, style, e.name, []byte("[]")); err != nil {
				return nil, err
			}
			if root, err = parseSettings(doc); err != nil {
				return nil, err
			}
			hooks = root.get("hooks")
		}
		group, err := encode(hookGroup{Matcher: e.matcher, Hooks: []hookHandler{
			{Type: "command", Command: HookCommand(e.name, hdrPath, port), Timeout: e.timeout},
		}})
		if err != nil {
			return nil, err
		}
		if doc, err = appendItem(doc, hooks.get(e.name), 2, style, "", group); err != nil {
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

// resolve follows a symlink to its target, which need not exist.
func resolve(path string) (string, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, nil
	}
	for range 40 {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return "", errors.New("Too many symbolic links")
}

// writeSettings replaces the file with after, if it still holds before. The old
// file is backed up first and the new one is renamed into place.
func writeSettings(path string, before, after []byte) (backup string, err error) {
	target, err := resolve(path)
	if err != nil {
		return "", err
	}
	current, err := os.ReadFile(target)
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if !bytes.Equal(current, before) {
		return "", ErrChanged
	}
	mode := fs.FileMode(0o600)
	if existed {
		info, err := os.Stat(target)
		if err != nil {
			return "", err
		}
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if existed {
		if backup, err = writeBackup(target, current, mode); err != nil {
			return "", err
		}
	}
	temp, err := os.CreateTemp(dir, ".deck-tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name()) // fails harmlessly after the rename
	if err := fill(temp, after, mode); err != nil {
		return "", err
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return "", err
	}
	return backup, nil
}

// writeBackup copies data next to target. An earlier backup made in the same
// second is never overwritten; the name gets a number instead.
func writeBackup(target string, data []byte, mode fs.FileMode) (string, error) {
	base := target + ".deck-backup-" + time.Now().Format("20060102-150405")
	name := base
	for n := 2; ; n++ {
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			name = base + "-" + strconv.Itoa(n)
			continue
		}
		if err != nil {
			return "", err
		}
		if err := fill(f, data, mode); err != nil {
			os.Remove(name)
			return "", err
		}
		return name, nil
	}
}

// fill writes data to f with exactly mode, syncs and closes it.
func fill(f *os.File, data []byte, mode fs.FileMode) error {
	err := f.Chmod(mode)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
