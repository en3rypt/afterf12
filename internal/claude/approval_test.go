package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	p, ok := newPending(model.HookInput{Cwd: cwd, ToolName: tool, ToolInput: raw}, "", "")
	if !ok {
		t.Fatalf("%s %s: not built", tool, raw)
	}
	return p.approval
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
		{"mcp__ssh__run", m{"command": "ls"}, "Run a command", "ls", "command", "hold"},
		{"Bash", m{"command": 1}, "Use Bash", "{\n  \"command\": 1\n}", "json", "hold"},
		{"Write", m{"file_path": in("old.txt"), "content": "a\nb\n"}, "Replace a file", "@ old.txt\n+a\n+b", "diff", "tap"},
		{"Write", m{"file_path": in("sub/new.txt"), "content": ""}, "Create a file", "@ sub/new.txt", "diff", "tap"},
		{"Write", m{"file_path": "/etc/hosts-new", "content": "x"}, "Create a file", "@ /etc/hosts-new\n+x", "diff", "hold"},
		{"NotebookEdit", m{"notebook_path": in("n.ipynb"), "new_source": "a\nb"}, "Edit a notebook", "@ n.ipynb\n+a\n+b", "diff", "hold"},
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
		{"1\n2\n3\n4\n5\nx\n6\n7\n8\n9\n", "1\n2\n3\n4\n5\ny\n6\n7\n8\n9\n", " 3\n 4\n 5\n-x\n+y\n 6\n 7\n 8"},
		{"a\nb", "a\nnew\nb", " a\n+new\n b"},
		{"a\nold\nb", "a\nb", " a\n-old\n b"},
		{"a\na", "a", " a\n-a"},
		{"", "x\ny\n", "+x\n+y"},
		{"x\n", "", "-x"},
		{"x", "x\n", " x\n+"},
		{"same", "same", " same"},
	}
	for _, tc := range cases {
		if got := editDiff("f", tc.before, tc.after); got != "@ f\n"+tc.want {
			t.Errorf("%q → %q: %q", tc.before, tc.after, got)
		}
	}
}

func TestVisible(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"plain text é 日本 🎉", "plain text é 日本 🎉"},
		{"a\nb\tc d", "a\nb\tc d"},
		{"a\rb", `a\u000Db`},
		{"\x00\x1b[31m\x7f\u0085", `\u0000\u001B[31m\u007F\u0085`},
		{"\u202E\u202D\u2066\u2069\u200E", `\u202E\u202D\u2066\u2069\u200E`}, // bidi
		{"\u200B\u200D\ufeff\u00ad", `\u200B\u200D\uFEFF\u00AD`},             // zero width
		{"\u2028\u2029", `\u2028\u2029`},
		{"\u00a0\u2003\u3000", `\u00A0\u2003\u3000`},
		{"\U000E0041", `\U000E0041`},
		{"a\xffb\xc3", `a\uFFFDb\uFFFD`},
		{"\ufffd", "\ufffd"},
		{`\u202E`, `\u202E`},
	}
	for _, tc := range cases {
		if got := visible(tc.in); got != tc.want {
			t.Errorf("visible(%q) = %q, want %q", tc.in, got, tc.want)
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
		"cargo test", "cargo check", "cargo build name", "pytest", "pytest tests/test_a.py::test_b", "make test",
	}
	hold := []string{
		"", " ", "ls ", " ls", "ls  -la", "npm test\n", "npm test\nrm -rf x", "ls\tx",
		"rm -rf node_modules", "sudo ls", "./ls", "/bin/ls", "FOO=1 npm test",
		"ls; rm x", "ls && rm x", "ls | sh", "cat a > b", "cat < a", "echo $HOME", "ls `id`", "ls $(id)", "ls (x)",
		"ls *", "ls ~", "cat 'a'", `cat "a"`, `cat a\ b`, "cat é",
		"cat ../x", "cat a/../../x", "ls ..", "go test ./...", "cat /etc/passwd", "ls /",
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
	for _, dir := range []string{filepath.Join(cwd, "src"), filepath.Join(cwd, ".git"), outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		filepath.Join(cwd, "out"):     outside,
		filepath.Join(cwd, "hidden"):  filepath.Join(cwd, ".git"),
		filepath.Join(cwd, ".alias"):  filepath.Join(cwd, "src"),
		filepath.Join(cwd, "lib"):     filepath.Join(cwd, "src"),
		filepath.Join(cwd, "broken"):  filepath.Join(outside, "missing"),
		filepath.Join(root, "linked"): cwd,
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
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
		{cwd, "", false},
		{"", in("a.go"), false},
		{"relative", "a.go", false},
	}
	for _, tc := range cases {
		for _, tool := range []string{"Edit", "Write"} {
			input := m{"file_path": tc.path, "old_string": "a", "new_string": "b", "content": "c"}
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
	if got := build(t, cwd, "Glob", m{"path": cwd}).Tier; got != model.TierTap {
		t.Errorf("Glob of cwd: %s", got)
	}
}
