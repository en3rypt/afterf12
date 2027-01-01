//go:build e2e

package e2e

// The test of templates (section 72). Its commands are written here. They write
// only into folders of the test. No Claude Code runs: a script stands in for
// it, and cmd/fakehook and a shell run the hooks, as in TestFollow.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// msgOff is what is told to who asks to run or send what is switched off.
const msgOff = "Turn this on in the editor first"

// changeConfig saves the configuration as the editor does: read whole, changed
// and sent back with its revision.
func (d *deck) changeConfig(t *testing.T, change func(config map[string]any)) {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	change(envelope.Config)
	d.admin(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
}

// config is the stored configuration as the editor gets it.
func (d *deck) config(t *testing.T) map[string]any {
	t.Helper()
	return decode[struct {
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil)).Config
}

// objects is the objects of a list of the configuration.
func objects(t *testing.T, list any) []map[string]any {
	t.Helper()
	items, ok := list.([]any)
	if !ok {
		t.Fatalf("no list: %v", list)
	}
	out := make([]map[string]any, len(items))
	for i, item := range items {
		if out[i], ok = item.(map[string]any); !ok {
			t.Fatalf("no object in the list: %v", item)
		}
	}
	return out
}

// appended is the list with more at its end.
func appended(t *testing.T, list any, more ...map[string]any) []any {
	t.Helper()
	all := []any{}
	for _, item := range objects(t, list) {
		all = append(all, item)
	}
	for _, item := range more {
		all = append(all, item)
	}
	return all
}

// named is the object of a list whose field has the value.
func named(t *testing.T, list any, field, value string) map[string]any {
	t.Helper()
	items := objects(t, list)
	i := slices.IndexFunc(items, func(item map[string]any) bool { return item[field] == value })
	if i < 0 {
		t.Fatalf("nothing with the %s %q in %v", field, value, items)
	}
	return items[i]
}

// firstProfile is the profile that the test uses.
func firstProfile(t *testing.T, config map[string]any) map[string]any {
	t.Helper()
	return objects(t, config["profiles"])[0]
}

// keyOn is the key with the label on the page with the ID.
func keyOn(t *testing.T, config map[string]any, page, label string) map[string]any {
	t.Helper()
	return named(t, named(t, firstProfile(t, config)["pages"], "id", page)["keys"], "label", label)
}

// switchOn saves item without "off", which it must have had.
func switchOn(t *testing.T, what string, item map[string]any) {
	t.Helper()
	if item["off"] != true {
		t.Fatalf("%s was not switched off: %v", what, item)
	}
	delete(item, "off")
}

// wantNoFile checks that nothing has written the file.
func wantNoFile(t *testing.T, when, path string) {
	t.Helper()
	if got, err := os.ReadFile(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the command ran %s: %q (%v)", when, got, err)
	}
}

// wantFile checks the whole of what a command has written.
func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("%s: %q (%v), want %q", filepath.Base(path), got, err, want)
	}
}

// TestTemplate: pages exported from one program are imported into a second one
// with an empty data folder. The pages are there, and no path of the first and
// no project name is in the file. A command, a macro and a prompt of it do
// nothing until they are turned on, and then work with the second's project.
func TestTemplate(t *testing.T) {
	logTime(t)
	// The programs get a short name of the test's own, as their home folders are:
	// an export looks for both.
	for _, variable := range []string{"USER", "LOGNAME", "USERNAME"} {
		t.Setenv(variable, "tester")
	}
	const (
		projectName = "marker-project-4b1e"
		folderName  = "marker-folder-9c2a"

		testsKey  = "k_tests"
		buildKey  = "k_build"
		askKey    = "k_ask"
		docsKey   = "k_docs"
		statusKey = "k_status"

		// Scripts are not rewritten, so a command names no folder of this Mac. It
		// is told the project's in the environment.
		command    = `echo ran >> "$DECK_PROJECT_PATH/script-runs"`
		promptText = "Run the tests and say what failed."
	)

	// The first program, with a project, a macro, a prompt and a page.
	first := startDeck(t)
	folder := filepath.Join(t.TempDir(), folderName)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	var profileID string
	first.changeConfig(t, func(config map[string]any) {
		config["projects"] = []model.Project{{ID: "pj_first", Name: projectName, Path: folder}}
		config["prompts"] = []model.Prompt{{ID: "pr_first", Name: "Fix tests", Text: promptText}}
		build := macro("m_first",
			map[string]any{"type": "shell", "cwd": "${project.path}", "script": "echo macro >> macro-runs"},
			// A folder under the home folder, which is written as ~/.
			map[string]any{"type": "shell", "cwd": first.home, "script": "echo home >> home-runs"},
		)
		build["name"], build["project"] = "Build", "pj_first"
		config["macros"] = appended(t, config["macros"], build)
		profile := firstProfile(t, config)
		profileID = profile["id"].(string)
		profile["pages"] = appended(t, profile["pages"], map[string]any{
			"id": "e2e", "name": "Web", "kind": "keys", "keys": []map[string]any{
				// Without an interval, so that it runs only when it is pressed.
				key(testsKey, 2, false, map[string]any{"type": "widget.script", "project": "pj_first", "script": command}),
				key(buildKey, 3, false, map[string]any{"type": "macro", "macro": "m_first"}),
				key(askKey, 4, false, map[string]any{"type": "claude.prompt", "prompt": "pr_first"}),
				key(docsKey, 5, false, map[string]any{"type": "url", "url": "https://example.invalid/docs"}),
				key(statusKey, 8, false, map[string]any{"type": "widget.git", "project": "pj_first"}),
			},
		})
	})

	answer, stored := first.storedConfig(t)
	exported := decode[model.TemplateFile](t, first.admin(t, "POST", "/admin/template/export",
		model.TemplateExport{Profile: profileID, Pages: model.List[string]{"e2e"}, Name: "Web work", Note: "Test and build."}))
	if nowAnswer, nowStored := first.storedConfig(t); !bytes.Equal(nowAnswer, answer) || !bytes.Equal(nowStored, stored) {
		t.Fatalf("the export changed the configuration:\n%s", nowAnswer)
	}
	if len(exported.LeftOut) != 0 {
		t.Fatalf("left out of the export: %q", exported.LeftOut)
	}
	// What is looked for below would mean nothing in a file without the steps.
	var file map[string]any
	if err := json.Unmarshal([]byte(exported.Text), &file); err != nil {
		t.Fatalf("the file is no JSON: %v", err)
	}
	for _, part := range []string{`"cwd": "${project.path}"`, `"cwd": "~/"`, "$DECK_PROJECT_PATH/script-runs"} {
		if !strings.Contains(exported.Text, part) {
			t.Fatalf("the file has no %s:\n%s", part, exported.Text)
		}
	}
	// A path is found here also if it was written with its links resolved, which
	// only puts something before it.
	for what, private := range map[string]string{
		"the data folder":                  first.data,
		"the home folder":                  first.home,
		"the test's temporary folder":      filepath.Dir(filepath.Dir(folder)),
		"the project's name":               projectName,
		"the name of the project's folder": folderName,
	} {
		if strings.Contains(exported.Text, private) {
			t.Errorf("the file holds %s", what)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	first.stop(t)

	// The second program, with a data folder of its own that starts empty, and a
	// project of its own.
	second := startDeck(t, "-claude", followStandIn(t))
	ownFolder := t.TempDir()
	second.changeConfig(t, func(config map[string]any) {
		config["projects"] = []model.Project{{ID: "pj_second", Name: "Mine", Path: ownFolder}}
	})
	scriptRuns := filepath.Join(ownFolder, "script-runs")
	macroRuns := filepath.Join(ownFolder, "macro-runs")
	homeRuns := filepath.Join(second.home, "home-runs")
	noneRan := func(when string) {
		t.Helper()
		for _, path := range []string{scriptRuns, macroRuns, homeRuns} {
			wantNoFile(t, when, path)
		}
	}

	answer, stored = second.storedConfig(t)
	parts := decode[struct {
		Pages    []map[string]any `json:"pages"`
		Macros   []map[string]any `json:"macros"`
		Prompts  []map[string]any `json:"prompts"`
		Projects []model.Hole     `json:"projects"`
		LeftOut  []string         `json:"leftOut"`
	}](t, second.admin(t, "POST", "/admin/template/read", map[string]string{"text": exported.Text}))
	if nowAnswer, nowStored := second.storedConfig(t); !bytes.Equal(nowAnswer, answer) || !bytes.Equal(nowStored, stored) {
		t.Fatalf("reading the file changed the configuration:\n%s", nowAnswer)
	}
	if len(parts.Pages) != 1 || len(parts.Macros) != 1 || len(parts.Prompts) != 1 || len(parts.LeftOut) != 0 ||
		len(parts.Projects) != 1 || parts.Projects[0].Name != "Project 1" || !parts.Projects[0].Needed {
		t.Fatalf("the parts of the file: %+v", parts)
	}

	// What the editor does: the second's project takes the project's place, and
	// the parts are added and saved.
	replaced := 0
	place := func(item map[string]any) {
		if item["project"] == parts.Projects[0].ID {
			item["project"] = "pj_second"
			replaced++
		}
	}
	for _, k := range objects(t, parts.Pages[0]["keys"]) {
		place(k["action"].(map[string]any))
	}
	for _, m := range parts.Macros {
		place(m)
		for _, step := range objects(t, m["steps"]) {
			place(step)
		}
	}
	// The script key, the Git status and the macro.
	if replaced != 3 {
		t.Fatalf("%d places of the project, want 3: %+v", replaced, parts)
	}
	second.changeConfig(t, func(config map[string]any) {
		config["macros"] = appended(t, config["macros"], parts.Macros...)
		config["prompts"] = appended(t, config["prompts"], parts.Prompts...)
		profile := firstProfile(t, config)
		profile["pages"] = appended(t, profile["pages"], parts.Pages...)
	})

	pageID := parts.Pages[0]["id"].(string)
	macroID := parts.Macros[0]["id"].(string)
	promptID := parts.Prompts[0]["id"].(string)
	config := second.config(t)
	page := named(t, firstProfile(t, config)["pages"], "id", pageID)
	var labels []string
	ids := map[string]string{} // of the keys, by label
	for _, k := range objects(t, page["keys"]) {
		label := k["label"].(string)
		labels = append(labels, label)
		ids[label] = k["id"].(string)
	}
	if page["name"] != "Web" || !slices.Equal(labels, []string{testsKey, buildKey, askKey, docsKey, statusKey}) {
		t.Fatalf("the imported page: %v", page)
	}
	if k := keyOn(t, config, pageID, buildKey); k["hold"] != true || k["off"] != nil {
		t.Fatalf("the macro's key is not held, or has a switch of its own: %v", k)
	}
	if k := keyOn(t, config, pageID, statusKey); k["off"] != nil {
		t.Fatalf("the Git status came switched off: %v", k)
	}

	// A phone with full control, and a session that waits for a prompt.
	p := second.pair(t)
	s := p.open(t)
	followCommand := second.installFollow(t)
	payload, err := os.ReadFile(fixture("stop"))
	if err != nil {
		t.Fatal(err)
	}
	var stop struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(payload, &stop); err != nil || stop.SessionID == "" {
		t.Fatalf("the session of the payload: %q, %v", stop.SessionID, err)
	}
	roster, err := json.Marshal([]map[string]any{{
		"pid": 4242, "id": "abcd1234", "cwd": ownFolder, "kind": "interactive",
		"startedAt": time.Now().UnixMilli(), "sessionId": stop.SessionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	second.setRoster(t, string(roster))
	wantOutput(t, second.hook(t, "SessionStart", "session-start").finish(t, patience), nil)
	wantOutput(t, second.hook(t, "Stop", "stop").finish(t, patience), nil)
	waiting := runWaiting(t, followCommand, payload)
	awaitFollow(t, s, stop.SessionID, "the session waits for a prompt", true)

	// refused presses a key and wants the refusal of what is switched off.
	refused := func(what, label string, held bool) {
		t.Helper()
		status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": ids[label], "held": held})
		wantFailure(t, what, status, data, http.StatusConflict, "conflict", msgOff)
	}
	send := func() (int, []byte) {
		t.Helper()
		return p.call(t, "POST", "/api/session", model.SessionRequest{
			RID: newRID(), SessionID: stop.SessionID, Op: "follow", PromptID: promptID, Held: true,
		})
	}

	// Switched off, nothing of it runs or is sent.
	refused("the script key", testsKey, false)
	noneRan("when the switched-off script key was pressed")
	refused("the macro's key", buildKey, true)
	noneRan("when the key of the switched-off macro was pressed")
	refused("the prompt's key", askKey, false)
	refused("the address", docsKey, false)
	status, data := send()
	wantFailure(t, "sending the switched-off prompt", status, data, http.StatusConflict, "conflict", msgOff)
	if !waiting.running() {
		t.Fatalf("a refused send ended the waiting hook: %q", waiting.errOut.String())
	}

	// The script key is turned on and then runs. The macro stays off.
	second.changeConfig(t, func(config map[string]any) {
		switchOn(t, "the script key", keyOn(t, config, pageID, testsKey))
	})
	if started := p.press(t, newRID(), ids[testsKey], false); started.Status != "started" {
		t.Fatalf("press of the script key: %+v", started)
	}
	eventually(t, "the command has written its line", func() bool {
		got, err := os.ReadFile(scriptRuns)
		return err == nil && string(got) == "ran\n"
	})
	refused("the macro's key after the script key was turned on", buildKey, true)
	wantNoFile(t, "of the switched-off macro", macroRuns)
	wantNoFile(t, "of the switched-off macro", homeRuns)

	// The macro is turned on at the macro. Its key had no switch.
	second.changeConfig(t, func(config map[string]any) {
		switchOn(t, "the macro", named(t, config["macros"], "id", macroID))
	})
	run := p.press(t, newRID(), ids[buildKey], true)
	if run.Status != "started" || run.RunID == "" {
		t.Fatalf("press of the macro's key: %+v", run)
	}
	state := await(t, s, "state", "the run ends", func(st stateEvent) bool {
		return slices.ContainsFunc(st.Runs, func(r runView) bool { return r.ID == run.RunID && r.Status != "running" })
	})
	if len(state.Runs) != 1 || state.Runs[0].Status != "ok" {
		t.Fatalf("runs: %+v", state.Runs)
	}
	wantFile(t, macroRuns, "macro\n")
	wantFile(t, homeRuns, "home\n")

	// And the prompt at the prompt.
	second.changeConfig(t, func(config map[string]any) {
		switchOn(t, "the prompt", named(t, config["prompts"], "id", promptID))
	})
	status, data = send()
	if status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
		t.Fatalf("send: %d %s", status, data)
	}
	if got := waiting.result(t); got.code != 2 || !strings.HasSuffix(got.errOut, "\n\n"+promptText+"\n") {
		t.Fatalf("the waiting hook: %+v", got)
	}

	// The program has ended: the refused presses added no run, then or later.
	second.stop(t)
	wantFile(t, scriptRuns, "ran\n")
	wantFile(t, macroRuns, "macro\n")
	wantFile(t, homeRuns, "home\n")
}
