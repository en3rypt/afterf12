package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/store"
)

// filledDeck is the parts of the program over a data folder with two phones, a
// certificate, a private connection, notifications on, a deck of its own and a
// history. Nothing is served.
func filledDeck(t *testing.T) (*app, string) {
	t.Helper()
	ownHome(t)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := &app{opts: options{fake: true, dev: true}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		ctx: ctx, quit: cancel, stdout: io.Discard, changed: make(chan struct{}, 1)}
	if _, err := a.open(dir); err != nil {
		t.Fatal(err)
	}
	a.assemble(t.TempDir())
	t.Cleanup(a.hub.Close)
	for _, id := range []string{"d_one", "d_two"} {
		if err := a.store.PutDevice(model.Device{ID: id, Name: id, Key: "a2V5", May: model.FullControl()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.SetCertificate(store.Certificate(makeCert(t, homeAddr, time.Now()))); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetPrivate(true, "mac.tail.example"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"One", "Two"} {
		c, rev := a.store.Config()
		c.Settings.Port, c.Settings.AdminPort = 5000, 5001
		c.Settings.Push.On, c.Settings.FollowApp = true, false
		c.Profiles[0].Name = label
		if _, err := a.store.SaveConfig(c, rev); err != nil {
			t.Fatal(err)
		}
	}
	return a, dir
}

func content(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// isNew reports whether the configuration is that of a first run, with the ports
// it had.
func isNew(t *testing.T, a *app) bool {
	t.Helper()
	pinned, err := a.platform.PinnedApps()
	if err != nil {
		t.Fatal(err)
	}
	want := store.DefaultConfig(pinned, false)
	want.Settings.Port, want.Settings.AdminPort = 5000, 5001
	got, _ := a.store.Config()
	return reflect.DeepEqual(got, want)
}

// A reset leaves a new deck, no phone and nothing of what was there, and the
// connection as it was.
func TestRule135(t *testing.T) {
	a, dir := filledDeck(t)
	certificate, private := content(t, dir, "certificate.json"), content(t, dir, "private.json")
	if len(a.store.History().Entries) == 0 || content(t, dir, "config.json.bak") == "" || content(t, dir, "push.json") == "" {
		t.Fatal("the folder is not filled")
	}
	_, rev := a.store.Config()

	// Another revision: nothing happens.
	if _, _, err := a.reset(rev - 1); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("an old revision: %v", err)
	}
	if isNew(t, a) || len(a.store.Devices()) != 2 || len(a.store.History().Entries) == 0 {
		t.Fatal("a refused reset changed something")
	}

	got, message, err := a.reset(rev)
	if err != nil || message != "" || got != rev+1 {
		t.Fatalf("reset: %d %q %v", got, message, err)
	}
	if !isNew(t, a) || len(a.store.Devices()) != 0 || len(a.store.History().Entries) != 0 {
		t.Error("not a new deck without phones and history")
	}
	for _, name := range []string{"history.json", "config.json.bak", "push.json"} {
		if content(t, dir, name) != "" {
			t.Errorf("%s is still there", name)
		}
	}
	if content(t, dir, "certificate.json") != certificate || content(t, dir, "private.json") != private {
		t.Error("the connection changed")
	}
}

func TestRule135Failures(t *testing.T) {
	// The configuration can't be written: an error, and all stays.
	a, dir := filledDeck(t)
	_, rev := a.store.Config()
	restore := block(t, filepath.Join(dir, "config.json"))
	_, _, err := a.reset(rev)
	restore()
	if err == nil || len(a.store.Devices()) != 2 || len(a.store.History().Entries) == 0 {
		t.Errorf("no configuration: %v, %d phones", err, len(a.store.Devices()))
	}

	// The phones can't be removed: the deck is new all the same, and it is said.
	a, dir = filledDeck(t)
	_, rev = a.store.Config()
	restore = block(t, filepath.Join(dir, "devices.json"))
	got, message, err := a.reset(rev)
	restore()
	if err != nil || got != rev+1 || message != msgResetPhones {
		t.Errorf("no phones: %d %q %v", got, message, err)
	}
	if !isNew(t, a) || len(a.store.Devices()) != 2 || len(a.store.History().Entries) != 0 {
		t.Error("no phones: the rest was not done")
	}

	// The history can't be removed: the reset has happened.
	a, dir = filledDeck(t)
	_, rev = a.store.Config()
	restore = block(t, filepath.Join(dir, "history.json"))
	got, message, err = a.reset(rev)
	restore()
	if err != nil || got != rev+1 || message != msgResetHistory || !isNew(t, a) || len(a.store.Devices()) != 0 {
		t.Errorf("no history: %d %q %v", got, message, err)
	}
	if content(t, dir, "config.json.bak") != "" {
		t.Error("no history: the backup is still there")
	}

	// Neither: both are said, the phones first.
	a, dir = filledDeck(t)
	_, rev = a.store.Config()
	restorePhones := block(t, filepath.Join(dir, "devices.json"))
	restore = block(t, filepath.Join(dir, "history.json"))
	got, message, err = a.reset(rev)
	restore()
	restorePhones()
	if err != nil || got != rev+1 || message != msgResetPhones+" "+msgResetHistory {
		t.Errorf("neither: %d %q %v", got, message, err)
	}
}

// Through the editor, with a phone that has the deck open.
func TestReset(t *testing.T) {
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	p := pairPhone(t, g.editor, token)
	s := p.stream(t)
	config := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config")
	first := slices.Clone(config.Config.Profiles[0].Pages[0].Keys)
	config.Config.Profiles[0].Name = "Desk"
	saveConfig(t, g.editor, token, config)

	rev := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config").Rev
	body := `{"rev":` + strconv.Itoa(rev) + `}`
	status, data := call(t, http.MethodPost, g.editor+"/admin/reset", body, "Authorization", "Bearer "+token)
	if status != http.StatusOK || string(data) != `{"rev":`+strconv.Itoa(rev+1)+`,"message":""}`+"\n" {
		t.Fatalf("reset: %d %s", status, data)
	}
	select {
	case <-s.ended:
	case <-time.After(patience):
		t.Fatal("the phone's stream stayed open")
	}
	after := get[model.ConfigEnvelope](t, g.editor, token, "/admin/config").Config
	if after.Profiles[0].Name != "Main" || !slices.Equal(after.Profiles[0].Pages[0].Keys, first) {
		t.Error("not the deck of a first run")
	}
	if devices := get[[]model.DeviceView](t, g.editor, token, "/admin/devices"); len(devices) != 0 {
		t.Errorf("%d phones", len(devices))
	}
	if history := get[model.HistoryView](t, g.editor, token, "/admin/history"); len(history.Entries) != 0 {
		t.Errorf("history %+v", history)
	}
}
