package hookfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every file these tests edit lives in t.TempDir. The command itself is made and
// run in internal/claudecli; the one here has the same shape.

const member = "statusLine"

func testPrefix(port string) string {
	return `deck_in=$(/bin/cat); ( { printf %s "$deck_in" | send 'http://127.0.0.1:` + port +
		`/hook/v1/usage'; } >/dev/null 2>&1 & ); exec <<deck_end; unset deck_in` + "\n$deck_in\ndeck_end\n"
}

func testWrap(port int) Wrap {
	ours := strings.Replace(regexp.QuoteMeta(testPrefix("PORT")), "PORT", "[0-9]+", 1)
	address := regexp.MustCompile(`127\.0\.0\.1:[0-9]+/hook/v1/usage`)
	return Wrap{Prefix: testPrefix(strconv.Itoa(port)), Ours: regexp.MustCompile("^" + ours), Address: address}
}

// escaped is s between the quotes of a JSON text, for what testWrap holds.
func escaped(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `"`, `\"`), "\n", `\n`)
}

func settingsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func contents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// statusCommand is the command Claude Code would read, or "" without one.
func statusCommand(t *testing.T, content string) string {
	t.Helper()
	var file struct {
		StatusLine struct{ Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(content), &file); err != nil {
		t.Fatalf("%v in %q", err, content)
	}
	return file.StatusLine.Command
}

func wrapIt(t *testing.T, path string, w Wrap) (before, after, backup string) {
	t.Helper()
	p, before, after, err := PlanWrap(path, member, w)
	if err != nil {
		t.Fatal(err)
	}
	backup, err = Install(p)
	if err != nil {
		t.Fatal(err)
	}
	return before, after, backup
}

func unwrapIt(t *testing.T, path string, w Wrap, want bool) {
	t.Helper()
	removed, err := Unwrap(path, member, w)
	if removed != want || err != nil {
		t.Errorf("Unwrap = %v, %v; want %v", removed, err, want)
	}
}

func wantState(t *testing.T, path string, w Wrap, want string, wantExists bool) {
	t.Helper()
	state, exists, err := WrapState(path, member, w)
	if state != want || exists != wantExists || err != nil {
		t.Errorf("WrapState = %q, %v, %v; want %q, %v", state, exists, err, want, wantExists)
	}
}

// onlyFile fails if anything, such as a backup, was written next to path.
func onlyFile(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%d files in the folder", len(entries))
	}
}

// In these files «» stands around the content of the command that counts. A file
// without them has no status line.
var wrapFiles = []struct{ name, file string }{
	{"two spaces", "{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"«/x/line.sh»\"\n  }\n}\n"},
	{"four spaces", "{\n    \"statusLine\": {\n        \"type\": \"command\",\n        \"command\": \"«/x/line.sh --short»\"\n    }\n}\n"},
	{"tabs", "{\n\t\"statusLine\": {\n\t\t\"type\": \"command\",\n\t\t\"command\": \"«date»\"\n\t}\n}\n"},
	{"one line", `{"statusLine":{"type":"command","command":"«date»"}}`},
	{"one line with spaces", `{ "statusLine" : { "type" : "command" , "command" : "«date»" } }` + "\n"},
	{"CRLF", "{\r\n  \"statusLine\": {\r\n    \"type\": \"command\",\r\n    \"command\": \"«date»\"\r\n  }\r\n}\r\n"},
	{"no last line break", "{\n  \"statusLine\": {\"type\": \"command\", \"command\": \"«date»\"}\n}"},
	{"loose line breaks", "\n\n{\"statusLine\"\n:\n{\"type\"\n:\"command\",\"command\"\n:\n\"«date»\"\n}\n}\n\n\n"},
	{"escapes", `{"statusLine":{"type":"command","command":"«echo \"$x\" \\ \/ \u0041\u0009end»"}}`},
	{"escapes of HTML signs", `{"statusLine":{"type":"command","command":"«a \u0026\u0026 b \u003e c \u0027d\u0027»"}}`},
	{"plain signs", `{"statusLine":{"type":"command","command":"«a && b > c <d 'e'»"}}`},
	{"command of two lines", `{"statusLine":{"type":"command","command":"«input=$(cat)\necho \"$input\"\n»"}}`},
	{"ends like the suffix", `{"statusLine":{"type":"command","command":"«printf 'a\\n}'»"}}`},
	{"ends in a brace", `{"statusLine":{"type":"command","command":"«f() {\n echo\n}»"}}`},
	{"letters beyond ASCII", `{"statusLine":{"type":"command","command":"«echo é 😀 \ud83d\ude00 \u2028»"}}`},
	{"padding and interval", "{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"«/x/line.sh»\",\n    \"padding\": 0,\n    \"refreshInterval\": 5\n  }\n}\n"},
	{"command first", "{\n  \"statusLine\": {\n    \"command\": \"«/x/line.sh»\",\n    \"padding\": 2,\n    \"type\": \"command\"\n  }\n}\n"},
	{"other members", "{\n  \"model\": \"x\",\n  \"env\": {\"command\": \"no\"},\n  \"statusLine\": {\"type\": \"command\", \"command\": \"«date»\"},\n  \"hooks\": {\"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"date\"}]}]},\n  \"permissions\": {\"allow\": []}\n}\n"},
	{"twice the status line", `{"statusLine":{"type":"command","command":"date"},"a":1,"statusLine":{"type":"command","command":"«date»"}}`},
	{"twice the command", `{"statusLine":{"type":"command","command":"first","command":"«second»"}}`},
	{"escaped key", `{"status\u004cine":{"type":"command","comm\u0061nd":"«date»"}}`},
	{"none, empty object", "{}\n"},
	{"none, other members", "{\n  \"model\": \"x\"\n}\n"},
	{"none, one line", `{"model":"x","env":{}}`},
	{"none, tabs and CRLF", "{\r\n\t\"model\": \"x\"\r\n}\r\n"},
	{"none, blank lines at the end", "{\n  \"model\": \"x\"\n\n\n}\n\n"},
	{"none, a status line further down", "{\n  \"other\": {\"statusLine\": {\"type\": \"command\", \"command\": \"date\"}}\n}\n"},
}

func TestRule72(t *testing.T) {
	w := testWrap(47801)

	for _, c := range wrapFiles {
		t.Run(c.name, func(t *testing.T) {
			start, end := strings.Index(c.file, "«"), strings.Index(c.file, "»")
			original := strings.NewReplacer("«", "", "»", "").Replace(c.file)
			path := settingsFile(t, original)
			old := statusCommand(t, original)
			exists := start >= 0
			wantState(t, path, w, "off", exists)
			unwrapIt(t, path, w, false)
			onlyFile(t, path)

			before, after, backup := wrapIt(t, path, w)
			inner := old
			if !exists {
				inner = none
			}
			if before != old || after != w.Prefix+inner {
				t.Errorf("plan: before %q, after %q", before, after)
			}
			wrapped := contents(t, path)
			if got := statusCommand(t, wrapped); got != after {
				t.Errorf("command in the file: %q", got)
			}
			if exists {
				end -= len("«")
				want := original[:start] + escaped(w.Prefix) + original[start:]
				if wrapped != want {
					t.Errorf("wrapped file:\n%q\nwant:\n%q", wrapped, want)
				}
			}
			if contents(t, backup) != original {
				t.Error("the backup differs")
			}
			wantState(t, path, w, "on", true)

			// Planning again does not wrap twice, and shows the user's command.
			if p, now, again, err := PlanWrap(path, member, w); err != nil || now != old || again != after || string(p.After) != wrapped {
				t.Errorf("again: %q, %q, %v", now, again, err)
			}

			unwrapIt(t, path, w, true)
			if got := contents(t, path); got != original {
				t.Errorf("after turning off:\n%q\nwant:\n%q", got, original)
			}
			unwrapIt(t, path, w, false)
		})
	}

	t.Run("new member", func(t *testing.T) {
		path := settingsFile(t, "{\n  \"model\": \"x\"\n}\n")
		wrapIt(t, path, w)
		want := "{\n  \"model\": \"x\",\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"" +
			escaped(w.Prefix+": no status line before") + "\"\n  }\n}\n"
		if got := contents(t, path); got != want {
			t.Errorf("file:\n%s", got)
		}
	})

	t.Run("no file", func(t *testing.T) {
		for _, content := range []string{"missing", "", " \n"} {
			path := filepath.Join(t.TempDir(), "settings.json")
			if content != "missing" {
				put(t, path, content)
			}
			wantState(t, path, w, "off", false)
			wrapIt(t, path, w)
			wantState(t, path, w, "on", true)
			unwrapIt(t, path, w, true)
			// As with the hooks, what is left is an empty object.
			if got := contents(t, path); got != "{}\n" {
				t.Errorf("%q: left %q", content, got)
			}
		}
	})

	t.Run("older port", func(t *testing.T) {
		old, other := testWrap(5), testWrap(47802)
		for _, c := range wrapFiles {
			original := strings.NewReplacer("«", "", "»", "").Replace(c.file)
			exists := strings.Contains(c.file, "«")
			path := settingsFile(t, original)
			wrapIt(t, path, old)
			wantState(t, path, other, "off", true)
			before, after, _ := wrapIt(t, path, other)
			// before is the user's own command, not the old wrap.
			own := statusCommand(t, original)
			inner := own
			if !exists {
				inner = none
			}
			if before != own || after != other.Prefix+inner {
				t.Errorf("%s: before %q, after %q", c.name, before, after)
			}
			if strings.Contains(statusCommand(t, contents(t, path)), ":5/") {
				t.Errorf("%s: the old wrap is still there", c.name)
			}
			direct := settingsFile(t, original)
			wrapIt(t, direct, other)
			if contents(t, path) != contents(t, direct) {
				t.Errorf("%s: replaced:\n%q\nfresh:\n%q", c.name, contents(t, path), contents(t, direct))
			}
			wantState(t, path, other, "on", true)
			unwrapIt(t, path, other, true)
			if got := contents(t, path); got != original {
				t.Errorf("%s: after turning off: %q", c.name, got)
			}

			// An old wrap can also be turned off as it is.
			wrapIt(t, path, old)
			unwrapIt(t, path, other, true)
			if got := contents(t, path); got != original {
				t.Errorf("%s: after turning off the old one: %q", c.name, got)
			}
		}
	})

	t.Run("changes made meanwhile", func(t *testing.T) {
		original := "{\n  \"model\": \"x\",\n  \"statusLine\": {\"type\": \"command\", \"command\": \"date\"}\n}\n"
		change := strings.NewReplacer(
			escaped("deck_end\n")+`date"`, escaped("deck_end\n")+`date -u \u0026 echo \"new\""`,
			`"model": "x"`, `"model": "y",`+"\n"+`  "added": [1]`,
			`"type": "command",`, `"type": "command", "padding": 3,`,
		)
		path := settingsFile(t, original)
		wrapIt(t, path, w)
		put(t, path, change.Replace(contents(t, path)))
		wantState(t, path, w, "on", true)
		unwrapIt(t, path, w, true)
		want := "{\n  \"model\": \"y\",\n  \"added\": [1],\n  \"statusLine\": {\"type\": \"command\", \"padding\": 3, \"command\": \"date -u \\u0026 echo \\\"new\\\"\"}\n}\n"
		if got := contents(t, path); got != want {
			t.Errorf("file:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("changes around a new member", func(t *testing.T) {
		path := settingsFile(t, "{\n  \"model\": \"x\"\n}\n")
		wrapIt(t, path, w)
		put(t, path, strings.Replace(contents(t, path), "\n  }\n}\n", "\n  },\n  \"later\": true\n}\n", 1))
		unwrapIt(t, path, w, true)
		if got, want := contents(t, path), "{\n  \"model\": \"x\",\n  \"later\": true\n}\n"; got != want {
			t.Errorf("file: %q", got)
		}

		// With a command of their own in our member, the member stays.
		path = settingsFile(t, "{}\n")
		wrapIt(t, path, w)
		put(t, path, strings.Replace(contents(t, path), escaped("\ndeck_end\n"+none), escaped("\ndeck_end\ndate"), 1))
		unwrapIt(t, path, w, true)
		if got := statusCommand(t, contents(t, path)); got != "date" {
			t.Errorf("command = %q", got)
		}
	})

	t.Run("written anew by another program", func(t *testing.T) {
		original := `{"model":"x","statusLine":{"type":"command","command":"a && b > \"c\""}}`
		path := settingsFile(t, original)
		wrapIt(t, path, w)
		var file map[string]any
		if err := json.Unmarshal([]byte(contents(t, path)), &file); err != nil {
			t.Fatal(err)
		}
		anew, err := json.MarshalIndent(file, "", "   ") // writes & and > as \u00..
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(anew, []byte(escaped(w.Prefix))) {
			t.Fatal("the bytes are the same, so this shows nothing")
		}
		put(t, path, string(anew))
		wantState(t, path, w, "on", true)
		unwrapIt(t, path, w, true)
		want := strings.Replace(string(anew), escapedByGo(t, w.Prefix+`a && b > "c"`), `a && b > \"c\"`, 1)
		if got := contents(t, path); got != want {
			t.Errorf("file:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("a colon of the user's own", func(t *testing.T) {
		other := testWrap(47802)
		for _, original := range []string{
			`{"statusLine":{"type":"command","command":":"}}`,
			"{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \":\",\n    \"padding\": 2\n  }\n}\n",
		} {
			path := settingsFile(t, original)
			before, after, _ := wrapIt(t, path, w)
			if before != ":" || after != w.Prefix+":" {
				t.Errorf("%q: before %q, after %q", original, before, after)
			}
			unwrapIt(t, path, w, true)
			if got := contents(t, path); got != original {
				t.Errorf("after turning off: %q, want %q", got, original)
			}

			// Also after a change of the port.
			wrapIt(t, path, w)
			before, after, _ = wrapIt(t, path, other)
			if before != ":" || after != other.Prefix+":" {
				t.Errorf("%q, new port: before %q, after %q", original, before, after)
			}
			unwrapIt(t, path, other, true)
			if got := contents(t, path); got != original {
				t.Errorf("after turning off: %q, want %q", got, original)
			}
		}
	})

	// Whatever follows the prefix is the user's.
	t.Run("text added after the old command", func(t *testing.T) {
		for _, c := range []struct{ old, added string }{
			{"date", " | tr a b"},
			{"date", "\necho more"},
			{"date", "\n}"},
			{"", "uptime"},
			{none, "; date"},
		} {
			path := settingsFile(t, `{"statusLine":{"type":"command","command":"`+escaped(c.old)+`"}}`)
			wrapIt(t, path, w)
			put(t, path, strings.Replace(contents(t, path), `"}}`, escaped(c.added)+`"}}`, 1))
			wantState(t, path, w, "on", true)
			unwrapIt(t, path, w, true)
			if got := statusCommand(t, contents(t, path)); got != c.old+c.added {
				t.Errorf("%q with %q added: left %q", c.old, c.added, got)
			}
		}
	})

	t.Run("a member that we made", func(t *testing.T) {
		other := testWrap(47802)
		for _, content := range []string{"{}\n", "{\n  \"model\": \"x\"\n}\n"} {
			path := settingsFile(t, content)
			wrapIt(t, path, w)
			made := contents(t, path)
			p, before, after, err := PlanWrap(path, member, w)
			if err != nil || before != "" || after != w.Prefix+none || string(p.After) != made {
				t.Errorf("%q, again: %q, %q, %v", content, before, after, err)
			}
			before, after, _ = wrapIt(t, path, other)
			if before != "" || after != other.Prefix+none {
				t.Errorf("%q, new port: before %q, after %q", content, before, after)
			}
			// The whole member goes, also with a padding added to it.
			put(t, path, strings.Replace(contents(t, path), `"type": "command",`, `"type": "command", "padding": 2,`, 1))
			unwrapIt(t, path, other, true)
			if got := contents(t, path); got != content {
				t.Errorf("after turning off: %q, want %q", got, content)
			}
		}
	})

	t.Run("edited", func(t *testing.T) {
		old := testWrap(5)
		whole := w.Prefix + "date"
		for name, command := range map[string]string{
			"cut into the prefix":     strings.Replace(whole, "/bin/cat", "cat", 1),
			"cut into its end":        strings.Replace(whole, "\ndeck_end\n", "\n", 1),
			"the last line break":     strings.TrimSuffix(w.Prefix, "\n"),
			"something in front":      "true; " + whole,
			"the address alone":       "curl http://127.0.0.1:47801/hook/v1/usage",
			"older port, cut into it": strings.Replace(old.Prefix, "/bin/cat", "cat", 1) + "date",
		} {
			content := "{\n  \"statusLine\": {\"type\": \"command\", \"command\": \"" + escaped(command) + "\"}\n}\n"
			path := settingsFile(t, content)
			wantState(t, path, w, "edited", true)
			if _, _, _, err := PlanWrap(path, member, w); !errors.Is(err, ErrEdited) {
				t.Errorf("%s: PlanWrap = %v", name, err)
			}
			if removed, err := Unwrap(path, member, w); removed || !errors.Is(err, ErrEdited) {
				t.Errorf("%s: Unwrap = %v, %v", name, removed, err)
			}
			if contents(t, path) != content {
				t.Errorf("%s: the file changed", name)
			}
			onlyFile(t, path)
		}
	})

	t.Run("unusable", func(t *testing.T) {
		for _, value := range []string{
			`"date"`, `null`, `[]`, `{}`, `{"type":"command"}`, `{"command":"date"}`,
			`{"type":"static","command":"date"}`, `{"type":"command","command":5}`,
			`{"type":"command","command":["date"]}`,
		} {
			content := `{"statusLine":` + value + `}`
			path := settingsFile(t, content)
			wantState(t, path, w, "unusable", true)
			if _, _, _, err := PlanWrap(path, member, w); !errors.Is(err, ErrUnusable) {
				t.Errorf("%s: PlanWrap = %v", value, err)
			}
			if removed, err := Unwrap(path, member, w); removed || !errors.Is(err, ErrUnusable) {
				t.Errorf("%s: Unwrap = %v, %v", value, removed, err)
			}
			if contents(t, path) != content {
				t.Errorf("%s: the file changed", value)
			}
			onlyFile(t, path)
		}
	})

	t.Run("replaced by another command", func(t *testing.T) {
		path := settingsFile(t, `{"statusLine":{"type":"command","command":"date"}}`)
		wrapIt(t, path, w)
		const content = `{"statusLine":{"type":"command","command":"curl http://127.0.0.1:47801/hook/v1/Stop"}}`
		put(t, path, content)
		wantState(t, path, w, "off", true)
		unwrapIt(t, path, w, false)
		if contents(t, path) != content {
			t.Error("the file changed")
		}
	})

	t.Run("not a settings file", func(t *testing.T) {
		for content, want := range map[string]error{"{": ErrInvalidJSON, `// x` + "\n{}": ErrInvalidJSON, `[]`: ErrShape, `null`: ErrShape} {
			path := settingsFile(t, content)
			if _, _, err := WrapState(path, member, w); !errors.Is(err, want) {
				t.Errorf("%q: WrapState = %v", content, err)
			}
			if _, _, _, err := PlanWrap(path, member, w); !errors.Is(err, want) {
				t.Errorf("%q: PlanWrap = %v", content, err)
			}
			if _, err := Unwrap(path, member, w); !errors.Is(err, want) {
				t.Errorf("%q: Unwrap = %v", content, err)
			}
			if contents(t, path) != content {
				t.Errorf("%q: the file changed", content)
			}
			onlyFile(t, path)
		}
	})

	t.Run("changed after the plan", func(t *testing.T) {
		path := settingsFile(t, `{"statusLine":{"type":"command","command":"date"}}`)
		p, _, _, err := PlanWrap(path, member, w)
		if err != nil {
			t.Fatal(err)
		}
		const content = `{"statusLine":{"type":"command","command":"uptime"}}`
		put(t, path, content)
		if _, err := Install(p); !errors.Is(err, ErrChanged) {
			t.Errorf("Install = %v", err)
		}
		if contents(t, path) != content {
			t.Error("the file was written")
		}
		onlyFile(t, path)
	})

	t.Run("link and mode", func(t *testing.T) {
		original := `{"statusLine":{"type":"command","command":"date"}}`
		target := settingsFile(t, original)
		if err := os.Chmod(target, 0o640); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "settings.json")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		wrapIt(t, link, w)
		unwrapIt(t, link, w, true)
		if info, err := os.Lstat(link); err != nil || info.Mode()&fs.ModeSymlink == 0 {
			t.Error("the link was replaced")
		}
		if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("mode: %v, %v", info.Mode(), err)
		}
		if contents(t, target) != original {
			t.Errorf("target: %q", contents(t, target))
		}
	})
}

// escapedByGo is s between the quotes as encoding/json writes it.
func escapedByGo(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b[1 : len(b)-1])
}
