package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/store"
)

func TestAssembled(t *testing.T) {
	g := startAgent(t, "-claude", stubClaude(t))

	for _, base := range []string{g.phoneURL, g.editor} {
		status, data := call(t, http.MethodGet, base+"/", "")
		if status != http.StatusOK || !strings.Contains(string(data), brand.Name) {
			t.Fatalf("GET %s/: %d", base, status)
		}
	}

	line := editorLine.FindStringSubmatch(g.stdout.String())
	if line[2] != strconv.Itoa(g.adminPort) {
		t.Fatalf("editor line %q names another port", line[1])
	}
	token := signIn(t, g.editor, line[3])

	// The first run saved the default configuration.
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	if _, err := os.Stat(filepath.Join(g.data, "config.json")); err != nil {
		t.Fatal(err)
	}
	pages := config.Config.Profiles[0].Pages
	// Ten of the twenty Dock apps and the system keys, the other ten, sessions.
	if len(pages) != 3 || pages[2].Kind != model.PageSessions || len(pages[0].Keys) != 14 || len(pages[1].Keys) != 10 {
		t.Fatalf("default config: %d pages", len(pages))
	}
	apps := get[[]model.AppView](t, g.editor, token, "/admin/apps")
	if !slices.ContainsFunc(apps, func(a model.AppView) bool { return a.Name == "Notes" && a.Pinned && a.Icon != "" }) {
		t.Error("Notes is not a Dock app with an icon")
	}

	p := pairPhone(t, g.editor, token)
	if p.base != g.phoneURL {
		t.Fatalf("pair address %q, want %q", p.base, g.phoneURL)
	}
	s := p.stream(t)

	layout := event(t, s, model.EvLayout, func(l model.Layout) bool { return len(l.Profiles) == 1 })
	icon := layout.Profiles[0].Pages[0].Keys[0].Icon.App
	if status, _ := call(t, http.MethodGet, p.base+icon, ""); status != http.StatusOK {
		t.Errorf("GET %s: %d", icon, status)
	}

	// The platform's state, and the roster polled when the phone connected.
	state := event(t, s, model.EvState, func(st model.State) bool { return st.Claude.Roster == "ok" })
	if state.Front != "com.apple.Notes" || len(state.Running) != 4 || state.Audio.Volume != 38 || !state.Audio.HasMic {
		t.Errorf("state: %+v", state)
	}
	if state.Claude.Installed {
		t.Error("hooks reported as installed")
	}
	if len(state.Sessions) != 1 || state.Sessions[0].Name != "nightly build" || state.Sessions[0].Status != model.StBusy {
		t.Errorf("sessions: %+v", state.Sessions)
	}

	// A press reaches the platform, and its event reaches the phone.
	p.press(t, "k_volup")
	event(t, s, model.EvState, func(st model.State) bool { return st.Audio.Volume == 44 })

	// A saved configuration reaches the phone.
	config.Config.Profiles[0].Name = "Desk"
	saveConfig(t, g.editor, token, config)
	event(t, s, model.EvLayout, func(l model.Layout) bool { return l.Profiles[0].Name == "Desk" })

	// A held approval.
	const command = "rm -rf ./marker-of-the-command"
	hook := askPermission(t, g.editor, g.data, "sess-hook", command)
	event(t, s, model.EvApprovals, func(a model.Approvals) bool { return len(a.Items) == 1 })
	event(t, s, model.EvState, func(st model.State) bool {
		return slices.ContainsFunc(st.Sessions, func(x model.Session) bool {
			return x.ID == "sess-hook" && x.Status == model.StApproval
		})
	})
	select {
	case <-hook.done:
		t.Fatal("the hook was not held")
	default:
	}

	// Stopping releases it at once, with the phone still connected.
	before := time.Now()
	g.stop()
	hook.released(t)
	if d := hook.at.Sub(before); d > time.Second {
		t.Errorf("released after %v", d)
	}
	g.end()
	select {
	case <-s.ended:
	case <-time.After(patience):
		t.Error("the stream stayed open")
	}
	for _, port := range []int{g.port, g.adminPort} {
		l, err := listen(loopback, port)
		if err != nil {
			t.Errorf("port %d is still open: %v", port, err)
			continue
		}
		l.Close()
	}

	log, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil {
		t.Fatal(err)
	}
	hookToken, _ := os.ReadFile(filepath.Join(g.data, "hook.hdr"))
	controlToken, _ := os.ReadFile(filepath.Join(g.data, "control.token"))
	for name, secret := range map[string]string{
		"the command":      command,
		"the login code":   line[3],
		"the hook token":   strings.TrimSpace(strings.TrimPrefix(string(hookToken), "X-Deck-Hook: ")),
		"the control text": string(controlToken),
		"a pairing text":   "#p=",
	} {
		if secret == "" || strings.Contains(string(log), secret) || strings.Contains(g.stderr.String(), secret) {
			t.Errorf("%s is in the log", name)
		}
	}
	if !strings.Contains(g.stderr.String(), "msg=started") || !strings.Contains(string(log), "msg=started") {
		t.Error("the log does not go to both stderr and the file")
	}
}

func saveConfig(t *testing.T, editor, token string, c model.ConfigEnvelope) {
	t.Helper()
	body := mustJSON(t, c)
	status, data := call(t, http.MethodPut, editor+"/admin/config", body, "Authorization", "Bearer "+token)
	if status != http.StatusOK {
		t.Fatalf("save: %d %s", status, data)
	}
}

func TestSingleInstance(t *testing.T) {
	g := startAgent(t)
	lines := func() int { return len(editorLine.FindAllString(g.stdout.String(), -1)) }

	// The same data folder: the first is asked to open the editor.
	out, errOut := &syncBuffer{}, &syncBuffer{}
	if code := run(context.Background(), g.args, out, errOut); code != 0 {
		t.Fatalf("second launch: exit %d, %s", code, errOut.String())
	}
	if out.String() != "" || errOut.String() != "" {
		t.Errorf("second launch printed %q %q", out.String(), errOut.String())
	}
	eventually(t, "the first prints the address again", func() bool { return lines() == 2 })

	// Another data folder on the same port has no token the first accepts.
	other := slices.Clone(g.args)
	other[slices.Index(other, "-data")+1] = t.TempDir()
	errOut = &syncBuffer{}
	if code := run(context.Background(), other, out, errOut); code != 1 {
		t.Fatalf("other folder: exit %d", code)
	}
	if want := "Port " + strconv.Itoa(g.adminPort) + " is in use\n"; errOut.String() != want {
		t.Errorf("other folder printed %q, want %q", errOut.String(), want)
	}
	if lines() != 2 {
		t.Error("the other folder opened the editor")
	}
}

func TestPhonePortInUse(t *testing.T) {
	taken, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	g := startAgent(t, "-port", strconv.Itoa(portOf(taken)))
	want := "port=" + strconv.Itoa(portOf(taken))
	if !strings.Contains(g.stderr.String(), "phone port not opened") || !strings.Contains(g.stderr.String(), want) {
		t.Errorf("no log line: %s", g.stderr.String())
	}
}

func TestSecondStartKeepsConfig(t *testing.T) {
	g := startAgent(t)
	g.end()
	path := filepath.Join(g.data, "config.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // starts and stops at once
	if code := run(ctx, g.args, &syncBuffer{}, &syncBuffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Error("the configuration changed")
	}
}

// A first run can find a phone, where only the configuration was lost. It then
// opens the phones, not the first page.
func TestFirstRunWithAPhone(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app{store: s}
	if got := a.firstPage(); got != "" {
		t.Errorf("with no phone the first run opens %q", got)
	}
	if err := s.PutDevice(model.Device{ID: "d_1", Name: "Pixel", Key: "a2V5"}); err != nil {
		t.Fatal(err)
	}
	if got := a.firstPage(); got != pagePhones {
		t.Errorf("with a phone the first run opens %q", got)
	}
}

// TestMenuAndEvents drives the program through the fake platform, without
// developer mode and without the network.
func TestMenuAndEvents(t *testing.T) {
	home := ownHome(t)
	t.Setenv("CODEX_HOME", "") // a first run looks for the Codex folder
	adminListener, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	out := &syncBuffer{}
	a := &app{
		opts:      options{fake: true, port: freePort(t)},
		log:       slog.New(slog.DiscardHandler),
		ctx:       ctx,
		stdout:    out,
		adminPort: portOf(adminListener),
		changed:   make(chan struct{}, 1),
	}
	data := t.TempDir()
	fresh, err := a.open(data)
	if err != nil || !fresh {
		t.Fatalf("open: fresh %v, %v", fresh, err)
	}
	if a.home != home {
		t.Fatalf("home %q", a.home)
	}
	a.assemble(t.TempDir())
	a.start(adminListener)
	ui := a.platform.(*fake.Fake)
	done := make(chan error, 1)
	go func() { done <- a.runUI(fresh, quit) }()

	opened := func() (list []*url.URL) {
		for _, c := range ui.CallsTo("OpenURL") {
			u, err := url.Parse(c.Args[0].(string))
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, u)
		}
		return list
	}
	editor := "127.0.0.1:" + strconv.Itoa(a.adminPort)
	// No phone is paired, so it is the first page, which welcomes and holds a code.
	eventually(t, "the first run opens the editor", func() bool { return len(opened()) == 1 })
	if u := opened()[0]; u.Host != editor || !strings.HasPrefix(u.Fragment, "c=") || strings.Contains(u.Fragment, "&p=") {
		t.Errorf("first run opened %s", u.Redacted())
	}

	item := func(id string) platform.MenuItem {
		for _, i := range ui.Menu() {
			if i.ID == id {
				return i
			}
		}
		return platform.MenuItem{}
	}
	status := func(want string) func() bool {
		return func() bool { return item(menuStatus).Title == want }
	}
	eventually(t, "the menu appears", status("No phone connected"))
	if !item(menuAnswer).Disabled {
		t.Error("answering is offered with nothing pending")
	}

	ui.ClickMenu(menuOpen)
	eventually(t, "Open editor opens it", func() bool { return len(opened()) == 2 })
	if u := opened()[1]; !strings.HasPrefix(u.Fragment, "c=") || strings.Contains(u.Fragment, "&p=") {
		t.Errorf("Open editor opened %s", u.Redacted())
	}
	ui.ClickMenu(menuConnect)
	eventually(t, "Connect a phone opens it", func() bool { return len(opened()) == 3 })
	if u := opened()[2]; !strings.HasSuffix(u.Fragment, "&p=phones") {
		t.Errorf("Connect a phone opened %s", u.Redacted())
	}
	if out.String() != "" {
		t.Errorf("printed %q outside developer mode", out.String())
	}

	// Opening the app again is the way in when the menu bar item is hidden.
	ui.ClickMenu(platform.MenuReopen)
	eventually(t, "opening the app again opens the editor", func() bool { return len(opened()) == 4 })
	if u := opened()[3]; u.Host != editor || !strings.HasPrefix(u.Fragment, "c=") || strings.Contains(u.Fragment, "&p=") {
		t.Errorf("opening the app again opened %s", u.Redacted())
	}
	a.opts.dev = true
	ui.ClickMenu(platform.MenuReopen)
	a.opts.dev = false
	printed := editorLine.FindStringSubmatch(out.String())
	if printed == nil {
		t.Fatal("no editor address printed")
	}
	signIn(t, "http://"+editor, printed[3]) // the code is a new one, so it works

	ui.ClickMenu(menuLogin)
	if !ui.LoginItem() || !item(menuLogin).Checked {
		t.Error("start at login is not on")
	}

	// The editor's settings page changes the check mark too.
	base := "http://" + editor
	token := signIn(t, base, a.admin.NewCode())
	code, body := call(t, http.MethodPut, base+"/admin/system", `{"login":false}`, "Authorization", "Bearer "+token)
	if code != http.StatusOK || item(menuLogin).Checked {
		t.Errorf("turning it off in the editor: %d %s", code, body)
	}

	awake := func() []bool {
		var list []bool
		for _, c := range ui.CallsTo("KeepResponsive") {
			list = append(list, c.Args[0].(bool))
		}
		return list
	}
	p := pairPhone(t, base, token)
	s := p.stream(t)
	eventually(t, "one phone", status("1 phone connected"))
	eventually(t, "responsive for the phone", func() bool { return slices.Equal(awake(), []bool{true}) })
	second := p.stream(t)
	if !status("1 phone connected")() {
		t.Error("two streams of one phone count twice")
	}

	ui.SetFront("com.apple.Safari")
	event(t, s, model.EvState, func(st model.State) bool { return st.Front == "com.apple.Safari" })
	ui.SetRunning("com.apple.Safari")
	event(t, s, model.EvState, func(st model.State) bool { return slices.Equal(st.Running, []string{"com.apple.Safari"}) })
	ui.SetAudio(platform.Audio{Volume: 12, MicMuted: true, HasMic: true})
	event(t, s, model.EvState, func(st model.State) bool { return st.Audio.Volume == 12 && st.Audio.MicMuted })
	ui.Emit(platform.Woke)

	hook := askPermission(t, base, data, "sess-1", "make deploy")
	eventually(t, "an approval in the menu", status("1 approval waiting"))
	eventually(t, "attention", ui.Attention)
	if item(menuAnswer).Disabled {
		t.Error("answering at the computer is disabled")
	}

	ui.ClickMenu(menuAnswer)
	hook.released(t)
	eventually(t, "no more attention", func() bool { return !ui.Attention() })
	event(t, s, model.EvState, func(st model.State) bool {
		return len(st.Sessions) == 1 && st.Sessions[0].Status == model.StWaiting
	})

	s.close()
	second.close()
	eventually(t, "the phones are gone", status("No phone connected"))
	eventually(t, "not held responsive any longer", func() bool { return slices.Equal(awake(), []bool{true, false}) })

	ui.ClickMenu(menuQuit)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(patience):
		t.Fatal("Quit did not end the main loop")
	}
	a.stop()
}

func TestMenuText(t *testing.T) {
	for want, s := range map[string]menuState{
		"No phone connected":   {},
		"1 phone connected":    {phones: 1},
		"2 phones connected":   {phones: 2},
		"1 approval waiting":   {phones: 1, pending: 1},
		"2 approvals waiting":  {pending: 2},
		"Port 47800 is in use": {phones: 1, pending: 2, blocked: 47800},
	} {
		if got := statusText(s); got != want {
			t.Errorf("statusText(%+v) = %q, want %q", s, got, want)
		}
	}

	titles := func(s menuState) (list []string) {
		for _, i := range menuItems(s) {
			switch {
			case i.Separator:
				list = append(list, "-")
			case i.Disabled:
				list = append(list, "("+i.Title+")")
			case i.Checked:
				list = append(list, "*"+i.Title)
			default:
				list = append(list, i.Title)
			}
		}
		return list
	}
	want := []string{"(No phone connected)", "Connect a phone…", "Open editor", "-",
		"(Answer at the computer)", "Start at login", "-", "Quit " + brand.Name}
	if got := titles(menuState{}); !slices.Equal(got, want) {
		t.Errorf("menu = %q", got)
	}
	want = []string{"(1 approval waiting)", "Connect a phone…", "Open editor", "-",
		"Answer at the computer", "*Start at login", "-", "Quit " + brand.Name}
	if got := titles(menuState{pending: 1, login: true}); !slices.Equal(got, want) {
		t.Errorf("menu = %q", got)
	}
}
