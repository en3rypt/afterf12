package store

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/style"
)

var backupTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func backup(t *testing.T, s *Store) []byte {
	t.Helper()
	data, err := s.Backup(backupTime)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readBackup(t *testing.T, s *Store, text []byte) Backup {
	t.Helper()
	b, err := s.ReadBackup(text)
	if err != nil {
		t.Fatalf("ReadBackup: %v", err)
	}
	return b
}

// holding returns a store whose configuration is c.
func holding(t *testing.T, c model.Config) *Store {
	t.Helper()
	s := open(t, t.TempDir())
	save(t, s, c)
	return s
}

// A backup is the configuration and nothing else.
func TestRule133(t *testing.T) {
	dir := t.TempDir()
	s := pushOn(t, dir, "d_one")
	phone := registration(t, "d_one")
	putPush(t, s, phone)
	cert := makeCertificate(t, time.Now())
	if err := s.SetCertificate(cert); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPrivate(true, "zzprivate.tail.example"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPrivateRule(&PrivateRule{Name: "zzrule.tail.example", Port: 47999}); err != nil {
		t.Fatal(err)
	}
	// Something that only the history still holds.
	c := full(t)
	c.Settings.Push.On = true
	key(&c, kURL).Label = "zzgone"
	save(t, s, c)
	key(&c, kURL).Label = "Docs"
	save(t, s, c)

	data := backup(t, s)
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for name := range file {
		names[name] = true
	}
	if want := map[string]bool{"kind": true, "format": true, "app": true, "at": true, "config": true, "mark": true}; !reflect.DeepEqual(names, want) {
		t.Errorf("the file holds %v", names)
	}
	var got model.Config
	if err := model.DecodeStrict(bytes.NewReader(file["config"]), &got); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("config is not the configuration: %v", err)
	}

	device := s.Devices()[0]
	b64 := base64.StdEncoding.EncodeToString
	secrets := map[string]string{
		"a phone's ID": device.ID, "a phone's name": device.Name, "a phone's key": device.Key,
		"the installation": s.Inst(), "the hook token": s.HookToken(), "the control token": s.ControlToken(),
		"the certificate's key": b64(cert.Key), "the authority": b64(cert.Authority), "the server": b64(cert.Server),
		"the certificate's tag": cert.Tag, "the host": cert.Host,
		"the private name": "zzprivate", "the rule": "zzrule",
		"the push key": b64(s.notify.Key), "an endpoint": phone.Subscription.Endpoint,
		"a registration's key": phone.Subscription.P256dh, "a registration's secret": phone.Subscription.Auth,
		"the history": "zzgone",
	}
	for what, secret := range secrets {
		if secret == "" {
			t.Fatalf("the test has no text for %s", what)
		}
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("the backup holds %s", what)
		}
	}
}

// constants returns the values of the constants of package model whose names
// start with prefix.
func constants(t *testing.T, prefix string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../model/config.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			rest, ok := strings.CutPrefix(name.Name, prefix)
			if !ok || rest == "" || rest[0] < 'A' || rest[0] > 'Z' || i >= len(spec.Values) {
				continue
			}
			if lit, ok := spec.Values[i].(*ast.BasicLit); ok {
				v, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				values = append(values, v)
			}
		}
		return true
	})
	return values
}

// comesOff says of every kind of key whether it comes switched off from someone
// else's backup. A new kind has to be decided here.
var comesOff = map[string]bool{
	model.ActApp: true, model.ActURL: true, model.ActClipboard: true, model.ActShortcut: true,
	model.ActProfile: true, model.ActClaudeNew: true, model.ActWidgetScript: true,
	model.ActInputKeys: true, model.ActInputText: true,
	// These run and open nothing, or what they run or send has the switch.
	model.ActMacro: false, model.ActSystem: false, model.ActPage: false, model.ActClaudeApprovals: false,
	model.ActClaudePrompt: false, model.ActSliderVolume: false, model.ActWidgetSessions: false,
	model.ActWidgetGit: false, model.ActWidgetClock: false, model.ActWidgetUsage: false,
}

// takenSettings says of every setting whether it is taken from someone else's
// backup. A new setting has to be decided here.
var takenSettings = map[string]bool{
	"Look": true, "FollowApp": true, "KeepAwake": true, "Clock": true,
	"Port": false, "AdminPort": false, "ExtraHosts": false, "Claude": false, "Codex": false,
	"Git": false, "Talk": false, "Usage": false, "Push": false, "Input": false,
}

// oneStyle is a style of one's own, with the settings of Tide.
func oneStyle(id, name string) model.DeckStyle {
	s := style.Looks()[0].Style
	s.ID, s.Name = id, name
	return s
}

// everything is a configuration with every kind of key and of step, all switched
// on, and settings that all differ from those of a new folder.
func everything(t *testing.T) model.Config {
	t.Helper()
	c := full(t)
	for i := range c.Macros {
		c.Macros[i].Off = false
	}
	for i := range c.Prompts {
		c.Prompts[i].Off = false
	}
	for i := range c.Profiles {
		for j := range c.Profiles[i].Pages {
			for k := range c.Profiles[i].Pages[j].Keys {
				c.Profiles[i].Pages[j].Keys[k].Off = false
			}
		}
	}
	added := []model.Action{
		{Type: model.ActSliderVolume}, {Type: model.ActWidgetSessions}, {Type: model.ActWidgetGit},
		{Type: model.ActWidgetClock}, {Type: model.ActWidgetUsage, Agent: "claude"},
		{Type: model.ActWidgetScript, Script: "date"}, {Type: model.ActInputKeys, Keys: "cmd+k"},
		{Type: model.ActInputText, Text: "hello", App: model.AnyApp},
	}
	page := model.Page{ID: "pg_more", Name: "More", Kind: model.PageKeys}
	for i, a := range added {
		k := model.Key{ID: "k_more" + strconv.Itoa(i), Slot: 8 + i, W: 1, H: 1, // 9 and on: the slider takes 2 and 8
			Icon: model.Icon{Type: model.IconAuto}, Action: a}
		if a.Type == model.ActSliderVolume {
			k.Slot, k.H = 2, 2
		}
		page.Keys = append(page.Keys, k)
	}
	c.Profiles[0].Pages = append(c.Profiles[0].Pages, page)
	steps := []model.Step{
		{Type: model.StepWaitHTTP, URL: "http://localhost:1/"}, {Type: model.StepWaitApp, App: "com.apple.Notes"},
		{Type: model.StepDelay, Ms: 5}, {Type: model.StepClipboard, Text: "x"},
		{Type: model.StepShortcut, Name: "Focus"}, {Type: model.StepSystem, Op: model.OpLock},
		{Type: model.StepClaudeNew, Project: "web", Mode: model.ModeTerminal},
	}
	c.Macros = append(c.Macros, model.Macro{ID: "m_all", Name: "All", Icon: model.Icon{Type: model.IconAuto}, Steps: steps})
	c.Reasons = model.List[model.Reason]{{ID: "rs_1", Text: "Not now"}}

	s := &c.Settings
	s.FollowApp, s.KeepAwake = false, false
	c.Styles = model.List[model.DeckStyle]{oneStyle("st_1", "Night shift")}
	s.Look = model.LookSettings{Style: model.StyleGlass, Theme: model.ThemeMoss, Wear: "st_1"}
	s.Clock = model.Clock12
	s.Port, s.AdminPort = 5000, 5001
	s.ExtraHosts = model.List[string]{"other.local"}
	s.Claude = model.ClaudeSettings{Hold: model.HoldRace, ClaudePath: "/opt/other/claude"}
	s.Codex.Ask = false
	s.Git = model.GitSettings{Show: false, GitHub: true}
	s.Talk.Keep, s.Usage.Codex, s.Push.On, s.Input.On = true, true, true, true
	if verr := Validate(c); verr != nil {
		t.Fatal(verr)
	}
	return c
}

func eachKey(c *model.Config, f func(*model.Key)) {
	for i := range c.Profiles {
		for j := range c.Profiles[i].Pages {
			for k := range c.Profiles[i].Pages[j].Keys {
				f(&c.Profiles[i].Pages[j].Keys[k])
			}
		}
	}
}

// asForeign is what a folder with here makes of someone else's backup of theirs.
// Their styles come with their deck.
func asForeign(t *testing.T, theirs, here model.Config) model.Config {
	t.Helper()
	want := decodeConfig(mustJSON(t, theirs))
	eachKey(&want, func(k *model.Key) { k.Off = comesOff[k.Action.Type] })
	for i := range want.Macros {
		want.Macros[i].Off = true
	}
	for i := range want.Prompts {
		want.Prompts[i].Off = true
	}
	to, from := reflect.ValueOf(&want.Settings).Elem(), reflect.ValueOf(here.Settings)
	for i := range to.NumField() {
		if !takenSettings[to.Type().Field(i).Name] {
			to.Field(i).Set(from.Field(i))
		}
	}
	return decodeConfig(mustJSON(t, want))
}

// Only a backup made here, and not changed since, is taken as it is.
func TestRule134(t *testing.T) {
	theirs := everything(t)

	// Every kind is in it, and every kind and setting is decided.
	found := map[string]bool{}
	eachKey(&theirs, func(k *model.Key) { found[k.Action.Type] = true })
	for _, kind := range constants(t, "Act") {
		if _, ok := comesOff[kind]; !ok || !found[kind] {
			t.Errorf("the kind of key %q: decided %v, in the test %v", kind, ok, found[kind])
		}
	}
	steps := map[string]bool{}
	for _, m := range theirs.Macros {
		for _, s := range m.Steps {
			steps[s.Type] = true
		}
	}
	for _, kind := range constants(t, "Step") {
		if !steps[kind] {
			t.Errorf("the test has no step %q", kind)
		}
	}
	fields := reflect.TypeFor[model.Settings]()
	here := defaults(t)
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		if _, ok := takenSettings[name]; !ok {
			t.Errorf("the setting %s is not decided", name)
		}
		if reflect.DeepEqual(reflect.ValueOf(theirs.Settings).Field(i).Interface(),
			reflect.ValueOf(here.Settings).Field(i).Interface()) {
			t.Errorf("the setting %s is the same here and there, so the test says nothing of it", name)
		}
	}

	source := holding(t, theirs)
	data := backup(t, source)
	// The folder's own ports stay, also with its own backup.
	moved := decodeConfig(mustJSON(t, theirs))
	moved.Settings.Port, moved.Settings.AdminPort = 6000, 6001
	save(t, source, moved)
	own := readBackup(t, source, data)
	if !own.Own || !reflect.DeepEqual(own.Config, moved) {
		t.Errorf("own backup: own %v, or not all as it was", own.Own)
	}
	if own.At != model.Ms(backupTime) || own.App != brand.Version {
		t.Errorf("at %d, by %q", own.At, own.App)
	}
	// How it is spaced says nothing.
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		t.Fatal(err)
	}
	if !readBackup(t, source, compact.Bytes()).Own {
		t.Error("another spacing is taken as a change")
	}

	var file backupFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	mark := hmac.New(sha256.New, []byte(source.ControlToken()))
	var config bytes.Buffer
	if err := json.Compact(&config, file.Config); err != nil {
		t.Fatal(err)
	}
	mark.Write([]byte("afterf12-backup-v1\n"))
	mark.Write(config.Bytes())
	if file.Mark != hex.EncodeToString(mark.Sum(nil)) || file.Kind != "afterf12-backup" || file.Format != 1 {
		t.Errorf("the file: kind %q, format %d, or another mark", file.Kind, file.Format)
	}

	other := holding(t, here)
	change := func(old, new string) []byte {
		t.Helper()
		out := bytes.Replace(data, []byte(old), []byte(new), 1)
		if bytes.Equal(out, data) {
			t.Fatalf("the backup does not hold %q", old)
		}
		return out
	}
	noMark := file
	noMark.Mark = ""
	changed := decodeConfig(mustJSON(t, theirs))
	changed.Profiles[0].Pages[0].Keys[0].Label = "Calendax" // the first in the file
	for _, c := range []struct {
		name   string
		store  *Store
		text   []byte
		theirs model.Config
		here   model.Config
	}{
		{"one byte changed", source, change(`"Calendar"`, `"Calendax"`), changed, moved},
		{"another folder's mark", other, data, theirs, here},
		{"no mark", source, mustJSON(t, noMark), theirs, moved},
		{"another mark", source, change(file.Mark, strings.Repeat("0", 64)), theirs, moved},
	} {
		got := readBackup(t, c.store, c.text)
		if got.Own {
			t.Errorf("%s: taken as own", c.name)
		}
		if want := asForeign(t, c.theirs, c.here); !reflect.DeepEqual(got.Config, want) {
			t.Errorf("%s: not switched off as rule 90 says, or other settings:\n%+v\nwant\n%+v",
				c.name, got.Config.Settings, want.Settings)
		}
		if verr := Validate(got.Config); verr != nil {
			t.Errorf("%s: %v", c.name, verr)
		}
	}
	// Nothing was saved by reading.
	if got, _ := other.Config(); !reflect.DeepEqual(got, here) {
		t.Error("reading a backup changed the folder")
	}
}

// signed is a backup of s whose config is the given JSON, with the right mark.
func signed(t *testing.T, s *Store, config string) []byte {
	t.Helper()
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(config)); err != nil {
		t.Fatal(err)
	}
	mark := hmac.New(sha256.New, []byte(s.ControlToken()))
	mark.Write([]byte("afterf12-backup-v1\n"))
	mark.Write(compact.Bytes())
	return mustJSON(t, backupFile{Kind: "afterf12-backup", Format: 1, App: "0.0.9", At: 5,
		Config: json.RawMessage(config), Mark: hex.EncodeToString(mark.Sum(nil))})
}

// An older backup is brought to the current version, and keeps its mark.
func TestBackupOlder(t *testing.T) {
	s := holding(t, defaults(t))
	old := full(t)
	for _, version := range []int{3, 11} {
		// A version 3 file has no sizes, so it can't hold the fixture's slider.
		content := withVersion(t, old, version)
		if version == 3 {
			content = withVersion(t, defaults(t), version)
		}
		got := readBackup(t, s, signed(t, s, content))
		if !got.Own || got.Config.Version != model.ConfigVersion || got.App != "0.0.9" || got.At != 5 {
			t.Errorf("version %d: own %v, version %d", version, got.Own, got.Config.Version)
		}
		if version == 11 && !reflect.DeepEqual(got.Config.Profiles, old.Profiles) {
			t.Errorf("version %d: other pages", version)
		}
	}
}

func TestBackupRefused(t *testing.T) {
	const (
		notOne  = "This isn't a backup."
		damaged = "This backup is damaged."
		large   = "This file is too large for a backup."
		unseen  = "This backup holds hidden characters, so it isn't opened."
	)
	newer := func(app string) string {
		return "It was saved by a newer version (" + app + "). This one is " + brand.Version + "."
	}
	s := holding(t, defaults(t))
	data := string(backup(t, s))
	file := func(format, config, app string) string {
		return `{"kind":"afterf12-backup","format":` + format + `,"app":` + app + `,"at":1,"config":` + config + `,"mark":""}`
	}
	good := string(mustJSON(t, defaults(t)))
	with := func(old, new string) string { return strings.Replace(good, old, new, 1) }
	for _, c := range []struct{ name, text, want string }{
		{"empty", "", notOne},
		{"text", "hello", notOne},
		{"a list", "[]", notOne},
		{"cut off", data[:len(data)/2], notOne},
		{"a template", `{"kind":"deck-template","format":1}`, notOne},
		{"the settings file itself", good, notOne},
		{"a newer format", file("2", good, `"1.2"`), newer("1.2")},
		{"newer settings", file("1", with(`"version":14`, `"version":15`), `"1.2"`), newer("1.2")},
		{"a newer one with no name for itself", file("2", good, `"<b>\n"`),
			"It was saved by a newer version. This one is " + brand.Version + "."},
		{"no format", file("0", good, `"1"`), damaged},
		{"no settings", file("1", "null", `"1"`), damaged},
		{"no config", `{"kind":"afterf12-backup","format":1}`, damaged},
		{"an unknown field", file("1", with(`{`, `{"new":1,`), `"1"`), damaged},
		{"an unknown field beside", strings.Replace(data, `{`, `{"new":1,`, 1), damaged},
		{"text after it", data + "x", notOne},
		{"refused settings", file("1", with(`"port":47800`, `"port":1`), `"1"`), damaged},
		{"a version without a step", file("1", with(`"version":14`, `"version":-1`), `"1"`), damaged},
		{"too large", data + strings.Repeat(" ", 4<<20), large},
	} {
		if _, err := s.ReadBackup([]byte(c.text)); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
	if _, err := s.ReadBackup([]byte(data + strings.Repeat(" ", 4<<20-len(data)))); err != nil {
		t.Errorf("4 MB: %v", err)
	}

	// Hidden characters stop someone else's file, not one's own.
	const zwsp = "\u200b"
	for name, f := range map[string]func(*model.Config){
		"a prompt":         func(c *model.Config) { c.Prompts[0].Text += zwsp },
		"an address":       func(c *model.Config) { act(c, kURL).URL = "http://x/" + zwsp },
		"a copied text":    func(c *model.Config) { act(c, kClip).Text += zwsp },
		"a shortcut":       func(c *model.Config) { act(c, kShortcut).Name += zwsp },
		"a new session":    func(c *model.Config) { act(c, kNew).Prompt += zwsp },
		"an app's key":     func(c *model.Config) { c.Profiles[0].Pages[0].Keys[0].Action.App += zwsp },
		"an app's icon":    func(c *model.Config) { key(c, kStart).Icon = model.Icon{Type: model.IconApp, Value: "a" + zwsp} },
		"a macro's icon":   func(c *model.Config) { c.Macros[0].Icon = model.Icon{Type: model.IconApp, Value: "a" + zwsp} },
		"a step's app":     func(c *model.Config) { step(c, sAppOpen).App += zwsp },
		"a step's path":    func(c *model.Config) { step(c, sPathOpen).Path += zwsp },
		"a step's script":  func(c *model.Config) { step(c, sShell).Script += zwsp },
		"a step's folder":  func(c *model.Config) { step(c, sShell).Cwd += "/" + zwsp },
		"a step's address": func(c *model.Config) { step(c, sURLOpen).URL = "http://x/" + zwsp },
		"a reason": func(c *model.Config) {
			c.Reasons = model.List[model.Reason]{{ID: "rs_1", Text: "Not now" + zwsp}}
		},
		"a project's folder": func(c *model.Config) { c.Projects[0].Path += zwsp },
	} {
		c := full(t)
		f(&c)
		theirs := holding(t, c)
		text := backup(t, theirs)
		if _, err := s.ReadBackup(text); err == nil || err.Error() != unseen {
			t.Errorf("%s: %v", name, err)
		}
		if got := readBackup(t, theirs, text); !got.Own || !reflect.DeepEqual(got.Config, c) {
			t.Errorf("%s: one's own backup is changed", name)
		}
		if !hidden(c) {
			t.Errorf("%s: hidden says no", name)
		}
	}
	if hidden(full(t)) {
		t.Error("hidden says yes of the fixture")
	}

	// What could not be read back isn't made.
	big := full(t)
	for i := range 45 {
		big.Macros = append(big.Macros, model.Macro{ID: "m_big" + strconv.Itoa(i), Name: "Big",
			Icon:  model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepClipboard, Text: strings.Repeat("x", 100000)}}})
	}
	if _, err := holding(t, big).Backup(backupTime); err == nil || err.Error() != large {
		t.Errorf("a backup over 4 MB: %v", err)
	}
}

func FuzzReadBackup(f *testing.F) {
	s, err := Open(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	c := DefaultConfig(nil, true)
	if _, err := s.SaveConfig(c, 1); err != nil {
		f.Fatal(err)
	}
	own, err := s.Backup(backupTime)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(own)
	f.Add(bytes.Replace(own, []byte(`"mark": "`), []byte(`"mark": "0`), 1))
	f.Add(bytes.Replace(own, []byte(`"version": `), []byte(`"version": 1.`), 1))
	f.Add([]byte(`{"kind":"afterf12-backup","format":1,"config":{"version":1,"settings":{}}}`))
	f.Add([]byte(`{"kind":"afterf12-backup","format":1,"config":{"version":4,"profiles":[{"pages":[{"keys":[{}]}]}]}}`))
	f.Add([]byte(`{"kind":"afterf12-backup","format":99,"app":"9"}`))
	f.Add([]byte("{}"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, text []byte) {
		b, err := s.ReadBackup(text)
		if err != nil {
			var verr *ValidationError
			if errors.As(err, &verr) || err.Error() == "" {
				t.Fatalf("refused with %v", err)
			}
			return
		}
		if verr := Validate(b.Config); verr != nil {
			t.Fatalf("taken, but refused by Validate: %v", verr)
		}
	})
}
