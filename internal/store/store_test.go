package store

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/platform/fake"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func defaults(t *testing.T) model.Config {
	t.Helper()
	pinned, err := fake.New().PinnedApps()
	if err != nil {
		t.Fatal(err)
	}
	return DefaultConfig(pinned, true)
}

func save(t *testing.T, s *Store, c model.Config) {
	t.Helper()
	_, rev := s.Config()
	if _, err := s.SaveConfig(c, rev); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
}

func device(id string) model.Device {
	return model.Device{ID: id, Name: "Phone " + id, Key: model.NewToken(32), CreatedAt: 1, LastSeen: 1}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func brokenFiles(t *testing.T, dir, name string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, name+".broken-*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFreshThenSave(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if !s.Fresh() {
		t.Fatal("a new folder is not fresh")
	}
	if exists(dir, "config.json") {
		t.Fatal("Open wrote config.json")
	}
	if _, rev := s.Config(); rev != 1 {
		t.Fatalf("first revision = %d", rev)
	}
	if !strings.HasPrefix(s.Inst(), "i_") || !model.ValidID(s.Inst()) {
		t.Fatalf("inst = %q", s.Inst())
	}
	if len(s.Devices()) != 0 {
		t.Fatal("a new folder has devices")
	}
	if s.LogDir() != filepath.Join(dir, "logs") || s.HookHeaderPath() != filepath.Join(dir, "hook.hdr") {
		t.Fatalf("paths: %q, %q", s.LogDir(), s.HookHeaderPath())
	}

	var seen []int
	var got model.Config
	s.OnConfig(func(c model.Config, rev int) {
		// Calling back into the store shows that the lock is not held.
		if _, now := s.Config(); now != rev {
			t.Errorf("revision in callback = %d, store has %d", rev, now)
		}
		seen, got = append(seen, rev), c
	})
	want := defaults(t)
	rev, err := s.SaveConfig(want, 1)
	if err != nil || rev != 2 {
		t.Fatalf("SaveConfig = %d, %v", rev, err)
	}
	if s.Fresh() {
		t.Fatal("still fresh after a save")
	}
	if !slices.Equal(seen, []int{2}) || !reflect.DeepEqual(got, want) {
		t.Fatalf("callback: revisions %v", seen)
	}

	again := open(t, dir)
	c, rev := again.Config()
	if again.Fresh() || rev != 1 || !reflect.DeepEqual(c, want) {
		t.Fatalf("round trip: fresh=%v rev=%d equal=%v", again.Fresh(), rev, reflect.DeepEqual(c, want))
	}
	if again.Inst() != s.Inst() {
		t.Fatal("inst changed")
	}
	if again.HookToken() != s.HookToken() || again.ControlToken() != s.ControlToken() {
		t.Fatal("a token changed")
	}
}

func TestTokens(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, token := range []string{s.HookToken(), s.ControlToken()} {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatal("a token is not 32 bytes of base64url")
		}
	}
	if s.HookToken() == s.ControlToken() {
		t.Fatal("the two tokens are the same")
	}
	if read(t, dir, "hook.hdr") != "X-Deck-Hook: "+s.HookToken()+"\n" {
		t.Fatal("hook.hdr has the wrong form")
	}
	if read(t, dir, "control.token") != s.ControlToken() {
		t.Fatal("control.token does not hold the token")
	}
}

func TestConflict(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	first := defaults(t)
	save(t, s, first)
	calls := 0
	s.OnConfig(func(model.Config, int) { calls++ })

	second := defaults(t)
	second.Settings.KeepAwake = false
	if _, err := s.SaveConfig(second, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	c, rev := s.Config()
	if rev != 2 || !c.Settings.KeepAwake || calls != 0 {
		t.Fatalf("a refused save changed something: rev=%d calls=%d", rev, calls)
	}

	// Validation comes before the revision.
	second.Settings.Port = 1
	_, err := s.SaveConfig(second, 1)
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Error() != "settings.port: Choose a port from 1024 to 65535" {
		t.Fatalf("invalid and stale: %v", err)
	}
}

func TestFailedWriteKeepsRevision(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	save(t, s, defaults(t))
	if err := os.Mkdir(filepath.Join(dir, "config.json.bak"), 0o700); err != nil {
		t.Fatal(err)
	}
	before := read(t, dir, "config.json")
	c, rev := s.Config()
	c.Settings.KeepAwake = false
	if _, err := s.SaveConfig(c, rev); err == nil {
		t.Fatal("the save did not fail")
	}
	now, nowRev := s.Config()
	if nowRev != rev || !now.Settings.KeepAwake || read(t, dir, "config.json") != before {
		t.Fatal("a failed save changed something")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".*.tmp-*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

// A crash between the write of a temp file and the rename leaves a temp file.
func TestLeftoverTemp(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	want := defaults(t)
	save(t, s, want)
	if err := s.PutDevice(device("d_1")); err != nil {
		t.Fatal(err)
	}
	temps := []string{
		".config.json.tmp-123", ".config.json.bak.tmp-9", ".devices.json.tmp-4",
		".hook.hdr.tmp-5", ".control.token.tmp-6",
	}
	for _, name := range temps {
		write(t, dir, name, `{"version":1,"settings":{"po`)
	}
	write(t, dir, ".other.tmp-1", "not ours")

	again := open(t, dir)
	if c, _ := again.Config(); !reflect.DeepEqual(c, want) {
		t.Fatal("the configuration changed")
	}
	if len(again.Devices()) != 1 || again.HookToken() != s.HookToken() {
		t.Fatal("devices or token changed")
	}
	for _, name := range temps {
		if exists(dir, name) {
			t.Errorf("%s was not deleted", name)
		}
	}
	if !exists(dir, ".other.tmp-1") {
		t.Error("a file of somebody else was deleted")
	}
}

func TestBrokenUsesBackup(t *testing.T) {
	for _, bad := range []struct{ name, content string }{
		{"cut off", `{"version":1,"settings":{`},
		{"unknown field", `{"version":1,"surprise":true}`},
		{"invalid", `{"version":1}`},
		{"older with no migration", `{"version":0}`},
		{"empty", ""},
	} {
		t.Run(bad.name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			old := defaults(t)
			save(t, s, old)
			newer := defaults(t)
			newer.Settings.KeepAwake = false
			save(t, s, newer)
			write(t, dir, "config.json", bad.content)

			again := open(t, dir)
			c, _ := again.Config()
			if again.Fresh() || !reflect.DeepEqual(c, old) {
				t.Fatalf("backup not used: fresh=%v", again.Fresh())
			}
			broken := brokenFiles(t, dir, "config.json")
			if len(broken) != 1 || read(t, dir, filepath.Base(broken[0])) != bad.content {
				t.Fatalf("broken files: %v", broken)
			}
			// The next start finds a good file.
			third := open(t, dir)
			if c, _ := third.Config(); third.Fresh() || !reflect.DeepEqual(c, old) {
				t.Fatal("the restored configuration is lost")
			}
		})
	}

	t.Run("devices", func(t *testing.T) {
		dir := t.TempDir()
		s := open(t, dir)
		for _, id := range []string{"d_1", "d_2"} {
			if err := s.PutDevice(device(id)); err != nil {
				t.Fatal(err)
			}
		}
		write(t, dir, "devices.json", "{")
		again := open(t, dir)
		if d := again.Devices(); len(d) != 0 || again.Inst() == s.Inst() {
			t.Fatalf("devices were not started again: %d devices", len(d))
		}
		if len(brokenFiles(t, dir, "devices.json")) != 1 || !exists(dir, "devices.json") {
			t.Fatal("broken file not moved, or no new one written")
		}
	})
}

func TestBothBroken(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, name := range []string{"config.json", "config.json.bak", "devices.json", "devices.json.bak"} {
		write(t, dir, name, "{")
	}
	again := open(t, dir)
	if !again.Fresh() {
		t.Fatal("not fresh")
	}
	if len(again.Devices()) != 0 || again.Inst() == "" || again.Inst() == s.Inst() {
		t.Fatal("devices were not started again")
	}
	if len(brokenFiles(t, dir, "config.json")) != 1 || len(brokenFiles(t, dir, "devices.json")) != 1 {
		t.Fatal("broken files were not moved")
	}
	if exists(dir, "config.json") {
		t.Fatal("config.json exists")
	}
	save(t, again, defaults(t))
	if open(t, dir).Fresh() {
		t.Fatal("still fresh after a save")
	}
}

func TestBrokenWithoutBackup(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "config.json", "{")
	s := open(t, dir)
	if !s.Fresh() || len(brokenFiles(t, dir, "config.json")) != 1 {
		t.Fatal("a broken file without a backup is not handled")
	}
}

func TestNewerRefused(t *testing.T) {
	const newer = `{"version":14,"something":"new"}`
	for _, name := range []string{"config.json", "devices.json"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, name, newer)
			if _, err := Open(dir); !errors.Is(err, ErrNewer) {
				t.Fatalf("Open: %v", err)
			}
			if read(t, dir, name) != newer || len(brokenFiles(t, dir, name)) != 0 {
				t.Fatal("the newer file was touched")
			}
		})
		if name != configName {
			continue // only config.json has a backup
		}
		t.Run(name+" backup", func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, name, "{")
			write(t, dir, name+".bak", newer)
			if _, err := Open(dir); !errors.Is(err, ErrNewer) {
				t.Fatalf("Open: %v", err)
			}
			if read(t, dir, name) != "{" || read(t, dir, name+".bak") != newer {
				t.Fatal("a file was touched")
			}
		})
	}
}

func TestMigrate(t *testing.T) {
	migrations[0] = func(doc map[string]any) error {
		doc["macros"] = []any{}
		delete(doc, "old")
		return nil
	}
	t.Cleanup(func() { delete(migrations, 0) })

	dir := t.TempDir()
	s := open(t, dir)
	save(t, s, defaults(t))
	old := strings.Replace(read(t, dir, "config.json"), fmt.Sprintf(`"version": %d,`, model.ConfigVersion), `"version": 0, "old": 1,`, 1)
	write(t, dir, "config.json", old)

	c, _ := open(t, dir).Config()
	if !reflect.DeepEqual(c, defaults(t)) || len(brokenFiles(t, dir, "config.json")) != 0 {
		t.Fatal("the old configuration was not migrated")
	}
}

func TestModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)
	save(t, s, defaults(t))
	save(t, s, defaults(t))
	for _, id := range []string{"d_1", "d_2"} {
		if err := s.PutDevice(device(id)); err != nil {
			t.Fatal(err)
		}
	}

	check := func() {
		t.Helper()
		for _, d := range []string{dir, s.LogDir()} {
			info, err := os.Stat(d)
			if err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("%s: %v %v", d, info.Mode(), err)
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			names = append(names, e.Name())
			info, err := e.Info()
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s: mode %v, %v", e.Name(), info.Mode(), err)
			}
		}
		want := []string{"config.json", "config.json.bak", "control.token", "devices.json", "history.json", "hook.hdr"}
		if !slices.Equal(names, want) {
			t.Fatalf("files: %v", names)
		}
	}
	check()

	// Open repairs modes that somebody widened.
	for _, name := range []string{"config.json", "devices.json", "history.json", "hook.hdr", "control.token"} {
		if err := os.Chmod(filepath.Join(dir, name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s = open(t, dir)
	check()
}

func TestCopyIsolated(t *testing.T) {
	s := open(t, t.TempDir())
	var fromCallback model.Config
	s.OnConfig(func(c model.Config, _ int) { fromCallback = c })
	input := defaults(t)
	save(t, s, input)

	input.Profiles[0].Pages[0].Keys[0].Label = "changed input"
	fromCallback.Profiles[0].Pages[0].Keys[0].Label = "changed in callback"
	one, _ := s.Config()
	one.Profiles[0].Pages[0].Keys[0].Label = "changed copy"
	two, _ := s.Config()
	if !reflect.DeepEqual(two, defaults(t)) {
		t.Fatalf("label = %q", two.Profiles[0].Pages[0].Keys[0].Label)
	}

	if err := s.PutDevice(device("d_1")); err != nil {
		t.Fatal(err)
	}
	s.Devices()[0].Name = "changed"
	if s.Devices()[0].Name != "Phone d_1" {
		t.Fatal("Devices returns the store's own slice")
	}
}

func TestDevices(t *testing.T) {
	s := open(t, t.TempDir())
	d := device("d_1")
	if err := s.PutDevice(d); err != nil {
		t.Fatal(err)
	}
	d.Name = "Renamed"
	if err := s.PutDevice(d); err != nil {
		t.Fatal(err)
	}
	if got := s.Devices(); len(got) != 1 || got[0].Name != "Renamed" {
		t.Fatalf("%d devices", len(got))
	}
	key, ok := s.DeviceKey("d_1")
	if !ok || base64.RawURLEncoding.EncodeToString(key) != d.Key {
		t.Fatal("DeviceKey does not return the key")
	}
	if _, ok := s.DeviceKey("d_2"); ok {
		t.Fatal("an unknown device has a key")
	}
	for _, bad := range []string{"", "not base64!"} {
		d.Key = bad
		if err := s.PutDevice(d); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.DeviceKey("d_1"); ok {
			t.Fatalf("key %q was accepted", bad)
		}
	}
}

func TestTouchBatched(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	clock := time.Now()
	s.now = func() time.Time { return clock }
	if err := s.PutDevice(device("d_1")); err != nil {
		t.Fatal(err)
	}
	onDisk := func() int64 {
		d, err := parseDevices([]byte(read(t, dir, "devices.json")))
		if err != nil {
			t.Fatal(err)
		}
		return d.Devices[0].LastSeen
	}
	touch := func(after time.Duration) int64 {
		clock = clock.Add(after)
		s.Touch("d_1", clock)
		if s.Devices()[0].LastSeen != model.Ms(clock) {
			t.Fatal("memory was not updated")
		}
		return model.Ms(clock)
	}

	touch(time.Minute)
	touch(8 * time.Minute)
	if onDisk() != 1 {
		t.Fatal("written within 10 minutes")
	}
	due := touch(time.Minute)
	if onDisk() != due {
		t.Fatal("not written after 10 minutes")
	}
	last := touch(time.Minute)
	if onDisk() != due {
		t.Fatal("written again within 10 minutes")
	}
	s.Touch("d_unknown", clock)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if onDisk() != last {
		t.Fatal("Close did not write")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteDevice(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, id := range []string{"d_1", "d_2"} {
		if err := s.PutDevice(device(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteDevice("d_1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.DeviceKey("d_1"); ok {
		t.Fatal("a deleted device has a key")
	}
	if err := s.DeleteDevice("d_1"); err != nil {
		t.Fatalf("unknown device: %v", err)
	}
	s.Touch("d_1", time.Now())
	got := open(t, dir).Devices()
	if len(got) != 1 || got[0].ID != "d_2" {
		t.Fatalf("%d devices after reopening", len(got))
	}
}

func TestRenameDevice(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	d := device("d_1")
	if err := s.PutDevice(d); err != nil {
		t.Fatal(err)
	}
	before, ok := s.DeviceKey("d_1")
	if !ok {
		t.Fatal("no key")
	}

	if found, err := s.RenameDevice("d_1", "Desk phone"); !found || err != nil {
		t.Fatalf("known device: %v, %v", found, err)
	}
	want := d
	want.Name = "Desk phone"
	if got := s.Devices(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("devices = %d, name %q", len(got), got[0].Name)
	}
	if found, err := s.RenameDevice("d_2", "Other"); found || err != nil {
		t.Fatalf("unknown device: %v, %v", found, err)
	}
	if got := s.Devices(); len(got) != 1 {
		t.Fatalf("an unknown ID added a device: %d", len(got))
	}

	reopened := open(t, dir)
	if got := reopened.Devices(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("after reopening: %d devices", len(got))
	}
	if key, ok := reopened.DeviceKey("d_1"); !ok || !bytes.Equal(key, before) {
		t.Fatal("renaming changed the key")
	}
}

func TestRenameNeverRestores(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for i := range 200 {
		id := fmt.Sprintf("d_%d", i)
		if err := s.PutDevice(device(id)); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			<-start
			if _, err := s.RenameDevice(id, "Renamed"); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			<-start
			if err := s.DeleteDevice(id); err != nil {
				t.Error(err)
			}
		})
		close(start)
		wg.Wait()
		if _, ok := s.DeviceKey(id); ok {
			t.Fatalf("%s: a removed device has a key", id)
		}
		if got := s.Devices(); len(got) != 0 {
			t.Fatalf("%s: %d devices left", id, len(got))
		}
	}
	if got := open(t, dir).Devices(); len(got) != 0 {
		t.Fatalf("%d devices after reopening", len(got))
	}
}

func TestSaveRefusesVersion(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	save(t, s, defaults(t))
	before := read(t, dir, "config.json")

	c, rev := s.Config()
	c.Version = model.ConfigVersion + 1
	_, err := s.SaveConfig(c, rev)
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Error() != "version: Unknown value" {
		t.Fatalf("SaveConfig: %v", err)
	}
	if read(t, dir, "config.json") != before || exists(dir, "config.json.bak") {
		t.Fatal("a refused save wrote something")
	}
	if open(t, dir).Fresh() {
		t.Fatal("the configuration is lost")
	}
}

func TestNoDeviceBackup(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	removed := device("d_1")
	for _, d := range []model.Device{removed, device("d_2")} {
		if err := s.PutDevice(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteDevice(removed.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.PutDevice(device("d_3")); err != nil {
		t.Fatal(err)
	}
	if exists(dir, "devices.json.bak") {
		t.Fatal("devices.json has a backup")
	}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), removed.Key) {
			t.Errorf("the removed key is in %s", e.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBrokenDevices(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if err := s.PutDevice(device("d_1")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "devices.json.bak", read(t, dir, "devices.json"))
	write(t, dir, "devices.json", "{")

	again := open(t, dir)
	if len(again.Devices()) != 0 || again.Inst() == "" || again.Inst() == s.Inst() {
		t.Fatal("devices were not started again")
	}
	if _, ok := again.DeviceKey("d_1"); ok {
		t.Fatal("a device of the backup has a key")
	}
	broken := brokenFiles(t, dir, "devices.json")
	if len(broken) != 1 || read(t, dir, filepath.Base(broken[0])) != "{" {
		t.Fatalf("broken files: %v", broken)
	}
	if exists(dir, "devices.json.bak") {
		t.Fatal("devices.json.bak is still there")
	}
}

func TestOldBackupsRemoved(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	save(t, s, defaults(t))
	save(t, s, defaults(t))
	old := []string{"devices.json.bak", "hook.hdr.bak", "control.token.bak"}
	for _, name := range old {
		write(t, dir, name, "old")
	}
	open(t, dir)
	for _, name := range old {
		if exists(dir, name) {
			t.Errorf("%s is still there", name)
		}
	}
	if !exists(dir, "config.json.bak") {
		t.Error("config.json.bak is gone")
	}
}

func TestPeek(t *testing.T) {
	type file struct {
		content  string
		modified time.Time
	}
	snapshot := func(t *testing.T, dir string) map[string]file {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]file{}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			f := file{modified: info.ModTime()}
			if !e.IsDir() {
				f.content = read(t, dir, e.Name())
			}
			files[e.Name()] = f
		}
		return files
	}
	// peek runs Peek and checks that the folder stays exactly as it was.
	peek := func(t *testing.T, dir string) (string, int) {
		t.Helper()
		write(t, dir, ".config.json.tmp-123", "half written")
		past := time.Now().Add(-time.Hour)
		for name := range snapshot(t, dir) {
			if err := os.Chtimes(filepath.Join(dir, name), past, past); err != nil {
				t.Fatal(err)
			}
		}
		before := snapshot(t, dir)
		token, port := Peek(dir)
		if after := snapshot(t, dir); !reflect.DeepEqual(after, before) {
			t.Error("Peek changed the folder")
		}
		return token, port
	}
	// prepared returns a folder with a saved configuration on admin port 50000.
	prepared := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		s := open(t, dir)
		c := defaults(t)
		c.Settings.AdminPort = 50000
		save(t, s, c)
		return dir, s.ControlToken()
	}

	t.Run("normal", func(t *testing.T) {
		dir, want := prepared(t)
		if token, port := peek(t, dir); token != want || port != 50000 {
			t.Fatalf("token matches: %v, port %d", token == want, port)
		}
	})
	t.Run("empty folder", func(t *testing.T) {
		dir := t.TempDir()
		if token, port := Peek(dir); token != "" || port != 47801 {
			t.Fatalf("token empty: %v, port %d", token == "", port)
		}
		if files := snapshot(t, dir); len(files) != 0 {
			t.Fatalf("Peek made %d files", len(files))
		}
	})
	t.Run("damaged config", func(t *testing.T) {
		dir, want := prepared(t)
		write(t, dir, "config.json", `{"settings":{"adminPort":50000`)
		if token, port := peek(t, dir); token != want || port != 47801 {
			t.Fatalf("token matches: %v, port %d", token == want, port)
		}
	})
	t.Run("port out of range", func(t *testing.T) {
		for _, bad := range []string{"0", "1023", "65536"} {
			dir, _ := prepared(t)
			write(t, dir, "config.json", `{"settings":{"adminPort":`+bad+`}}`)
			if _, port := peek(t, dir); port != 47801 {
				t.Errorf("%s: port %d", bad, port)
			}
		}
	})
	t.Run("damaged token", func(t *testing.T) {
		for _, bad := range []string{"", "short", "not base64!"} {
			dir, _ := prepared(t)
			write(t, dir, "control.token", bad)
			if token, port := peek(t, dir); token != "" || port != 50000 {
				t.Errorf("%q: token empty: %v, port %d", bad, token == "", port)
			}
		}
	})
}
