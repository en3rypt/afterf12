package claude

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

func build(t *testing.T, cwd, tool string, input any) model.Approval {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	q, ok := newRequest(model.HookInput{Cwd: cwd, ToolName: tool, ToolInput: raw})
	if !ok {
		t.Fatalf("%s %s: not built", tool, raw)
	}
	return q.Approval
}

type m = map[string]any

func TestToolTable(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "old.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := func(name string) string { return filepath.Join(cwd, name) }
	cases := []struct {
		tool                        string
		input                       m
		title, body, bodyKind, tier string
	}{
		{"Bash", m{"command": "ls"}, "Run a command", "ls", "command", "tap"},
		{"PowerShell", m{"command": "ls"}, "Run a command", "ls", "command", "hold"},
		{"mcp__ssh__run", m{"command": "ls"}, "Use ssh: run", "{\n  \"command\": \"ls\"\n}", "json", "hold"},
		{"Bash", m{"command": 1}, "Use Bash", "{\n  \"command\": 1\n}", "json", "hold"},
		{"Write", m{"file_path": in("old.txt"), "content": "a\nb\n"}, "Replace a file", "@ old.txt\n+a\n+b", "diff", "tap"},
		{"Write", m{"file_path": in("sub/new.txt"), "content": ""}, "Create a file", "@ sub/new.txt", "diff", "tap"},
		{"Write", m{"file_path": "/etc/hosts-new", "content": "x"}, "Create a file", "@ /etc/hosts-new\n+x\nNo line break at the end", "diff", "hold"},
		{"NotebookEdit", m{"notebook_path": in("n.ipynb"), "new_source": "a\nb"}, "Edit a notebook", "@ n.ipynb\n+a\n+b\nNo line break at the end", "diff", "hold"},
		{"Read", m{"file_path": in("old.txt")}, "Read a file", in("old.txt"), "text", "tap"},
		{"Read", m{"file_path": in(".env")}, "Read a file", in(".env"), "text", "hold"},
		{"Glob", m{"pattern": "*.go"}, "Search files", "{\n  \"pattern\": \"*.go\"\n}", "json", "tap"},
		{"Grep", m{"path": "/etc", "pattern": "x"}, "Search files", "{\n  \"path\": \"/etc\",\n  \"pattern\": \"x\"\n}", "json", "hold"},
		{"WebFetch", m{"url": "https://example.com/?a=1&b=<2>"}, "Open a web page", "https://example.com/?a=1&b=<2>", "text", "hold"},
		{"WebSearch", m{"query": "go synctest"}, "Search the web", "go synctest", "text", "tap"},
		{"mcp__a__b__c", m{}, "Use a: b__c", "{}", "json", "hold"},
		{"mcp__odd", m{}, "Use mcp__odd", "{}", "json", "hold"},
		{"Task", m{"prompt": "p"}, "Use Task", "{\n  \"prompt\": \"p\"\n}", "json", "hold"},
		// A missing field shows the whole input and needs a hold.
		{"ExitPlanMode", m{}, "Approve this plan", "{}", "json", "hold"},
		{"WebSearch", m{"q": "x"}, "Search the web", "{\n  \"q\": \"x\"\n}", "json", "hold"},
		{"Edit", m{"file_path": in("old.txt")}, "Edit a file", "{\n  \"file_path\": " + strconv.Quote(in("old.txt")) + "\n}", "json", "hold"},
		{"Read", m{}, "Read a file", "{}", "json", "hold"},
	}
	for _, tc := range cases {
		a := build(t, cwd, tc.tool, tc.input)
		if a.Title != tc.title || a.Body != tc.body || a.BodyKind != tc.bodyKind || a.Tier != tc.tier {
			t.Errorf("%s %v\n got %q %q %s %s\nwant %q %q %s %s", tc.tool, tc.input,
				a.Title, a.Body, a.BodyKind, a.Tier, tc.title, tc.body, tc.bodyKind, tc.tier)
		}
	}
}

func TestShownStringsAreVisible(t *testing.T) {
	a := build(t, "/w\u202E", "Bash", m{"command": "a\u200Bb\r\n", "description": "d\x00"})
	if a.Body != `a\u200Bb\u000D`+"\n" || a.Reason != `d\u0000` || a.Cwd != `/w\u202E` {
		t.Errorf("body %q reason %q cwd %q", a.Body, a.Reason, a.Cwd)
	}
	a = build(t, "/w", "mcp__s\u2028__t", m{"x": "\u00a0"})
	if a.Title != `Use s\u2028: t` || a.Tool != `mcp__s\u2028__t` || !strings.Contains(a.Body, `\u00A0`) {
		t.Errorf("title %q tool %q body %q", a.Title, a.Tool, a.Body)
	}
}

func TestDiff(t *testing.T) {
	cases := []struct{ before, after, want string }{
		{"a", "b", "-a\n+b"},
		// Every line of both texts is shown: what stays is part of the input too.
		{"1\n2\n3\n4\n5\nx\n6\n7\n8\n9\n", "1\n2\n3\n4\n5\ny\n6\n7\n8\n9\n",
			" 1\n 2\n 3\n 4\n 5\n-x\n+y\n 6\n 7\n 8\n 9"},
		{"a\nb", "a\nnew\nb", " a\n+new\n b"},
		{"a\nold\nb", "a\nb", " a\n-old\n b"},
		{"a\na", "a", " a\n-a"},
		{"", "x\ny\n", "+x\n+y"},
		{"x\n", "", "-x"},
		// A side that ends without a line break says so, where the other side ends
		// with one or is empty.
		{"x", "x\n", "-x\nNo line break at the end\n+x"},
		{"x\n", "x", "-x\n+x\nNo line break at the end"},
		{"a\nb\n", "a\nb", " a\n-b\n+b\nNo line break at the end"},
		{"x", "x\ny\n", "-x\nNo line break at the end\n+x\n+y"},
		{"", "x", "+x\nNo line break at the end"},
		{"x", "", "-x\nNo line break at the end"},
		{"same", "same", " same"},
	}
	for _, tc := range cases {
		if got := editDiff("f", tc.before, tc.after); got != "@ f\n"+tc.want {
			t.Errorf("%q → %q: %q", tc.before, tc.after, got)
		}
	}
}

func TestTier(t *testing.T) {
	tap := []string{
		"pwd", "ls", "ls -la", "ls -l -a -n src", "cat a.txt b.txt", "cat ./x", "head -n 5 f", "head -5 f",
		"tail -20 log.txt", "wc -l f", "ls .", "ls src/sub",
		"git status", "git status --short", "git status -s -b", "git diff --cached --stat", "git diff main src/a.go",
		"git log --oneline -5", "git log -p", "git show --name-only HEAD", "git show --name-status --staged",
		"git branch", "git branch -a", "git branch -v -a", "git branch -vv", "git branch --show-current",
		"npm test", "pnpm test", "yarn test", "bun test", "npm run test", "npm run lint", "pnpm run build",
		"yarn run typecheck",
		"go test", "go test ./x", "go test pkg/a -v -race -short", "go test -run=TestX -count=1", "go vet", "go build ./cmd",
		"go test ./...", "go test -race ./internal/...", "go vet ./internal/...", "go build ./...", "go test ...",
		"cargo test", "cargo check", "cargo build name", "pytest", "pytest tests/test_a.py::test_b", "make test",
	}
	hold := []string{
		"", " ", "ls ", " ls", "ls  -la", "npm test\n", "npm test\nrm -rf x", "ls\tx",
		"rm -rf node_modules", "sudo ls", "./ls", "/bin/ls", "FOO=1 npm test",
		"ls; rm x", "ls && rm x", "ls | sh", "cat a > b", "cat < a", "echo $HOME", "ls `id`", "ls $(id)", "ls (x)",
		"ls *", "ls ~", "cat 'a'", `cat "a"`, `cat a\ b`, "cat é",
		"cat ../x", "cat a/../../x", "ls ..", "cat /etc/passwd", "ls /",
		"go test ../...", "go test /x/...", "cat ./...", "go test a/../...", "go test a../...", "go vet .hidden/...",
		"go run ./...", "go list ./...", "go build -o/...",
		"cat .env", "cat ./.env", "cat a/.git/config", "ls .ssh", "ls -a .config/x",
		"ls -R", "ls --color", "cat -v f", "tail -f log",
		"git", "git push", "git -C x status", "git branch -D x", "git branch -d x", "git branch new", "git branch -m a b",
		"git diff --output=x", "git log --exec=sh", "git diff --no-index a b", "git show -O x",
		"npm", "npm install", "npm test --watch", "npm test x", "npm run", "npm run dev", "npm run test x", "bun run start",
		"go", "go run main.go", "go test -exec x", "go test -exec=x", "go test -o x", "go build -o x", "go vet -vettool=x", "go test -c",
		"cargo run", "cargo test --release", "pytest -p x", "pytest --rootdir=x",
		"make", "make build", "make test install", "make -f x test",
	}
	for want, commands := range map[string][]string{model.TierTap: tap, model.TierHold: hold} {
		for _, command := range commands {
			if got := build(t, "/Users/me/Work/web", "Bash", m{"command": command}).Tier; got != want {
				t.Errorf("Bash %q: %s, want %s", command, got, want)
			}
		}
	}
	if n := len(tap) + len(hold); n < 60 {
		t.Fatalf("only %d cases", n)
	}
}

func TestPathTier(t *testing.T) {
	root := t.TempDir()
	cwd, outside := filepath.Join(root, "work"), filepath.Join(root, "outside")
	linkTree(t, root)
	in := func(name string) string { return cwd + "/" + name }
	cases := []struct {
		cwd, path string
		safe      bool
	}{
		{cwd, in("a.go"), true},
		{cwd, in("src/a.go"), true},
		{cwd, "src/a.go", true},
		{cwd, "./src/a.go", true},
		{cwd, in("new/deeper/a.go"), true},
		{cwd, in("lib/a.go"), true},
		{cwd, cwd, true},
		{cwd + "/", in("a.go"), true},
		{filepath.Join(root, "linked"), in("a.go"), true},
		{cwd, filepath.Join(root, "linked", "a.go"), true},
		{cwd, filepath.Join(outside, "a.go"), false},
		{cwd, root, false},
		{cwd, cwd + "-other/a.go", false},
		{cwd, in("../outside/a.go"), false},
		{cwd, in("src/../a.go"), false},
		{cwd, in("out/a.go"), false},
		{cwd, in("out/new/a.go"), false},
		{cwd, in("broken/a.go"), false},
		{cwd, in(".env"), false},
		{cwd, in(".git/config"), false},
		{cwd, in("src/.hidden/a"), false},
		{cwd, in("hidden/config"), false},
		{cwd, in(".alias/a.go"), false},
		{cwd, in("outfile"), false}, // link to an outside file
		{cwd, "outfile", false},
		{cwd, in("broken"), false},    // broken link leading outside
		{cwd, in("dangling"), false},  // broken link leading inside
		{cwd, in("envlink"), false},   // link to .env
		{cwd, in("out"), false},       // linked folder outside
		{cwd, in("outfile/x"), false}, // below a file
		{cwd, in("srclink"), true},    // link to src/a.go
		{cwd, "srclink", true},
		{cwd, "", false},
		{"", in("a.go"), false},
		{"relative", "a.go", false},
	}
	for _, tc := range cases {
		for tool, input := range map[string]m{
			"Edit":  {"file_path": tc.path, "old_string": "a", "new_string": "b"},
			"Write": {"file_path": tc.path, "content": "c"},
			"Read":  {"file_path": tc.path},
			"Grep":  {"path": tc.path, "pattern": "x"},
		} {
			want := model.TierHold
			if tc.safe {
				want = model.TierTap
			}
			if got := build(t, tc.cwd, tool, input).Tier; got != want {
				t.Errorf("%s cwd=%q path=%q: %s, want %s", tool, tc.cwd, tc.path, got, want)
			}
		}
	}
	for _, input := range []m{{"path": in(".git")}, {"path": 3}, {"path": ""}} {
		if got := build(t, cwd, "Grep", input).Tier; got != model.TierHold {
			t.Errorf("Grep %v: %s", input, got)
		}
	}
	if got := build(t, cwd, "Glob", m{"path": cwd, "pattern": "*"}).Tier; got != model.TierTap {
		t.Errorf("Glob of cwd: %s", got)
	}
}

// linkTree makes root/work, a project with links that lead in and out of it,
// and root/outside. It returns root/work.
func linkTree(t *testing.T, root string) string {
	t.Helper()
	cwd, outside := filepath.Join(root, "work"), filepath.Join(root, "outside")
	for _, dir := range []string{filepath.Join(cwd, "src"), filepath.Join(cwd, ".git"), outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(cwd, "src", "a.go"), filepath.Join(cwd, ".env"), filepath.Join(outside, "secret"),
	} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		filepath.Join(cwd, "out"):      outside,
		filepath.Join(cwd, "hidden"):   filepath.Join(cwd, ".git"),
		filepath.Join(cwd, ".alias"):   filepath.Join(cwd, "src"),
		filepath.Join(cwd, "lib"):      filepath.Join(cwd, "src"),
		filepath.Join(cwd, "broken"):   filepath.Join(outside, "missing"),
		filepath.Join(cwd, "dangling"): filepath.Join(cwd, "missing"),
		filepath.Join(cwd, "outfile"):  filepath.Join(outside, "secret"),
		filepath.Join(cwd, "envlink"):  filepath.Join(cwd, ".env"),
		filepath.Join(cwd, "srclink"):  filepath.Join(cwd, "src", "a.go"),
		filepath.Join(root, "linked"):  cwd,
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	return cwd
}

func TestCommandLinks(t *testing.T) {
	cwd := linkTree(t, t.TempDir())
	for name, want := range map[string]string{
		"outfile": model.TierHold, "broken": model.TierHold, "dangling": model.TierHold,
		"envlink": model.TierHold, "out": model.TierHold, "out/": model.TierHold, "out/secret": model.TierHold,
		"srclink": model.TierTap, "src/a.go": model.TierTap, "lib/a.go": model.TierTap,
	} {
		for _, command := range []string{
			"cat " + name, "ls " + name, "ls -la " + name, "head -n 5 " + name, "tail " + name,
			"wc -l " + name, "cat src/a.go " + name,
		} {
			if got := build(t, cwd, "Bash", m{"command": command}).Tier; got != want {
				t.Errorf("Bash %q: %s, want %s", command, got, want)
			}
		}
	}
}

// shownWhole reports whether a shows the whole input and needs a hold.
func shownWhole(t *testing.T, a model.Approval, input m) bool {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return a.Body == indentJSON(raw) && a.BodyKind == model.BodyJSON && a.Tier == model.TierHold
}

func clone(input m, field string, value any) m {
	out := maps.Clone(input)
	out[field] = value
	return out
}

func TestUnknownFieldsShown(t *testing.T) {
	cwd := t.TempDir()
	file := filepath.Join(cwd, "a.txt")
	cases := []struct {
		tool  string
		input m
	}{
		{"Bash", m{"command": "ls", "description": "d", "timeout": 5, "run_in_background": false, "dangerouslyDisableSandbox": false}},
		{"PowerShell", m{"command": "ls"}},
		{"Monitor", m{"command": "ls"}},
		{"Edit", m{"file_path": file, "old_string": "a", "new_string": "b", "replace_all": false}},
		{"Write", m{"file_path": file, "content": "c"}},
		{"NotebookEdit", m{"notebook_path": file, "new_source": "s", "cell_id": "c1", "cell_type": "code", "edit_mode": "replace"}},
		{"Read", m{"file_path": file, "offset": 1, "limit": 2, "pages": "1-2"}},
		{"WebFetch", m{"url": "https://example.com", "prompt": "p"}},
		{"WebSearch", m{"query": "q", "allowed_domains": []string{"a.com"}, "blocked_domains": []string{"b.com"}}},
		{"ExitPlanMode", m{"plan": "p", "planFilePath": "/tmp/p.md", "allowedPrompts": []any{m{"tool": "Bash", "prompt": "t"}}}},
	}
	if len(cases) != len(knownFields) {
		t.Fatalf("%d cases for %d tools", len(cases), len(knownFields))
	}
	for _, tc := range cases {
		base := build(t, cwd, tc.tool, tc.input)
		if base.BodyKind == model.BodyJSON {
			t.Errorf("%s: known fields show %q", tc.tool, base.Body)
		}
		// An empty value is a field of the input all the same.
		for _, value := range []any{"y", true, 1, 0.5, []any{0}, m{"a": nil}, false, nil, 0, "", []any{}, m{}, json.RawMessage("-0.0")} {
			input := clone(tc.input, "x", value)
			a := build(t, cwd, tc.tool, input)
			if !shownWhole(t, a, input) || a.Title != base.Title || a.Kind != base.Kind {
				t.Errorf("%s with x=%v: %q %q %s %s", tc.tool, value, a.Title, a.Body, a.BodyKind, a.Tier)
			}
		}
	}
	// A field that changes what happens must have the type it should.
	for _, tc := range []struct {
		tool, field string
		value       any
	}{
		{"Bash", "dangerouslyDisableSandbox", "true"}, {"Bash", "run_in_background", 1},
		{"PowerShell", "dangerouslyDisableSandbox", nil}, {"Edit", "replace_all", "false"},
		{"NotebookEdit", "edit_mode", 1}, {"NotebookEdit", "cell_id", 7},
	} {
		i := slices.IndexFunc(cases, func(c struct {
			tool  string
			input m
		}) bool {
			return c.tool == tc.tool
		})
		input := clone(cases[i].input, tc.field, tc.value)
		if a := build(t, cwd, tc.tool, input); !shownWhole(t, a, input) {
			t.Errorf("%s with %s=%#v: %q %s %s", tc.tool, tc.field, tc.value, a.Body, a.BodyKind, a.Tier)
		}
	}
}

func TestMCPCommandShowsAll(t *testing.T) {
	for tool, title := range map[string]string{
		"mcp__ssh__run": "Use ssh: run", "Task": "Use Task", "bash": "Use bash",
	} {
		input := m{"command": "ls", "description": "list", "host": "prod"}
		a := build(t, "/w", tool, input)
		if !shownWhole(t, a, input) || a.Title != title || a.Reason != "" {
			t.Errorf("%s: %q %q %s %s, reason %q", tool, a.Title, a.Body, a.BodyKind, a.Tier, a.Reason)
		}
	}
	// A tool with its own row keeps it.
	input := m{"file_path": "/w/a", "command": "ls"}
	if a := build(t, "/w", "Read", input); !shownWhole(t, a, input) || a.Title != "Read a file" {
		t.Errorf("Read: %q %q %s", a.Title, a.Body, a.Tier)
	}
}

func TestCommandTitles(t *testing.T) {
	const (
		plain      = "Run a command"
		outside    = "Run a command outside the sandbox"
		background = "Run a command in the background"
	)
	for _, tc := range []struct {
		tool        string
		sandbox, bg bool
		title, tier string
	}{
		{"Bash", false, false, plain, "tap"},
		{"Bash", true, false, outside, "hold"},
		{"Bash", false, true, background, "tap"},
		{"Bash", true, true, outside + ", in the background", "hold"},
		{"PowerShell", true, false, outside, "hold"},
		{"Monitor", false, true, background, "hold"},
	} {
		a := build(t, "/w", tc.tool, m{"command": "ls", "dangerouslyDisableSandbox": tc.sandbox, "run_in_background": tc.bg})
		if a.Title != tc.title || a.Tier != tc.tier || a.Body != "ls" || a.BodyKind != model.BodyCommand {
			t.Errorf("%s sandbox=%v background=%v: %q %q %s", tc.tool, tc.sandbox, tc.bg, a.Title, a.Body, a.Tier)
		}
	}
	if a := build(t, "/w", "Bash", m{"command": "rm x", "run_in_background": true}); a.Title != background || a.Tier != "hold" {
		t.Errorf("unsafe in the background: %q %s", a.Title, a.Tier)
	}
}

func TestReplaceAll(t *testing.T) {
	cwd := t.TempDir()
	input := m{"file_path": filepath.Join(cwd, "a.go"), "old_string": "a", "new_string": "b", "replace_all": true}
	a := build(t, cwd, "Edit", input)
	if a.Title != "Edit every match in a file" || a.Tier != "hold" || a.Body != "@ a.go\n-a\n+b" || a.BodyKind != "diff" {
		t.Errorf("true: %q %q %s %s", a.Title, a.Body, a.BodyKind, a.Tier)
	}
	a = build(t, cwd, "Edit", clone(input, "replace_all", false))
	if a.Title != "Edit a file" || a.Tier != "tap" {
		t.Errorf("false: %q %s", a.Title, a.Tier)
	}
}

func TestNotebookModes(t *testing.T) {
	cwd := t.TempDir()
	path := filepath.Join(cwd, "n.ipynb")
	base := m{"notebook_path": path, "new_source": "a\nb\n"}
	with := func(fields m) m {
		out := maps.Clone(base)
		maps.Copy(out, fields)
		return out
	}
	for _, tc := range []struct {
		input       m
		title, body string // an empty body means the whole input
	}{
		{base, "Edit a notebook", "@ n.ipynb\n+a\n+b"},
		{with(m{"edit_mode": "replace", "cell_id": "c1"}), "Edit a notebook", "@ n.ipynb\n cell c1\n+a\n+b"},
		{with(m{"edit_mode": "insert"}), "Add a notebook cell", "@ n.ipynb\n+a\n+b"},
		{with(m{"edit_mode": "insert", "cell_id": "c1", "new_source": ""}), "Add a notebook cell", "@ n.ipynb\n cell c1"},
		// Text for a removed cell is no part of what is shown, so all of it is.
		{with(m{"edit_mode": "delete", "cell_id": "c1"}), "Delete a notebook cell", ""},
		{with(m{"edit_mode": "delete", "cell_id": "c1", "new_source": ""}), "Delete a notebook cell", "@ n.ipynb\n cell c1"},
		{m{"notebook_path": path, "edit_mode": "delete", "cell_id": "c1"}, "Delete a notebook cell", "@ n.ipynb\n cell c1"},
		{with(m{"edit_mode": "move"}), "Edit a notebook", ""},
		{with(m{"edit_mode": ""}), "Edit a notebook", ""},
		{with(m{"edit_mode": nil}), "Edit a notebook", ""},
		{m{"notebook_path": path, "edit_mode": "insert"}, "Add a notebook cell", ""},
	} {
		a := build(t, cwd, "NotebookEdit", tc.input)
		ok := a.Body == tc.body && a.BodyKind == model.BodyDiff
		if tc.body == "" {
			ok = shownWhole(t, a, tc.input)
		}
		if !ok || a.Title != tc.title || a.Tier != "hold" {
			t.Errorf("%v: %q %q %s %s", tc.input, a.Title, a.Body, a.BodyKind, a.Tier)
		}
	}
}

func TestSearchPatterns(t *testing.T) {
	cwd := t.TempDir()
	check := func(tool string, input m, want string) {
		t.Helper()
		if got := build(t, cwd, tool, input).Tier; got != want {
			t.Errorf("%s %v: %s, want %s", tool, input, got, want)
		}
	}
	tap := []any{"**/*.ts", "src/{a,b}/*.go", "*", "a?.txt", "@types/x+y-z_0.ts"}
	hold := []any{
		"/etc/*", "../*", ".env", "{.env,a}", "a/.git/*", "[.]env", "~/*", 3,
		"{a,.env}", "a/{b,..}/c", "a..b", "", "a b", "$HOME/*", `a\b`, "*\n", nil,
	}
	for want, patterns := range map[string][]any{model.TierTap: tap, model.TierHold: hold} {
		for _, p := range patterns {
			check("Glob", m{"pattern": p}, want)
			check("Grep", m{"pattern": "x", "glob": p}, want)
		}
	}
	check("Glob", m{}, model.TierHold)
	check("Grep", m{"pattern": "x"}, model.TierTap)
	// Grep's pattern is the text searched for.
	check("Grep", m{"pattern": "../.env [a-z]+ /etc"}, model.TierTap)
	// The path still has to be safe.
	check("Glob", m{"pattern": "*.go", "path": "/etc"}, model.TierHold)
}

// Two inputs that differ only in a last line break never give the same text,
// wherever the break is part of what is written: a file, a notebook cell, and
// an edit that only adds or only removes.
func TestFinalBreak(t *testing.T) {
	const mark = "\nNo line break at the end"
	cwd := t.TempDir()
	path := filepath.Join(cwd, "a.txt")
	for name, input := range map[string]func(text string) (string, m){
		"a file": func(text string) (string, m) { return "Write", m{"file_path": path, "content": text} },
		"a cell": func(text string) (string, m) { return "NotebookEdit", m{"notebook_path": path, "new_source": text} },
		"an addition": func(text string) (string, m) {
			return "Edit", m{"file_path": path, "old_string": "", "new_string": text}
		},
		"a removal": func(text string) (string, m) {
			return "Edit", m{"file_path": path, "old_string": text, "new_string": ""}
		},
	} {
		for _, text := range []string{"x", "x\ny", "x\n\ny", "\n\nx"} {
			tool, without := input(text)
			_, with := input(text + "\n")
			open, ended := build(t, cwd, tool, without), build(t, cwd, tool, with)
			if !strings.HasSuffix(open.Body, mark) || strings.Contains(ended.Body, mark) || open.Body != ended.Body+mark {
				t.Errorf("%s of %q: %q, with a break %q", name, text, open.Body, ended.Body)
			}
		}
		// A text of nothing has no line that could end.
		tool, nothing := input("")
		if body := build(t, cwd, tool, nothing).Body; strings.Contains(body, mark) {
			t.Errorf("%s of nothing: %q", name, body)
		}
	}
}
