package codex

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"deck/internal/claudecli"
	"deck/internal/hookfile"
	"deck/internal/model"
)

const (
	port = 47999
	hdr  = "/Users/me/Library/Application Support/Deck/hook.hdr"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// folderOf returns every file of dir with its text.
func folderOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		files[e.Name()] = read(t, filepath.Join(dir, e.Name()))
	}
	return files
}

// The command is Claude's with Codex's address and without the entry header.
func TestHookCommand(t *testing.T) {
	// Events that both agents give the same time.
	for _, event := range []string{"Stop", "UserPromptSubmit", "SessionStart", "PostToolUse"} {
		want := claudecli.HookCommand(event, hdr, port)
		want = strings.Replace(want, ` -H "X-Deck-Entry: $CLAUDE_CODE_ENTRYPOINT"`, "", 1)
		want = strings.Replace(want, "/hook/v1/", "/hook/v1/codex/", 1)
		if got := HookCommand(event, hdr, port); got != want {
			t.Errorf("%s\n got %s\nwant %s", event, got, want)
		}
	}
	want := `/usr/bin/curl -sf --noproxy '*' --connect-timeout 0.5 -m 55 -H 'Content-Type: application/json'` +
		` -H @'/Users/o'\''brien/hook.hdr' -H "X-Deck-Ppid: $PPID" --data-binary @-` +
		` 'http://127.0.0.1:47999/hook/v1/codex/PermissionRequest'; exit 0`
	if got := HookCommand("PermissionRequest", "/Users/o'brien/hook.hdr", port); got != want {
		t.Errorf("got %s", got)
	}
	for _, event := range []string{"Interrupt", "SessionEnd"} {
		if got := HookCommand(event, hdr, port); !strings.Contains(got, " -m 2 ") {
			t.Errorf("%s: %s", event, got)
		}
	}
}

// planned is the whole file that is written where there was none.
func planned() string {
	group := func(event, matcher, rest string) string {
		if matcher != "" {
			matcher = "        \"matcher\": \"" + matcher + "\",\n"
		}
		command := strings.ReplaceAll(HookCommand(event, hdr, port), `"`, `\"`)
		command = strings.ReplaceAll(command, `'\''`, `'\\''`)
		return "    \"" + event + "\": [\n      {\n" + matcher +
			"        \"hooks\": [\n          {\n            \"type\": \"command\",\n" +
			"            \"command\": \"" + command + "\",\n" + rest +
			"          }\n        ]\n      }\n    ]"
	}
	const (
		async = "            \"timeout\": 5,\n            \"async\": true\n"
		brief = "            \"timeout\": 3\n"
	)
	return "{\n  \"hooks\": {\n" + strings.Join([]string{
		group("PermissionRequest", "*", "            \"timeout\": 60,\n            \"statusMessage\": \"Checking your phone\"\n"),
		group("SessionStart", "", async),
		group("UserPromptSubmit", "", async),
		group("Stop", "", async),
		group("PostToolUse", "*", async),
		group("Interrupt", "", brief),
		group("SessionEnd", "", brief),
	}, ",\n") + "\n  }\n}\n"
}

func TestInstallIntoNoFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	p, err := PlanInstall(dir, hdr, port)
	if err != nil {
		t.Fatal(err)
	}
	events := []string{"PermissionRequest", "SessionStart", "UserPromptSubmit", "Stop", "PostToolUse", "Interrupt", "SessionEnd"}
	if p.Path != path || p.Before != nil || !slices.Equal(p.Added, events) || !slices.Equal(Events(), events) {
		t.Errorf("plan %q, added %v", p.Path, p.Added)
	}
	if got, want := string(p.After), planned(); got != want {
		t.Errorf("planned\n%s\nwant\n%s", got, want)
	}
	if len(folderOf(t, dir)) != 0 {
		t.Fatal("planning wrote something")
	}
	backup, err := Install(p)
	if err != nil || backup != "" {
		t.Fatalf("Install = %q, %v", backup, err)
	}
	if got := folderOf(t, dir); !maps.Equal(got, map[string]string{"hooks.json": string(p.After)}) {
		t.Errorf("folder %v", got)
	}
	// Turning it on again changes nothing.
	again, err := PlanInstall(dir, hdr, port)
	if err != nil || string(again.After) != string(p.After) {
		t.Errorf("planned again: %v\n%s", err, again.After)
	}
	if n, err := Uninstall(dir, port); n != 7 || err != nil {
		t.Errorf("Uninstall = %d, %v", n, err)
	}
	if got := read(t, path); got != "{}\n" {
		t.Errorf("left %q", got)
	}
}

func TestUninstallBytes(t *testing.T) {
	for name, original := range map[string]string{
		"own hooks": "{\n\t\"description\": \"mine <&>\",\n\t\"hooks\": {\n" +
			"\t\t\"PermissionRequest\": [\n\t\t\t{\"matcher\": \"Bash\", \"hooks\": [{\"type\": \"command\", \"command\": \"check.sh\"}]}\n\t\t],\n" +
			"\t\t\"PreToolUse\": [],\n" +
			"\t\t\"Stop\": [ {\"hooks\": [{\"type\": \"command\",\"command\": \"curl 127.0.0.1:47999/hook/v1/Stop\"}]} ]\n\t}\n}\n",
		"one line":           `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"a"}]}]}}`,
		"a description only": "{\n  \"description\": \"x\"\n}",
		"another port":       `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"curl 127.0.0.1:1/hook/v1/codex/Stop"}]}]}}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "hooks.json")
			write(t, path, original)
			p, err := PlanInstall(dir, hdr, port)
			if err != nil {
				t.Fatal(err)
			}
			if read(t, path) != original {
				t.Fatal("planning changed the file")
			}
			backup, err := Install(p)
			if err != nil || read(t, backup) != original || read(t, path) != string(p.After) {
				t.Fatalf("Install = %q, %v", backup, err)
			}
			if n, err := Uninstall(dir, port); n != 7 || err != nil {
				t.Fatalf("Uninstall = %d, %v", n, err)
			}
			if got := read(t, path); got != original {
				t.Errorf("after\n%q\nwant\n%q", got, original)
			}
		})
	}
}

func TestRefusedFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want error
	}{
		"another key":      {`{"hooks":{},"model":"x"}`, hookfile.ErrShape},
		"another key only": {`{"$schema":"x"}`, hookfile.ErrShape},
		"a capital":        {`{"Hooks":{}}`, hookfile.ErrShape},
		"a list":           {`[]`, hookfile.ErrShape},
		"null":             {`null`, hookfile.ErrShape},
		"hooks a list":     {`{"hooks":[]}`, hookfile.ErrShape},
		"no JSON":          {`{`, hookfile.ErrInvalidJSON},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "hooks.json"), tc.text)
			if _, err := PlanInstall(dir, hdr, port); !errors.Is(err, tc.want) {
				t.Errorf("PlanInstall: %v, want %v", err, tc.want)
			}
			if got := folderOf(t, dir); !maps.Equal(got, map[string]string{"hooks.json": tc.text}) {
				t.Errorf("folder %v", got)
			}
		})
	}
	if got := hookfile.ErrShape.Error(); got != "This settings file has an unexpected hooks section" {
		t.Errorf("text %q", got)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	write(t, path, "  \n")
	p, err := PlanInstall(dir, hdr, port)
	if err != nil || string(p.After) != planned() {
		t.Errorf("an empty file: %v\n%s", err, p.After)
	}
	write(t, path, "{}")
	if _, err := Install(p); !errors.Is(err, hookfile.ErrChanged) || read(t, path) != "{}" {
		t.Errorf("Install over a changed file: %v", err)
	}
}

// Status reads the folder and the two files with company rules, and writes
// nothing.
func TestStatus(t *testing.T) {
	const installedHooks = "installed"
	for name, tc := range map[string]struct {
		hooks, config, requirements, preferences string // "" = no file
		want                                     model.CodexStatus
	}{
		"nothing there": {want: model.CodexStatus{Found: true, Policy: "ok"}},
		"installed":     {hooks: installedHooks, want: model.CodexStatus{Found: true, Installed: true, Policy: "ok"}},
		"other hooks": {hooks: `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"a"}]}]}}`,
			want: model.CodexStatus{Found: true, Policy: "ok"}},
		"requirements": {requirements: "approval_policy = \"never\"\n",
			want: model.CodexStatus{Found: true, Policy: "managed"}},
		"preferences": {preferences: "bplist00", want: model.CodexStatus{Found: true, Policy: "managed"}},
		"managed hooks only": {requirements: "a = 1\r\n  allow_managed_hooks_only = true\r\n", preferences: "x",
			want: model.CodexStatus{Found: true, Policy: "blocked"}},
		"the rule switched off": {requirements: "allow_managed_hooks_only = false\n# allow_managed_hooks_only = true\n",
			want: model.CodexStatus{Found: true, Policy: "managed"}},
		"hooks in config.toml": {config: "model = \"x\"\n\n[[hooks.Stop]]\n", hooks: installedHooks,
			want: model.CodexStatus{Found: true, Installed: true, Policy: "ok", Both: true}},
		"no hooks in config.toml": {config: "[hooks]\n# [[hooks.Stop]]\n [[hooks.Stop]]\n[[hook.Stop]]\n",
			want: model.CodexStatus{Found: true, Policy: "ok"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, system := t.TempDir(), t.TempDir()
			requirements := filepath.Join(system, "requirements.toml")
			preferences := filepath.Join(system, "com.openai.codex.plist")
			for path, text := range map[string]string{
				filepath.Join(dir, "config.toml"): tc.config, requirements: tc.requirements, preferences: tc.preferences,
			} {
				if text != "" {
					write(t, path, text)
				}
			}
			switch tc.hooks {
			case installedHooks:
				p, err := PlanInstall(dir, hdr, port)
				if err == nil {
					_, err = Install(p)
				}
				if err != nil {
					t.Fatal(err)
				}
			case "":
			default:
				write(t, filepath.Join(dir, "hooks.json"), tc.hooks)
			}
			before, systemBefore := folderOf(t, dir), folderOf(t, system)
			got, err := Status(dir, requirements, preferences, port)
			if err != nil || got != tc.want {
				t.Errorf("Status = %+v, %v, want %+v", got, err, tc.want)
			}
			if !maps.Equal(folderOf(t, dir), before) || !maps.Equal(folderOf(t, system), systemBefore) {
				t.Error("Status wrote something")
			}
		})
	}
}

func TestStatusWithoutFolder(t *testing.T) {
	system := t.TempDir()
	missing := filepath.Join(system, "no-codex")
	file := filepath.Join(system, "file")
	write(t, file, "x")
	for _, dir := range []string{missing, file} {
		got, err := Status(dir, filepath.Join(system, "r"), filepath.Join(system, "p"), port)
		if want := (model.CodexStatus{Policy: "ok"}); err != nil || got != want {
			t.Errorf("Status(%s) = %+v, %v", filepath.Base(dir), got, err)
		}
	}

	dir := t.TempDir()
	write(t, filepath.Join(dir, "hooks.json"), "{")
	got, err := Status(dir, filepath.Join(system, "r"), filepath.Join(system, "p"), port)
	if want := (model.CodexStatus{Found: true, Policy: "ok"}); !errors.Is(err, hookfile.ErrInvalidJSON) || got != want {
		t.Errorf("Status = %+v, %v", got, err)
	}
}
