package hookfile

import (
	"os"
	"path/filepath"
	"testing"
)

// Planning, writing and removing are tested with Claude's events in
// internal/claudecli. Here is what those events don't use.
func TestStatusAndAsync(t *testing.T) {
	const mark = "127.0.0.1:47801/hook/"
	const original = "{}\n"
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := PlanInstall(path, mark, []Event{
		{Name: "PermissionRequest", Matcher: "*", Command: mark + "a", Status: "Checking", Timeout: 60},
		{Name: "Stop", Command: mark + "b", Timeout: 5, Async: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "hooks": {
    "PermissionRequest": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "127.0.0.1:47801/hook/a",
            "timeout": 60,
            "statusMessage": "Checking"
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "127.0.0.1:47801/hook/b",
            "timeout": 5,
            "async": true
          }
        ]
      }
    ]
  }
}
`
	if string(p.After) != want {
		t.Errorf("planned:\n%s", p.After)
	}
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	if n, err := Uninstall(path, mark); n != 2 || err != nil {
		t.Errorf("Uninstall = %d, %v", n, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != original {
		t.Errorf("after: %q, %v", got, err)
	}
}
