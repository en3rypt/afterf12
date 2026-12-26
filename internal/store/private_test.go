package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"deck/internal/model"
)

const tailName = "mac.tail1234.ts.net"

func openAt(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantPrivate(t *testing.T, s *Store, on bool, name string) {
	t.Helper()
	if gotOn, gotName := s.Private(); gotOn != on || gotName != name {
		t.Errorf("Private() = %v, %q, want %v, %q", gotOn, gotName, on, name)
	}
}

func TestPrivate(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	file := filepath.Join(dir, "private.json")
	wantPrivate(t, s, false, "")
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file is there before anything was chosen: %v", err)
	}

	for _, c := range []struct {
		on   bool
		name string
		want string
	}{
		{true, tailName, "{\n  \"version\": 1,\n  \"on\": true,\n  \"name\": \"" + tailName + "\"\n}\n"},
		{false, "", "{\n  \"version\": 1,\n  \"on\": false,\n  \"name\": \"\"\n}\n"},
		{true, tailName, "{\n  \"version\": 1,\n  \"on\": true,\n  \"name\": \"" + tailName + "\"\n}\n"},
	} {
		if err := s.SetPrivate(c.on, c.name); err != nil {
			t.Fatal(err)
		}
		wantPrivate(t, s, c.on, c.name)
		if data, err := os.ReadFile(file); err != nil || string(data) != c.want {
			t.Errorf("private.json = %q, %v", data, err)
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode: %v, %v", info.Mode(), err)
		}
		wantPrivate(t, openAt(t, dir), c.on, c.name)
	}

	// A mode that was loosened is tightened again.
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	openAt(t, dir)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode after opening: %v, %v", info.Mode(), err)
	}
}

// What cannot be understood never opens the port to the network.
func TestPrivateDamaged(t *testing.T) {
	for _, content := range []string{
		"", "{", "null", `{"on":false}`, `{"version":1,"on":"no"}`,
		`{"version":1,"on":false,"name":"","extra":1}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "private.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		s := openAt(t, dir)
		if on, name := s.Private(); !on || name != "" {
			t.Errorf("%q: Private() = %v, %q", content, on, name)
		}
		// The next start finds the same.
		if on, _ := openAt(t, dir).Private(); !on {
			t.Errorf("%q: off after another start", content)
		}
	}
}

func TestPrivateNewer(t *testing.T) {
	dir := t.TempDir()
	content := []byte(`{"version":2,"on":false}`)
	if err := os.WriteFile(filepath.Join(dir, "private.json"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrNewer) {
		t.Fatalf("error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "devices.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder was written to: %v", err)
	}
}

func TestDeleteAllDevices(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	put := func() {
		for _, id := range []string{"d_1", "d_2"} {
			if err := s.PutDevice(model.Device{ID: id, Name: id, Key: "a2V5"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	gone := func(s *Store) {
		t.Helper()
		if n := len(s.Devices()); n != 0 {
			t.Errorf("%d devices", n)
		}
		for _, id := range []string{"d_1", "d_2"} {
			if _, ok := s.DeviceKey(id); ok {
				t.Errorf("%s still has a key", id)
			}
		}
	}
	put()
	inst := s.Inst()
	if err := s.DeleteAllDevices(); err != nil {
		t.Fatal(err)
	}
	gone(s)
	again := openAt(t, dir)
	gone(again)
	if again.Inst() != inst {
		t.Error("the installation ID changed")
	}
	if err := s.DeleteAllDevices(); err != nil {
		t.Errorf("with none: %v", err)
	}

	// A file that cannot be written: the keys are dead all the same.
	put()
	file := filepath.Join(dir, "devices.json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(file, "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAllDevices(); err == nil {
		t.Error("no error")
	}
	gone(s)
	if err := os.RemoveAll(file); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	gone(openAt(t, dir))
}

func TestConfigSaveKeepsPrivate(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	if err := s.SetPrivate(true, tailName); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "private.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	_, rev := s.Config()
	config := DefaultConfig(nil, false)
	config.Settings.ExtraHosts = model.List[string]{"desk.example.net"}
	config.Settings.KeepAwake = !config.Settings.KeepAwake
	if _, err := s.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}
	wantPrivate(t, s, true, tailName)
	if after, err := os.ReadFile(file); err != nil || string(after) != string(before) {
		t.Errorf("private.json changed: %q, %v", after, err)
	}
	wantPrivate(t, openAt(t, dir), true, tailName)
}
