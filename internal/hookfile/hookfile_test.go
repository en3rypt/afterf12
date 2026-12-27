package hookfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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

// Two hooks of one event, the second of which wakes the agent.
func TestRewakeAndHas(t *testing.T) {
	const mark = "127.0.0.1:47801/hook/"
	const original = "{}\n"
	path := filepath.Join(t.TempDir(), "hooks.json")
	has := func(text string, want bool) {
		t.Helper()
		if got, err := Has(path, text); got != want || err != nil {
			t.Errorf("Has(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	has(mark+"wait", false) // no file
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	has(mark+"wait", false)
	p, err := PlanInstall(path, mark, []Event{
		{Name: "Stop", Command: mark + "b", Timeout: 5},
		{Name: "Stop", Command: mark + "wait", Timeout: 60, Rewake: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "127.0.0.1:47801/hook/b",
            "timeout": 5
          }
        ]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "127.0.0.1:47801/hook/wait",
            "timeout": 60,
            "asyncRewake": true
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
	if !slices.Equal(p.Added, []string{"Stop"}) {
		t.Errorf("Added = %v", p.Added)
	}
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	has(mark+"wait", true)
	has(mark+"b", true)
	has(mark+"c", false)
	if n, err := Uninstall(path, mark); n != 2 || err != nil {
		t.Errorf("Uninstall = %d, %v", n, err)
	}
	has(mark+"wait", false)
	if got, err := os.ReadFile(path); err != nil || string(got) != original {
		t.Errorf("after: %q, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Has(path, mark); !errors.Is(err, ErrInvalidJSON) {
		t.Errorf("invalid: %v", err)
	}
}
