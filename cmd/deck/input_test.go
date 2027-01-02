package main

// Keys that type and press shortcuts in the whole program, spec 75 and 91.3.
// Every test runs on the fake platform, or on the real sender with a stand-in for
// each call of the system: no key is sent and nothing asks for a permission.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"deck/internal/claudecli"
	"deck/internal/httpd"
	"deck/internal/model"
	"deck/internal/osx/input"
	"deck/internal/platform"
	"deck/internal/platform/fake"
	"deck/internal/push"
)

// putKeys turns the switch on and replaces the keys of the first page of config,
// each with an automatic picture, one after the other.
func putKeys(config *model.Config, actions map[string]model.Action) {
	config.Settings.Input.On = true
	ids := make([]string, 0, len(actions))
	for id := range actions {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	keys := model.List[model.Key]{}
	for slot, id := range ids {
		keys = append(keys, model.Key{ID: id, Slot: freeSlot(slot), W: 1, H: 1, Icon: model.Icon{Type: model.IconAuto},
			Action: actions[id]})
	}
	config.Profiles[0].Pages[0].Keys = keys
}

// freeSlot is the nth place of a page, counted from 0, that is not the card's.
func freeSlot(n int) int { return []int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}[n] }

func pressBody(t *testing.T, keyID string) string {
	t.Helper()
	return mustJSON(t, model.PressRequest{RID: model.NewID("q"), KeyID: keyID, Held: true})
}

func TestInputFileFlag(t *testing.T) {
	var stderr strings.Builder
	if _, err := parseFlags([]string{"-dev", "-input-file", "sent"}, &stderr); err == nil ||
		!strings.Contains(stderr.String(), "-input-file needs -fake") {
		t.Errorf("without -fake: %v, %q", err, stderr.String())
	}
	o, err := parseFlags([]string{"-fake", "-input-file", "sent"}, io.Discard)
	if err != nil || o.inputFile != "sent" {
		t.Errorf("with -fake: %+v, %v", o, err)
	}

	// A file that can't be opened stops the program.
	ownHome(t)
	var said syncBuffer
	code := run(t.Context(), []string{"-dev", "-fake", "-lan=off", "-data", t.TempDir(),
		"-admin-port", fmt.Sprint(freePort(t)), "-input-file", filepath.Join(t.TempDir(), "none", "sent")},
		&said, &said)
	if code != 1 {
		t.Errorf("exit %d: %s", code, said.String())
	}
}

// With -input-file the fake notes what would be sent, one object a line. Without
// it nothing is written anywhere.
func TestInputFile(t *testing.T) {
	const text = "MARK-typed é 😀\nsecond line"
	for _, noted := range []bool{true, false} {
		t.Run(fmt.Sprintf("noted %v", noted), func(t *testing.T) {
			data := t.TempDir()
			file := filepath.Join(t.TempDir(), "sent")
			var extra []string
			if noted {
				extra = []string{"-input-file", file}
			}
			g := startOwn(t, data, extra...)
			editor := func(method, path, body string) []byte {
				t.Helper()
				status, answer := call(t, method, g.editor+path, body, "Authorization", "Bearer "+g.token)
				if status != http.StatusOK {
					t.Fatalf("%s %s: %d %s", method, path, status, answer)
				}
				return answer
			}
			config := get[model.ConfigEnvelope](t, g.editor, g.token, "/admin/config")
			config.Config.Macros = append(config.Config.Macros, model.Macro{ID: "m_media", Name: "Media",
				Icon:  model.Icon{Type: model.IconAuto},
				Steps: model.List[model.Step]{{Type: model.StepSystem, Op: model.OpMediaBack}}})
			putKeys(&config.Config, map[string]model.Action{
				"k_1": {Type: model.ActInputKeys, Keys: "cmd+shift+p", App: model.AnyApp},
				"k_2": {Type: model.ActInputText, Text: text, Enter: true, App: "com.apple.Notes"},
				"k_3": {Type: model.ActSystem, Op: model.OpMediaPlay},
				"k_4": {Type: model.ActMacro, Macro: "m_media"},
			})
			editor(http.MethodPut, "/admin/config", mustJSON(t, config))
			status := get[model.InputStatus](t, g.editor, g.token, "/admin/input")
			if want := (model.InputStatus{On: true, Allowed: true, Pane: "Accessibility", Stable: true, App: true}); status != want {
				t.Errorf("status = %+v", status)
			}
			// The fake only notes that it was asked.
			editor(http.MethodPost, "/admin/input/ask", "")

			view := g.do("prepare")
			client, _, _ := g.trust(view)
			g.do("switch")
			p := g.pairSecurely(client)
			editor(http.MethodPatch, "/admin/devices/"+p.id, `{"may":["keys","macros","type"]}`)
			for _, key := range []string{"k_1", "k_2", "k_3", "k_4"} {
				body := pressBody(t, key)
				status, answer := send(t, client, http.MethodPost, p.base+"/api/press", body,
					"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/press", body))
				if status != http.StatusOK {
					t.Errorf("%s: %d %s", key, status, answer)
				}
			}

			if noted {
				want := `{"ask":true}` + "\n" +
					`{"keys":"cmd+shift+p","app":"*"}` + "\n" +
					`{"text":"MARK-typed é 😀\nsecond line","enter":true,"app":"com.apple.Notes"}` + "\n" +
					`{"media":"media.play"}` + "\n" +
					`{"media":"media.back"}` + "\n"
				var got []byte
				eventually(t, "the macro's step is noted", func() bool {
					got, _ = os.ReadFile(file)
					return len(got) >= len(want)
				})
				if string(got) != want {
					t.Errorf("the file:\n%s\nwant:\n%s", got, want)
				}
				if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
					t.Errorf("the file: %v, %v", info, err)
				}
				return
			}
			g.end()
			// Only the configuration holds the text.
			for _, root := range []string{data, os.Getenv("HOME")} {
				err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
					if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), "config") {
						return err
					}
					content, err := os.ReadFile(path)
					if strings.Contains(string(content), "MARK-typed") {
						t.Errorf("%s holds the text", path)
					}
					return err
				})
				if err != nil {
					t.Error(err)
				}
			}
			for _, said := range []string{g.stdout.String(), g.stderr.String()} {
				if strings.Contains(said, "MARK-typed") || strings.Contains(said, `"media"`) {
					t.Errorf("written: %s", said)
				}
			}
		})
	}
}

// privateAt is a private connection that is on.
type privateAt struct{ httpd.Private }

func (privateAt) Host() string { return tailHost }

// typer is the program's parts with a server for phones behind a private
// connection, so that a phone that reaches it that way may type.
type typer struct {
	t      *testing.T
	a      *app
	ui     *fake.Fake
	log    *syncBuffer
	server *httptest.Server
	phone  phone
}

// newTyper connects the parts as start does, with the keys on the first page and
// a phone with every right. system, if given, takes the place of the platform.
func newTyper(t *testing.T, system func(*app, *fake.Fake) platform.Platform, keys map[string]model.Action) *typer {
	t.Helper()
	ownHome(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	log := &syncBuffer{}
	a := &app{
		opts:    options{fake: true, dev: true},
		log:     slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		ctx:     ctx,
		quit:    cancel,
		changed: make(chan struct{}, 1),
	}
	if _, err := a.open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	g := &typer{t: t, a: a, ui: a.platform.(*fake.Fake), log: log}
	if system != nil {
		a.platform = system(a, g.ui)
	}
	a.assemble(t.TempDir())
	a.hub.OnPhones(a.phonesChanged)
	a.store.OnConfig(a.setLayout)
	config, rev := a.store.Config()
	putKeys(&config, keys)
	if _, err := a.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	a.readPlatform()

	key := []byte("a key of this test, 32 bytes....")
	g.phone = phone{id: model.NewID("d"), key: key}
	err := a.store.PutDevice(model.Device{ID: g.phone.id, Name: "Pixel",
		Key: base64.RawURLEncoding.EncodeToString(key), May: model.Rights()})
	if err != nil {
		t.Fatal(err)
	}
	deps := a.deps()
	deps.Private, deps.Own = privateAt{}, nil
	g.server = httptest.NewServer(httpd.NewPhone(deps))
	t.Cleanup(func() {
		cancel()
		a.follow.Close()
		a.hub.Close()
		g.server.Close()
		a.macros.Stop()
		if err := a.store.Close(); err != nil {
			t.Error(err)
		}
	})
	return g
}

// request is a signed request of the phone: as the private connection passes it
// on, or else over the plain connection.
func (g *typer) request(ctx context.Context, encrypted bool, method, path, body string) *http.Request {
	g.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, g.server.URL+path, strings.NewReader(body))
	if err != nil {
		g.t.Fatal(err)
	}
	if encrypted {
		req.Host = tailHost
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", tailHost)
		req.Header.Set("X-Forwarded-For", "100.64.0.7")
	}
	req.Header.Set("X-Deck-Auth", signature(g.phone.id, g.phone.key, method, path, body))
	return req
}

// press presses a key and returns the status and the answer.
func (g *typer) press(encrypted bool, keyID string) (int, string) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	resp, err := http.DefaultClient.Do(g.request(ctx, encrypted, http.MethodPost, "/api/press", pressBody(g.t, keyID)))
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		g.t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(data))
}

// watch opens the phone's stream and returns what it is sent, line by line.
func (g *typer) watch(encrypted bool) *syncBuffer {
	g.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	g.t.Cleanup(cancel)
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).
		Do(g.request(ctx, encrypted, http.MethodGet, "/api/events", ""))
	if err != nil {
		g.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		g.t.Fatalf("stream: %d", resp.StatusCode)
	}
	seen := &syncBuffer{}
	done := make(chan struct{})
	g.t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		defer resp.Body.Close()
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			_, _ = seen.Write([]byte(lines.Text() + "\n"))
		}
	}()
	eventually(g.t, "the stream has the layout and the state", func() bool {
		return strings.Contains(seen.String(), "event: "+model.EvState) &&
			strings.Contains(seen.String(), "event: "+model.EvLayout)
	})
	return seen
}

// telling is the fake of a system whose errors repeat what they were given.
type telling struct {
	*fake.Fake
	fails *atomic.Bool
}

func (p telling) SendKeys(ctx context.Context, keys, app string) error {
	if p.fails.Load() {
		return fmt.Errorf("cannot send %s to %s", keys, app)
	}
	return p.Fake.SendKeys(ctx, keys, app)
}

func (p telling) SendText(ctx context.Context, text string, enter bool, app string) error {
	if p.fails.Load() {
		return fmt.Errorf("cannot type %s into %s", text, app)
	}
	return p.Fake.SendText(ctx, text, enter, app)
}

// Rule 104: stored texts and shortcuts, and the app a key names, reach no phone
// and no log, also when sending fails.
func TestRule104(t *testing.T) {
	const (
		text  = "MARK-stored-text"
		long  = "cmd+alt+ctrl+f19"
		short = "ctrl+9"
		// Neither runs or is in front, so the state doesn't name them.
		first, second = "com.apple.TextEdit", "com.apple.dt.Xcode"
		// No app has this ID: it neither runs nor is installed.
		none = "com.example.MARK-no-app"
	)
	var fails atomic.Bool
	g := newTyper(t, func(_ *app, ui *fake.Fake) platform.Platform { return telling{ui, &fails} },
		map[string]model.Action{
			"k_1": {Type: model.ActInputKeys, Keys: long, App: first},
			"k_2": {Type: model.ActInputKeys, Keys: short, App: model.AnyApp},
			"k_3": {Type: model.ActInputText, Text: text, App: model.AnyApp},
			"k_4": {Type: model.ActInputText, Text: text, Enter: true, App: second},
			"k_5": {Type: model.ActInputKeys, Keys: long, App: none},
			"k_6": {Type: model.ActInputText, Text: text, App: none},
		})
	seen := []*syncBuffer{g.watch(true), g.watch(false)}

	var answers []string
	press := func(encrypted bool, key string, want int, message string) {
		t.Helper()
		status, answer := g.press(encrypted, key)
		answers = append(answers, answer)
		if status != want || !strings.Contains(answer, message) {
			t.Errorf("%s: %d %s, want %d %q", key, status, answer, want, message)
		}
	}
	press(true, "k_1", http.StatusInternalServerError, `"Only in TextEdit"`)
	press(true, "k_2", http.StatusOK, `"ok"`)
	press(true, "k_3", http.StatusOK, `"ok"`)
	press(true, "k_4", http.StatusInternalServerError, `"Only in Xcode"`)
	press(true, "k_5", http.StatusInternalServerError, `"App not found"`)
	press(true, "k_6", http.StatusInternalServerError, `"App not found"`)
	press(false, "k_3", http.StatusForbidden, `"Needs an encrypted connection"`)
	fails.Store(true)
	for _, key := range []string{"k_1", "k_2", "k_3", "k_4", "k_5", "k_6"} {
		press(true, key, http.StatusInternalServerError, `"Didn't work"`)
	}
	fails.Store(false)
	config, rev := g.a.store.Config()
	config.Settings.Input.On = false
	if _, err := g.a.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	press(true, "k_3", http.StatusInternalServerError, `"Not allowed on this Mac"`)
	keys, texts := g.ui.CallsTo("SendKeys"), g.ui.CallsTo("SendText")
	if len(keys) != 1 || keys[0].Args[0] != short || len(texts) != 1 || texts[0].Args[0] != text {
		t.Errorf("sent: %v", g.ui.Calls())
	}

	logged := g.log.String()
	if !strings.Contains(logged, "action failed") {
		t.Errorf("nothing was logged: %s", logged)
	}
	all := map[string]string{"an answer": strings.Join(answers, "\n"), "the log": logged,
		"the encrypted stream": seen[0].String(), "the plain stream": seen[1].String()}
	for where, held := range all {
		for _, mark := range []string{text, long, short, first, second, none} {
			if strings.Contains(held, mark) {
				t.Errorf("%s holds %q: %s", where, mark, held)
			}
		}
	}
	// The shortcut with few signs is shown as its signs.
	if !strings.Contains(seen[0].String(), `"text":"⌃9"`) {
		t.Errorf("no signs in the layout: %s", seen[0].String())
	}
}

// standSender types with the real sender of internal/osx/input, with a stand-in
// for every call of the system. So nothing is sent.
type standSender struct {
	*fake.Fake
	on func() bool
	// typing is called when the first key goes down, with the context of the
	// press.
	typing func(context.Context)

	mu     sync.Mutex
	events []input.Event
}

func (p *standSender) sent() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events)
}

func (p *standSender) SendText(ctx context.Context, text string, enter bool, app string) error {
	no := func() bool { return false }
	return input.New(input.Options{
		On:       p.on,
		Front:    func() (platform.App, bool) { return platform.App{ID: "com.apple.Notes"}, true },
		Name:     func(string) string { return "" },
		Allowed:  func() bool { return true },
		Password: no,
		Held:     no,
		Layout:   func() (input.Layout, error) { return input.Layout{}, nil },
		Post: func(e input.Event) error {
			p.mu.Lock()
			p.events = append(p.events, e)
			first := len(p.events) == 1
			p.mu.Unlock()
			if first && p.typing != nil {
				p.typing(ctx)
			}
			return nil
		},
	}).Text(ctx, text, enter, app)
}

// A text that is being typed stops before its next piece when the switch is
// turned off, and when the program quits.
func TestInputStopsWhileTyping(t *testing.T) {
	// Five pieces and Return, each down and up.
	text := strings.Repeat("x", 100)
	const all = 12
	for _, tt := range []struct {
		name   string
		typing func(t *testing.T, a *app, press context.Context)
		events int
		status int
		answer string
	}{
		{name: "nothing happens", events: all, status: http.StatusOK, answer: `"ok"`},
		{name: "the switch is turned off", events: 2, status: http.StatusInternalServerError,
			answer: `"Not allowed on this Mac"`,
			typing: func(t *testing.T, a *app, _ context.Context) {
				config, rev := a.store.Config()
				config.Settings.Input.On = false
				if _, err := a.store.SaveConfig(config, rev); err != nil {
					t.Error(err)
				}
			}},
		{name: "the program quits", events: 2, status: http.StatusInternalServerError, answer: `"Didn't work"`,
			typing: func(t *testing.T, a *app, press context.Context) {
				a.quit()
				// The press ends with the program, though its request goes on.
				select {
				case <-press.Done():
				case <-time.After(patience):
					t.Error("the press goes on")
				}
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var system *standSender
			g := newTyper(t, func(a *app, ui *fake.Fake) platform.Platform {
				system = &standSender{Fake: ui, on: a.inputOn.Load}
				if tt.typing != nil {
					system.typing = func(press context.Context) { tt.typing(t, a, press) }
				}
				return system
			}, map[string]model.Action{"k_1": {Type: model.ActInputText, Text: text, Enter: true, App: model.AnyApp}})

			status, answer := g.press(true, "k_1")
			if status != tt.status || !strings.Contains(answer, tt.answer) {
				t.Errorf("%d %s, want %d %s", status, answer, tt.status, tt.answer)
			}
			if got := system.sent(); got != tt.events {
				t.Errorf("%d events, want %d", got, tt.events)
			}
		})
	}
}

// At the start with a phone that is signed up for notifications, the roster is
// read once.
func TestRosterReadOnceAtStart(t *testing.T) {
	ownHome(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &app{
		opts:    options{fake: true, dev: true, port: freePort(t)},
		log:     slog.New(slog.DiscardHandler),
		ctx:     ctx,
		quit:    cancel,
		stdout:  io.Discard,
		changed: make(chan struct{}, 1),
	}
	if _, err := a.open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	config, rev := a.store.Config()
	config.Settings.Push.On = true
	if _, err := a.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	if err := a.store.PutDevice(model.Device{ID: "d_1", Name: "Pixel", Key: "a2V5"}); err != nil {
		t.Fatal(err)
	}
	// Nothing is sent to it: without -push-host the fake contacts nobody.
	sub := registration(t, "http://127.0.0.1:1/x")
	if found, err := a.store.PutPushPhone(push.Phone{Device: "d_1", Subscription: sub}); !found || err != nil {
		t.Fatal(found, err)
	}
	a.assemble(t.TempDir())
	var reads atomic.Int32
	a.roster = func(context.Context) ([]claudecli.Entry, error) {
		reads.Add(1)
		return nil, nil
	}
	listener, err := listen(loopback, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.adminPort = portOf(listener)
	a.start(listener)
	defer func() {
		cancel()
		a.stop()
		listener.Close()
	}()
	eventually(t, "the roster is read", func() bool { return reads.Load() > 0 })
	// The next read is 30 s away. A second one at the start would come at once.
	time.Sleep(2 * time.Second)
	if n := reads.Load(); n != 1 {
		t.Errorf("read %d times", n)
	}
}

// The editor's answer is the model's, with these names.
func TestInputStatusNames(t *testing.T) {
	data, err := json.Marshal(model.InputStatus{})
	const want = `{"on":false,"allowed":false,"asked":false,"pane":"","stable":false,"app":false}`
	if err != nil || string(data) != want {
		t.Errorf("%s, %v", data, err)
	}
}
