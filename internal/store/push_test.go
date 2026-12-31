package store

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/push"
)

// Version 9 had no notifications. It gets the switch, off, and nothing else
// changes but what later versions added.
func TestConfigVersion9(t *testing.T) {
	old := full(t)
	old.Settings.KeepAwake = false
	old.Settings.Talk.Keep = true
	content := withVersion(t, old, 9)
	if strings.Contains(content, `"push"`) {
		t.Fatal("the old file names the switch")
	}

	data, err := migrate([]byte(content), 9)
	if err != nil {
		t.Fatal(err)
	}
	want := generic(t, []byte(content)).(map[string]any)
	got := generic(t, data).(map[string]any)
	if fmt.Sprint(got["version"]) != fmt.Sprint(model.ConfigVersion) {
		t.Fatalf("became version %v", got["version"])
	}
	want["settings"].(map[string]any)["push"] = map[string]any{"on": false}
	// What a later step adds.
	want["settings"].(map[string]any)["input"] = map[string]any{"on": false}
	delete(want, "version")
	delete(got, "version")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the step did more than add the switch:\n%s", data)
	}

	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || c.Version != model.ConfigVersion || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("version %d: something else changed, or the file was taken as broken", c.Version)
	}
	if read(t, dir, configName) != content || exists(dir, pushName) {
		t.Fatal("Open rewrote config.json or made push.json")
	}
	save(t, s, c)
	version, err := readVersion([]byte(read(t, dir, configName)))
	if err != nil || version != model.ConfigVersion || read(t, dir, configName+bakSuffix) != content {
		t.Fatalf("saved as %v, %v", version, err)
	}
}

func TestConfigOlderStepsUpToCurrent(t *testing.T) {
	for from := 1; from <= 8; from++ {
		old := defaults(t)
		content := withVersion(t, old, from)
		data, err := migrate([]byte(content), from)
		if err != nil {
			t.Fatalf("from %d: %v", from, err)
		}
		doc := generic(t, data).(map[string]any)
		settings := doc["settings"].(map[string]any)
		if fmt.Sprint(doc["version"]) != fmt.Sprint(model.ConfigVersion) ||
			!reflect.DeepEqual(settings["push"], map[string]any{"on": false}) {
			t.Fatalf("from %d: version %v, push %v", from, doc["version"], settings["push"])
		}

		dir := t.TempDir()
		write(t, dir, configName, content)
		c, _ := open(t, dir).Config()
		if c.Version != model.ConfigVersion || !reflect.DeepEqual(c, old) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("from %d: version %d, or something else changed", from, c.Version)
		}
	}
}

// registration is one that no push service knows, with keys made now.
func registration(t *testing.T, device string) push.Phone {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return push.Phone{Device: device, Subscription: push.Subscription{
		Endpoint: "https://push.invalid/send/" + model.NewToken(24),
		P256dh:   base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}}
}

// pushOn returns a store of dir with the switch on and the paired phones.
func pushOn(t *testing.T, dir string, devices ...string) *Store {
	t.Helper()
	s := openAt(t, dir)
	for _, id := range devices {
		if err := s.PutDevice(device(id)); err != nil {
			t.Fatal(err)
		}
	}
	setPush(t, s, true)
	return s
}

func setPush(t *testing.T, s *Store, on bool) {
	t.Helper()
	c := defaults(t)
	c.Settings.Push.On = on
	save(t, s, c)
}

func putPush(t *testing.T, s *Store, p push.Phone) {
	t.Helper()
	if ok, err := s.PutPushPhone(p); err != nil || !ok {
		t.Fatalf("PutPushPhone(%s) = %v, %v", p.Device, ok, err)
	}
}

func wantPhones(t *testing.T, s *Store, want ...push.Phone) {
	t.Helper()
	if got := s.PushPhones(); !slices.Equal(got, want) {
		// Without the registrations themselves.
		devices := []string{}
		for _, p := range got {
			devices = append(devices, p.Device)
		}
		t.Errorf("registrations of %v are not the %d wanted", devices, len(want))
	}
}

// keyTexts returns the private key of push.json in the ways it could be written.
func keyTexts(t *testing.T, dir string) []string {
	t.Helper()
	var f pushFile
	if err := json.Unmarshal([]byte(read(t, dir, pushName)), &f); err != nil || len(f.Key) != 32 {
		t.Fatalf("push.json holds no key: %v", err)
	}
	return []string{
		base64.StdEncoding.EncodeToString(f.Key), base64.RawStdEncoding.EncodeToString(f.Key),
		base64.RawURLEncoding.EncodeToString(f.Key), hex.EncodeToString(f.Key), string(f.Key),
	}
}

func subscriptionTexts(phones ...push.Phone) []string {
	var texts []string
	for _, p := range phones {
		texts = append(texts, p.Subscription.Endpoint, p.Subscription.P256dh, p.Subscription.Auth)
	}
	return texts
}

// nowhere checks that no file under dir, apart from those named, holds one of the
// texts.
func nowhere(t *testing.T, dir string, texts []string, apart ...string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || slices.Contains(apart, e.Name()) {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, text := range texts {
			if bytes.Contains(data, []byte(text)) {
				t.Errorf("%s holds text %d of the key or a registration", e.Name(), i)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// noPushFile checks that there is no push.json, no backup and no temporary file.
func noPushFile(t *testing.T, dir string) {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "*"+pushName+"*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 0 {
		t.Errorf("there is %v", found)
	}
}

// onlyPushFile checks that push.json is there, only readable by its owner, and
// alone.
func onlyPushFile(t *testing.T, dir string) {
	t.Helper()
	info, err := os.Stat(filepath.Join(dir, pushName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	found, err := filepath.Glob(filepath.Join(dir, "*"+pushName+"*"))
	if err != nil || len(found) != 1 {
		t.Errorf("there is %v, %v", found, err)
	}
}

// Key and registrations are only in push.json, 0600, and go with the switch or
// the phone.
func TestRule97(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	for _, id := range []string{"d_1", "d_2", "d_3"} {
		if err := s.PutDevice(device(id)); err != nil {
			t.Fatal(err)
		}
	}
	one, two := registration(t, "d_1"), registration(t, "d_2")

	// Before the switch is on there is nothing.
	off := func(s *Store) {
		t.Helper()
		noPushFile(t, dir)
		if s.PushKey() != nil {
			t.Error("there is a key")
		}
		wantPhones(t, s)
	}
	off(s)
	setPush(t, s, false)
	off(s)
	if ok, err := s.PutPushPhone(one); ok || !errors.Is(err, ErrPushOff) {
		t.Errorf("while off: %v, %v", ok, err)
	}
	off(s)
	off(openAt(t, dir))

	setPush(t, s, true)
	onlyPushFile(t, dir)
	key := s.PushKey()
	if key == nil || key.Public() == "" {
		t.Fatal("no key")
	}
	wantPhones(t, s)
	putPush(t, s, one)
	putPush(t, s, two)
	wantPhones(t, s, one, two)

	// The key stays, the same *push.Key, through other saves and a restart.
	c := defaults(t)
	c.Settings.Push.On, c.Settings.KeepAwake = true, false
	save(t, s, c)
	if s.PushKey() != key {
		t.Error("a save made another Key")
	}
	again := openAt(t, dir)
	if again.PushKey() == nil || again.PushKey().Public() != key.Public() {
		t.Error("the key changed at a restart")
	}
	wantPhones(t, again, one, two)

	// Its token names the constant of the brand.
	parts := strings.Split(key.Token("https://push.invalid", time.Now()), ".")
	if len(parts) != 3 {
		t.Fatal("no token")
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !strings.Contains(string(claims), `"sub":"`+brand.PushSubject+`"`) {
		t.Errorf("the token's sub is not the brand's: %v", err)
	}

	// A phone without a pairing gets nothing, and a second registration replaces
	// the first.
	if ok, err := s.PutPushPhone(registration(t, "d_9")); ok || err != nil {
		t.Errorf("unknown phone: %v, %v", ok, err)
	}
	wantPhones(t, s, one, two)
	replaced := one
	one = registration(t, "d_1")
	one.Done = true
	putPush(t, s, one)
	wantPhones(t, s, one, two)
	wantPhones(t, openAt(t, dir), one, two)
	onlyPushFile(t, dir)

	nowhere(t, dir, append(keyTexts(t, dir), subscriptionTexts(one, two, replaced)...), pushName)
	nowhere(t, dir, subscriptionTexts(replaced))

	// What the store hands out is its own.
	s.PushPhones()[0].Subscription.Endpoint = "changed"
	wantPhones(t, s, one, two)

	// A removed phone is gone from the file.
	if err := s.DeleteDevice("d_1"); err != nil {
		t.Fatal(err)
	}
	wantPhones(t, s, two)
	wantPhones(t, openAt(t, dir), two)
	nowhere(t, dir, subscriptionTexts(one))
	onlyPushFile(t, dir)

	// Deleted only if it is still the one that was found to be gone.
	if err := s.DeletePushSubscription("d_2", replaced.Subscription); err != nil {
		t.Fatal(err)
	}
	wantPhones(t, s, two)
	if err := s.DeletePushSubscription("d_2", two.Subscription); err != nil {
		t.Fatal(err)
	}
	wantPhones(t, s)
	wantPhones(t, openAt(t, dir))
	nowhere(t, dir, subscriptionTexts(two))

	putPush(t, s, two)
	for _, id := range []string{"d_9", "d_2", "d_2"} {
		if err := s.DeletePushPhone(id); err != nil {
			t.Fatal(err)
		}
	}
	wantPhones(t, openAt(t, dir))
	nowhere(t, dir, subscriptionTexts(two))

	three := registration(t, "d_3")
	putPush(t, s, two)
	putPush(t, s, three)
	if err := s.DeleteAllPushPhones(); err != nil {
		t.Fatal(err)
	}
	wantPhones(t, s)
	wantPhones(t, openAt(t, dir))
	nowhere(t, dir, subscriptionTexts(two, three))
	onlyPushFile(t, dir)
	if s.PushKey() != key {
		t.Error("removing the registrations changed the key")
	}

	// All phones removed, as when the connection is switched.
	putPush(t, s, two)
	putPush(t, s, three)
	if err := s.DeleteAllDevices(); err != nil {
		t.Fatal(err)
	}
	wantPhones(t, s)
	nowhere(t, dir, subscriptionTexts(two, three))
	onlyPushFile(t, dir)

	// The switch off: nothing is left.
	if err := s.PutDevice(device("d_1")); err != nil {
		t.Fatal(err)
	}
	putPush(t, s, one)
	texts := append(keyTexts(t, dir), subscriptionTexts(one)...)
	setPush(t, s, false)
	off(s)
	off(openAt(t, dir))
	nowhere(t, dir, texts)

	// On again: a new key and nobody signed up.
	setPush(t, s, true)
	onlyPushFile(t, dir)
	if s.PushKey() == nil || s.PushKey().Public() == key.Public() {
		t.Error("the old key is back")
	}
	wantPhones(t, s)
	nowhere(t, dir, texts)
}

// Open makes the file agree with the switch and the paired phones, and tightens
// and tidies it as it does the others.
func TestPushAtOpen(t *testing.T) {
	dir := t.TempDir()
	s := pushOn(t, dir, "d_1", "d_2")
	one, two := registration(t, "d_1"), registration(t, "d_2")
	putPush(t, s, one)
	putPush(t, s, two)
	public := s.PushKey().Public()
	saved := read(t, dir, pushName)
	file := filepath.Join(dir, pushName)

	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "."+pushName+".tmp-1", saved)
	write(t, dir, pushName+bakSuffix, saved)
	s = openAt(t, dir)
	onlyPushFile(t, dir)
	wantPhones(t, s, one, two)

	// A registration of a phone that is no longer paired, left by a write that
	// did not happen.
	if err := s.DeleteDevice("d_1"); err != nil {
		t.Fatal(err)
	}
	write(t, dir, pushName, saved)
	s = openAt(t, dir)
	wantPhones(t, s, two)
	nowhere(t, dir, subscriptionTexts(one))
	if s.PushKey().Public() != public {
		t.Error("the key changed")
	}

	// The switch off and a file left.
	setPush(t, s, false)
	write(t, dir, pushName, saved)
	s = openAt(t, dir)
	noPushFile(t, dir)
	if s.PushKey() != nil {
		t.Error("there is a key")
	}

	// The switch on and no file.
	setPush(t, s, true)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	s = openAt(t, dir)
	onlyPushFile(t, dir)
	if s.PushKey() == nil {
		t.Error("no key")
	}
	wantPhones(t, s)
}

// A file that cannot be understood is not set aside: it is made anew if the
// switch is on and removed if not, and nothing of it is logged.
func TestPushDamaged(t *testing.T) {
	base := t.TempDir()
	one := registration(t, "d_1")
	putPush(t, pushOn(t, base, "d_1"), one)
	good := read(t, base, pushName)

	edit := func(change func(map[string]any)) string {
		var fields map[string]any
		if err := json.Unmarshal([]byte(good), &fields); err != nil {
			t.Fatal(err)
		}
		change(fields)
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	set := func(name string, value any) string { return edit(func(f map[string]any) { f[name] = value }) }
	without := func(name string) string { return edit(func(f map[string]any) { delete(f, name) }) }
	cases := map[string]string{
		"empty": "", "cut": good[:len(good)/2], "null": "null", "a list": "[]",
		"no version": without("version"), "version 0": set("version", 0), "version text": set("version", "1"),
		"an unknown field": set("extra", 1), "more behind": good + "{}", "no key": without("key"),
		"a short key": set("key", "AAAA"), "not base64": set("key", "%"),
	}

	var log strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	texts := append(keyTexts(t, base), subscriptionTexts(one)...)
	for name, content := range cases {
		for _, on := range []bool{true, false} {
			dir := t.TempDir()
			s := pushOn(t, dir, "d_1")
			if !on {
				setPush(t, s, false)
			}
			write(t, dir, pushName, content)
			s, err := Open(dir)
			if err != nil {
				t.Fatalf("%s, on %v: %v", name, on, err)
			}
			wantPhones(t, s)
			nowhere(t, dir, texts)
			if !on {
				noPushFile(t, dir)
				if s.PushKey() != nil {
					t.Errorf("%s: a key while off", name)
				}
				continue
			}
			onlyPushFile(t, dir)
			if s.PushKey() == nil || openAt(t, dir).PushKey().Public() != s.PushKey().Public() {
				t.Errorf("%s: no lasting key", name)
			}
		}
	}

	written := log.String()
	if !strings.Contains(written, pushName) {
		t.Error("nothing was said")
	}
	for i, text := range texts {
		if strings.Contains(written, text) {
			t.Errorf("the log holds text %d of the key or the registration", i)
		}
	}

	// A folder in the file's place stops the start, as for the other files.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, pushName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("a folder was taken as the file")
	}
}

func TestPushNewer(t *testing.T) {
	dir := t.TempDir()
	const content = `{"version":2,"more":true}`
	write(t, dir, pushName, content)
	write(t, dir, configName, "{")
	if _, err := Open(dir); !errors.Is(err, ErrNewer) {
		t.Fatalf("Open: %v", err)
	}
	if read(t, dir, pushName) != content || read(t, dir, configName) != "{" || exists(dir, devicesName) {
		t.Error("the folder was changed")
	}
}

// block puts a folder that is not empty in the place of a file, so that it cannot
// be written, and returns how to put the file back.
func block(t *testing.T, dir, name string) (restore func()) {
	t.Helper()
	path := filepath.Join(dir, name)
	err := os.Rename(path, path+".aside")
	had := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if had {
			if err := os.Rename(path+".aside", path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A switch that cannot be stored stays as it was, and so does the file.
func TestPushSwitchFails(t *testing.T) {
	refused := func(t *testing.T, s *Store, on bool) {
		t.Helper()
		before, rev := s.Config()
		c := defaults(t)
		c.Settings.Push.On = on
		if _, err := s.SaveConfig(c, rev); err == nil {
			t.Fatal("no error")
		}
		if after, now := s.Config(); now != rev || !reflect.DeepEqual(after, before) {
			t.Error("the configuration changed")
		}
	}

	for _, name := range []string{pushName, configName} {
		t.Run("on, no "+name, func(t *testing.T) {
			dir := t.TempDir()
			s := openAt(t, dir)
			restore := block(t, dir, name)
			refused(t, s, true)
			restore()
			noPushFile(t, dir)
			if s.PushKey() != nil {
				t.Error("there is a key")
			}
		})
	}

	t.Run("off, no "+configName, func(t *testing.T) {
		dir := t.TempDir()
		s := pushOn(t, dir, "d_1")
		one := registration(t, "d_1")
		putPush(t, s, one)
		public := s.PushKey().Public()
		restore := block(t, dir, configName)
		refused(t, s, false)
		restore()
		onlyPushFile(t, dir)
		wantPhones(t, s, one)
		again := openAt(t, dir)
		wantPhones(t, again, one)
		if again.PushKey().Public() != public || s.PushKey().Public() != public {
			t.Error("the key changed")
		}
	})
}

// A registration that cannot be written changes nothing, but a removed phone
// loses its registration all the same.
func TestPushWriteFails(t *testing.T) {
	dir := t.TempDir()
	s := pushOn(t, dir, "d_1", "d_2")
	one, two := registration(t, "d_1"), registration(t, "d_2")
	putPush(t, s, one)
	restore := block(t, dir, pushName)

	if ok, err := s.PutPushPhone(two); !ok || err == nil {
		t.Errorf("PutPushPhone = %v, %v", ok, err)
	}
	if err := s.DeletePushPhone("d_1"); err == nil {
		t.Error("DeletePushPhone: no error")
	}
	if err := s.DeletePushSubscription("d_1", one.Subscription); err == nil {
		t.Error("DeletePushSubscription: no error")
	}
	if err := s.DeleteAllPushPhones(); err == nil {
		t.Error("DeleteAllPushPhones: no error")
	}
	wantPhones(t, s, one)

	if err := s.DeleteDevice("d_1"); err != nil {
		t.Errorf("DeleteDevice: %v", err)
	}
	wantPhones(t, s)
	if len(s.Devices()) != 1 {
		t.Error("the phone is still paired")
	}

	// The next start clears the file.
	restore()
	wantPhones(t, openAt(t, dir))
	nowhere(t, dir, subscriptionTexts(one))
}
