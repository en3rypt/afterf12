package agent

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// A test result is shown only for one plain test command whose exit code is
// known. internal/claude reads the same table of commands.
func TestRule61(t *testing.T) {
	data, err := os.ReadFile("testdata/testcommands.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Command, Name string // no name: the command doesn't count
		Background    bool
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 40 {
		t.Fatalf("%d commands", len(rows))
	}
	covered := map[string]bool{}
	for _, r := range rows {
		name, ok := NamedTest("Bash", r.Command, r.Background)
		if name != r.Name || ok != (r.Name != "") {
			t.Errorf("%q, background %v: %q %v, want %q", r.Command, r.Background, name, ok, r.Name)
		}
		if words, simple := simpleCommand(r.Command); simple && ok {
			for _, c := range testCommands {
				if begins(words, c.begins) {
					covered[c.begins] = true
				}
			}
		}
	}
	for _, c := range testCommands {
		if !covered[c.begins] {
			t.Errorf("no command for %q", c.begins)
		}
	}

	for _, tool := range []string{"PowerShell", "Monitor", "bash", ""} {
		if name, ok := NamedTest(tool, "go test", false); ok {
			t.Errorf("tool %q: %q", tool, name)
		}
	}

	passed, failed := &TestRun{Name: "go test", OK: true}, &TestRun{Name: "go test"}
	for _, tc := range []struct {
		title     string
		got, want *TestRun
	}{
		{"passed", PassedTest("go test", false), passed},
		{"interrupted", PassedTest("go test", true), nil},
		{"failed", FailedTest("go test", false, "Exit code 1\n--- FAIL: TestX"), failed},
		{"the exit code alone", FailedTest("go test", false, "Exit code 1"), failed},
		{"exit code 125", FailedTest("go test", false, "Exit code 125"), failed},
		{"not executable", FailedTest("go test", false, "Exit code 126"), nil},
		{"not found", FailedTest("go test", false, "Exit code 127\nzsh: command not found: go"), nil},
		{"ended by Ctrl-C", FailedTest("go test", false, "Exit code 130"), nil},
		{"killed", FailedTest("go test", false, "Exit code 137"), nil},
		{"a code too large to read", FailedTest("go test", false, "Exit code 99999999999999999999"), nil},
		{"a failing cd", FailedTest("go test", false, "Exit code 1\ncd: no such file or directory: web"), failed},
		{"a CR before the line end", FailedTest("go test", false, "Exit code 2\r\nFAIL"), failed},
		{"failed, interrupted", FailedTest("go test", true, "Exit code 1"), nil},
		{"no exit code line", FailedTest("go test", false, "exit 1"), nil},
		{"the exit code later", FailedTest("go test", false, "Command timed out\nExit code 1"), nil},
		{"more on the line", FailedTest("go test", false, "Exit code 1 of the shell"), nil},
		{"no number", FailedTest("go test", false, "Exit code \n"), nil},
		{"no message", FailedTest("go test", false, ""), nil},
	} {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.title, tc.got, tc.want)
		}
	}
}

func TestPushes(t *testing.T) {
	for command, want := range map[string]bool{
		"git push": true, "git push -u origin feature 2>&1": true, "cd web && git push --force-with-lease": true,
		"GH_PAGER= gh pr create --fill": true, "gh pr view 12": false, "gh pr checks": false,
		"git pull": false, "git pushd": false, "git -C web push": true, "echo git push": true, "gh prx": false,
		"gh issue list": false, "git commit -m x && git push": true, "git push | tee log": true, "": false,
		"git add -A && git commit -m x && git push":                  true,
		"gh pr create --body \"$(cat <<EOF\nWhat changed.\nEOF\n)\"": true,
		"gh pr ready": true, "gh pr merge 12 --squash": true, "gh pr close 12": true, "gh pr reopen 12": true,
		"gh pr edit 12 --add-label x": true, "gh pr review --approve": true,
		"git stash push": false, "git pushed": false, "mygit push": false, "gh pr checks --watch": false,
		"gh pr view": false, "my-git push": false, "gh pr created": false,
	} {
		if got := Pushes("Bash", command); got != want {
			t.Errorf("%q: %v", command, got)
		}
	}
	if Pushes("PowerShell", "git push") {
		t.Error("another tool pushes")
	}
}
