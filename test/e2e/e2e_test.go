//go:build e2e

package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The keys and apps of a first run on the made-up system (sections 11.6 and
// F1's fake platform).
const (
	calendarKey = "k_app0" // Calendar, which is not running at the start
	calendarID  = "com.apple.iCal"
	quieterKey  = "k_voldn"
	startVolume = 38
	volumeStep  = 6
)

// fourEvents is what every stream begins with.
var fourEvents = []string{"hello", "layout", "state", "approvals"}

func TestPairPressUnpair(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)
	if !slices.Equal(s.first, fourEvents) {
		t.Fatalf("first events %v, want %v", s.first, fourEvents)
	}
	hello := decode[helloEvent](t, s.last["hello"])
	if hello.Device.ID != p.id || hello.Device.Name != p.name || hello.Name == "" {
		t.Fatalf("hello: %s", s.last["hello"])
	}
	await(t, s, "layout", "the Calendar key", func(l layoutEvent) bool {
		key, ok := l.key(calendarKey)
		return ok && key.Kind == "app" && key.Ref == calendarID
	})
	if got := d.devices(t); len(got) != 1 || got[0].ID != p.id || !got[0].Online {
		t.Fatalf("devices: %+v", got)
	}

	if answer := p.press(t, newRID(), calendarKey, false); answer.Status != "ok" {
		t.Fatalf("press: %+v", answer)
	}
	await(t, s, "state", "Calendar in front", func(st stateEvent) bool {
		return st.Front == calendarID && slices.Contains(st.Running, calendarID)
	})

	status, data := p.call(t, "POST", "/api/unpair", map[string]string{"rid": newRID()})
	if status != http.StatusOK || decode[actionResponse](t, data).Status != "ok" {
		t.Fatalf("unpair: %d %s", status, data)
	}
	select {
	case <-s.done:
	case <-time.After(patience):
		t.Fatalf("the stream of an unpaired phone is still open after %v", patience)
	}
	status, data = p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": calendarKey, "held": false})
	wantError(t, status, data, http.StatusUnauthorized, "auth")
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after unpair: %+v", got)
	}
}

func TestPairCodeOnce(t *testing.T) {
	d := startDeck(t)
	code := d.offer(t)

	status, data := code.pairOnce(t, "First")
	if status != http.StatusOK {
		t.Fatalf("first pairing: %d %s", status, data)
	}
	first := code.paired(t, data)

	status, data = code.pairOnce(t, "Second")
	wantError(t, status, data, http.StatusUnauthorized, "auth")

	if got := d.devices(t); len(got) != 1 || got[0].ID != first.id || got[0].Name != "First" {
		t.Fatalf("devices: %+v", got)
	}
	answer := decode[struct {
		Status string  `json:"status"`
		Device *device `json:"device"`
	}](t, d.admin(t, "GET", "/admin/pair?id="+code.id, nil))
	if answer.Status != "paired" || answer.Device == nil || answer.Device.ID != first.id {
		t.Fatalf("pair status: %+v", answer)
	}
}

func TestStreamResync(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)
	before := await(t, s, "state", "the first state", func(st stateEvent) bool { return st.Audio.Volume == startVolume })

	s.close()
	eventually(t, "the program notices the dropped stream", func() bool { return !d.devices(t)[0].Online })
	// Things change while the phone is away.
	p.press(t, newRID(), quieterKey, false)
	p.press(t, newRID(), calendarKey, false)

	again := p.open(t)
	if !slices.Equal(again.first, fourEvents) {
		t.Fatalf("events after reconnecting %v, want %v", again.first, fourEvents)
	}
	after := await(t, again, "state", "the state of now", func(st stateEvent) bool {
		return st.Audio.Volume == startVolume-volumeStep && st.Front == calendarID
	})
	if before.Front == after.Front {
		t.Fatalf("front did not change: %q", after.Front)
	}
	layout := decode[layoutEvent](t, again.last["layout"])
	if _, ok := layout.key(quieterKey); !ok {
		t.Fatalf("layout after reconnecting is not whole: %s", again.last["layout"])
	}
	if hello := decode[helloEvent](t, again.last["hello"]); hello.Device.ID != p.id {
		t.Fatalf("hello after reconnecting: %s", again.last["hello"])
	}
}

func TestSameRidOnce(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)

	// The same request twice, each with a signature of its own.
	body := map[string]any{"rid": newRID(), "keyId": quieterKey, "held": false}
	status1, first := p.call(t, "POST", "/api/press", body)
	status2, second := p.call(t, "POST", "/api/press", body)
	if status1 != http.StatusOK || status2 != http.StatusOK || string(first) != string(second) {
		t.Fatalf("answers %d %s and %d %s", status1, first, status2, second)
	}
	once := startVolume - volumeStep
	await(t, s, "state", "one step quieter", func(st stateEvent) bool { return st.Audio.Volume == once })
	// A second effect would show within a second, far longer than the 50 ms the
	// program gathers changes for.
	quiet := time.Now().Add(time.Second)
	for time.Now().Before(quiet) {
		if _, ok := s.next(time.Until(quiet)); ok {
			if v := decode[stateEvent](t, s.last["state"]).Audio.Volume; v != once {
				t.Fatalf("volume %d after the retry, want %d", v, once)
			}
		}
	}

	// Another request ID does count, so the key works more than once.
	p.press(t, newRID(), quieterKey, false)
	await(t, s, "state", "two steps quieter", func(st stateEvent) bool { return st.Audio.Volume == once-volumeStep })
}

func TestRevoke(t *testing.T) {
	d := startDeck(t)
	p := d.pair(t)
	s := p.open(t)

	started := time.Now()
	d.admin(t, "DELETE", "/admin/devices/"+p.id, nil)
	// The bound is what is checked.
	select {
	case <-s.done:
		took(t, "end of the stream after revoking", s.ended.Sub(started), streamEnd)
	case <-time.After(streamEnd):
		t.Fatalf("the stream is still open %v after revoking", time.Since(started))
	}

	status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": quieterKey, "held": false})
	wantError(t, status, data, http.StatusUnauthorized, "auth")
	status, data = p.call(t, "GET", "/api/events", nil)
	wantError(t, status, data, http.StatusUnauthorized, "auth")
	if got := d.devices(t); len(got) != 0 {
		t.Fatalf("devices after revoking: %+v", got)
	}
}

// addPage adds a page of keys, and macros, to the configuration through the
// editor's API.
func (d *deck) addPage(t *testing.T, keys []map[string]any, macros []map[string]any) {
	t.Helper()
	envelope := decode[struct {
		Rev    int            `json:"rev"`
		Config map[string]any `json:"config"`
	}](t, d.admin(t, "GET", "/admin/config", nil))
	profile := envelope.Config["profiles"].([]any)[0].(map[string]any)
	profile["pages"] = append(profile["pages"].([]any),
		map[string]any{"id": "e2e", "name": "E2E", "kind": "keys", "keys": keys})
	all := envelope.Config["macros"].([]any)
	for _, m := range macros {
		all = append(all, m)
	}
	envelope.Config["macros"] = all
	d.admin(t, "PUT", "/admin/config", map[string]any{"rev": envelope.Rev, "config": envelope.Config})
}

func key(id string, slot int, hold bool, action map[string]any) map[string]any {
	return map[string]any{
		"id": id, "slot": slot, "w": 1, "h": 1, "label": id, "icon": map[string]any{"type": "auto"}, "hold": hold, "action": action,
	}
}

func macro(id string, steps ...map[string]any) map[string]any {
	return map[string]any{
		"id": id, "name": id, "icon": map[string]any{"type": "symbol", "value": "run"}, "steps": steps,
	}
}

func TestMacroRun(t *testing.T) {
	d := startDeck(t)
	proof := filepath.Join(t.TempDir(), "proof.txt")
	d.addPage(t,
		[]map[string]any{key("k_e2e", 2, true, map[string]any{"type": "macro", "macro": "m_e2e"})},
		[]map[string]any{
			macro("m_e2e",
				map[string]any{"type": "shell", "script": "echo e2e-macro-output; echo ran >> '" + proof + "'"},
				map[string]any{"type": "delay", "ms": 10},
			),
			// Run from the editor below: its first step fails with "Keep going".
			macro("m_on",
				map[string]any{"type": "shell", "script": "exit 3", "onError": "continue"},
				map[string]any{"type": "shell", "script": "echo e2e-after-failure"},
			),
		})

	p := d.pair(t)
	s := p.open(t)
	await(t, s, "layout", "the macro's key", func(l layoutEvent) bool {
		k, ok := l.key("k_e2e")
		return ok && k.Kind == "macro" && k.Hold
	})

	// A hold key does nothing for a tap.
	status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": "k_e2e", "held": false})
	wantError(t, status, data, http.StatusConflict, "hold")

	answer := p.press(t, newRID(), "k_e2e", true)
	if answer.Status != "started" || answer.RunID == "" {
		t.Fatalf("press: %+v", answer)
	}
	state := await(t, s, "state", "the run ends", func(st stateEvent) bool {
		return len(st.Runs) == 1 && st.Runs[0].ID == answer.RunID && st.Runs[0].Status != "running"
	})
	if r := state.Runs[0]; r.Status != "ok" || r.Step != 2 || r.Steps != 2 {
		t.Fatalf("run: %+v", r)
	}

	status, data = p.call(t, "GET", "/api/run?id="+answer.RunID, nil)
	detail := decode[struct {
		ID       string   `json:"id"`
		Status   string   `json:"status"`
		ExitCode *int     `json:"exitCode"`
		Tail     []string `json:"tail"`
	}](t, data)
	if status != http.StatusOK || detail.ID != answer.RunID || detail.Status != "ok" ||
		detail.ExitCode == nil || *detail.ExitCode != 0 || !slices.Contains(detail.Tail, "e2e-macro-output") {
		t.Fatalf("run detail: %d %s", status, data)
	}
	// Once, although the key was pressed twice.
	if got, err := os.ReadFile(proof); err != nil || string(got) != "ran\n" {
		t.Fatalf("the script's file: %q, %v", got, err)
	}

	// A step that fails with "Keep going" does not end the run, and is listed.
	started := decode[actionResponse](t, d.admin(t, "POST", "/admin/macro/run", map[string]string{"macroId": "m_on"}))
	if started.Status != "started" || started.RunID == "" {
		t.Fatalf("test run: %+v", started)
	}
	type runAnswer struct {
		Run    runView `json:"run"`
		Detail struct {
			Status string   `json:"status"`
			Tail   []string `json:"tail"`
			Failed []int    `json:"failed"`
		} `json:"detail"`
	}
	var raw []byte
	var view runAnswer
	eventually(t, "the test run ends", func() bool {
		raw = d.admin(t, "GET", "/admin/macro/run?id="+started.RunID, nil)
		view = decode[runAnswer](t, raw)
		return view.Run.Status != "running"
	})
	if view.Run.Status != "ok" || view.Run.Step != 2 || view.Detail.Status != "ok" ||
		!slices.Equal(view.Detail.Failed, []int{1}) ||
		!slices.Equal(view.Detail.Tail, []string{"Step 1 failed: Exit code 3", "e2e-after-failure"}) {
		t.Fatalf("test run: %s", raw)
	}
}

// TestQuitFromEditor: the editor's Quit is answered first and then ends the
// program.
func TestQuitFromEditor(t *testing.T) {
	d := startDeck(t)
	d.gone = true // the test ends it; cleanup still stops it if it lives on
	started := time.Now()
	// admin fails the test unless the answer is 200.
	answer := decode[actionResponse](t, d.admin(t, "POST", "/admin/quit", nil))
	if answer.Status != "ok" {
		t.Errorf("quit: %+v", answer)
	}
	// The bound is what is checked.
	if !d.wait(exitLimit) {
		t.Fatalf("the program still lives %v after POST /admin/quit", time.Since(started))
	}
	took(t, "exit after POST /admin/quit", d.ended.Sub(started), exitLimit)
	if d.err != nil {
		t.Errorf("the program after POST /admin/quit: %v", d.err)
	}
}

func TestSecondInstance(t *testing.T) {
	d := startDeck(t)
	seen := len(editorLine.FindAllString(d.out.String(), -1))

	second := start(t, d.command())
	t.Cleanup(func() {
		if second.running() {
			_ = second.cmd.Process.Kill()
			<-second.done
		}
	})
	if !second.wait(patience) {
		t.Fatalf("the second launch still runs after %v", time.Since(second.started))
	}
	if second.err != nil {
		t.Fatalf("the second launch: %v after %v\n%s", second.err, second.ended.Sub(second.started), second.errOut.String())
	}
	t.Logf("TIME second launch: %v", second.ended.Sub(second.started).Round(time.Millisecond))
	if out := second.out.String(); out != "" {
		t.Errorf("the second launch printed %q", out)
	}

	// The first shows the editor, with a code that works.
	eventually(t, "a second Editor: line", func() bool {
		return len(editorLine.FindAllString(d.out.String(), -1)) == seen+1
	})
	codes := editorLine.FindAllStringSubmatch(d.out.String(), -1)
	code := codes[len(codes)-1][2]
	if code == d.code {
		t.Fatal("the same sign-in code again")
	}
	d.token = d.login(t, code)
	d.devices(t)
	if !d.running() {
		t.Fatal("the first program ended")
	}
}

func TestNoSecretsInLog(t *testing.T) {
	d := startDeck(t)
	d.installHooks(t)

	// Texts that must not be written down, each one findable.
	const (
		script    = "marker-script-6f1c"
		clipboard = "marker-clipboard-93ab"
		address   = "marker-address-27de"
	)
	d.addPage(t,
		[]map[string]any{
			key("k_clip", 2, false, map[string]any{"type": "clipboard", "text": clipboard}),
			key("k_url", 3, false, map[string]any{"type": "url", "url": "https://example.invalid/" + address}),
			key("k_gone", 4, false, map[string]any{"type": "app", "app": "com.example.missing"}),
			key("k_fail", 5, true, map[string]any{"type": "macro", "macro": "m_fail"}),
		},
		[]map[string]any{macro("m_fail",
			map[string]any{"type": "shell", "script": "echo " + script + "; exit 3", "onError": "continue"},
		)})

	p := d.pair(t)
	s := p.open(t)

	p.press(t, newRID(), "k_clip", false)
	p.press(t, newRID(), "k_url", false)
	status, data := p.call(t, "POST", "/api/press", map[string]any{"rid": newRID(), "keyId": "k_gone", "held": false})
	wantError(t, status, data, http.StatusInternalServerError, "failed")
	p.press(t, newRID(), "k_fail", true)
	await(t, s, "state", "the failing macro ends", func(st stateEvent) bool {
		return len(st.Runs) == 1 && st.Runs[0].Status == "ok"
	})

	// One prompt of each kind, answered in several ways, and the events around
	// them.
	answer := func(fixture, decision string, held bool, more map[string]any) {
		h := d.hook(t, "PermissionRequest", fixture)
		item := awaitItem(t, s)
		p.mustDecide(t, item.ID, decision, held, more)
		h.finish(t, patience)
		awaitNoItem(t, s)
	}
	answer("permission-bash", "allow", false, nil)
	answer("permission-bash-danger", "deny", false, nil)
	answer("permission-question", "answer", false, map[string]any{"answers": map[string]string{"Which framework?": "React"}})
	answer("permission-edit", "release", false, nil)
	answer("permission-write", "release", false, nil)
	answer("permission-plan", "deny", false, nil)
	answer("permission-mcp", "allow", true, nil)
	for event, fixture := range map[string]string{
		"UserPromptSubmit": "prompt-submit",
		"PreToolUse":       "pre-tool-bash",
		"PostToolUse":      "post-tool-bash",
		"Notification":     "notification-permission",
		"Stop":             "stop",
	} {
		d.hook(t, event, fixture).finish(t, patience)
	}

	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(d.data, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	hookToken, ok := strings.CutPrefix(read("hook.hdr"), "X-Deck-Hook: ")
	if !ok {
		t.Fatal("hook.hdr has an unexpected form")
	}
	secrets := map[string]string{
		"the hook token":        hookToken,
		"the control token":     read("control.token"),
		"the editor's token":    d.token,
		"the sign-in code":      d.code,
		"the pairing secret":    p.secret,
		"the pairing address":   p.url,
		"the device key":        b64.EncodeToString(p.key),
		"a command":             "npm test",
		"another command":       "rm -rf node_modules",
		"a command's reason":    "Run test suite",
		"another reason":        "Remove node_modules",
		"a question":            "Which framework?",
		"a prompt":              "Fix the tests",
		"an edited line":        "const port",
		"written content":       "update the changelog",
		"a plan's text":         "rate limiting",
		"a tool's input":        "Login fails after the token expires",
		"a macro's script":      script,
		"clipboard text":        clipboard,
		"a key's address":       address,
		"a path to a session":   "t.jsonl",
		"a request's signature": p.sigs[len(p.sigs)-1],
	}
	for i, sig := range p.sigs {
		secrets["signature "+string(rune('A'+i%26))+strings.Repeat("'", i/26)] = sig
	}

	// The program writes its last lines while it stops.
	d.stop(t)
	logs := map[string]string{"stderr": d.errOut.String()}
	files, err := os.ReadDir(filepath.Join(d.data, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		logs["logs/"+f.Name()] = read(filepath.Join("logs", f.Name()))
	}
	// The search means something only if the log did record these actions.
	for _, line := range []string{"phone paired", "event=PermissionRequest", "action failed", "macro step failed"} {
		if !strings.Contains(logs["logs/afterf12.log"], line) {
			t.Errorf("afterf12.log has no line with %q", line)
		}
	}
	for name, text := range logs {
		for what, secret := range secrets {
			if len(secret) < 6 {
				t.Fatalf("%s is too short to search for", what)
			}
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %s", name, what)
			}
		}
	}
}
