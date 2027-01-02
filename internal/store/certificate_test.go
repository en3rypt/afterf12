package store

// Every certificate and key here is made by the running test, in memory and in
// its temporary folder.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/cert"
	"deck/internal/model"
	"deck/internal/push"
)

const certName = "certificate.json"

// makeCertificate makes one as of now.
func makeCertificate(t *testing.T, now time.Time) Certificate {
	t.Helper()
	made, err := cert.Make("macbook.local", netip.MustParseAddr("192.168.1.20"), now)
	if err != nil {
		t.Fatal(err)
	}
	return Certificate(made)
}

func wantCertificate(t *testing.T, s *Store, want Certificate, on, usable bool) {
	t.Helper()
	got, gotOn, gotUsable := s.Certificate()
	if gotOn != on || gotUsable != usable {
		t.Errorf("Certificate(): on %v, usable %v, want %v, %v", gotOn, gotUsable, on, usable)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Certificate() is another one: tag %q, want %q", got.Tag, want.Tag)
	}
}

func onlyFile(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), certName) && e.Name() != certName {
			t.Errorf("beside the file there is %s", e.Name())
		}
	}
}

func TestCertificate(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	file := filepath.Join(dir, certName)
	wantCertificate(t, s, Certificate{}, false, false)
	if exists(dir, certName) {
		t.Error("the file is there before anything was chosen")
	}
	if err := s.DeleteCertificate(); err != nil {
		t.Errorf("deleting nothing: %v", err)
	}

	for range 2 { // the second replaces the first
		c := makeCertificate(t, time.Now())
		if err := s.SetCertificate(c); err != nil {
			t.Fatal(err)
		}
		wantCertificate(t, s, c, true, true)
		wantCertificate(t, openAt(t, dir), c, true, true)
		onlyFile(t, dir)
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode: %v, %v", info.Mode(), err)
		}

		var saved map[string]any
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &saved) != nil {
			t.Fatal("not JSON", err)
		}
		want := []string{"authority", "ends", "host", "key", "network", "server", "tag", "version"}
		if got := slices.Sorted(maps.Keys(saved)); !slices.Equal(got, want) {
			t.Errorf("fields = %v", got)
		}
		if saved["version"] != 1.0 || saved["tag"] != c.Tag || saved["host"] != c.Host {
			t.Error("version, tag or host is wrong")
		}
		for name, data := range map[string][]byte{"authority": c.Authority, "server": c.Server, "key": c.Key} {
			if saved[name] != base64.StdEncoding.EncodeToString(data) {
				t.Errorf("%s is not its base64", name)
			}
		}

		// What the store hands out or was given is its own.
		got, _, _ := s.Certificate()
		got.Key[0]++
		c.Authority[0]++
		again, _, _ := s.Certificate()
		if again.Key[0] == got.Key[0] || again.Authority[0] == c.Authority[0] {
			t.Error("the store's bytes can be changed from outside")
		}
	}

	// A mode that was loosened is tightened again, and what an interrupted write
	// or another program left of the key goes.
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "."+certName+".tmp-1", "x")
	write(t, dir, certName+".bak", "x")
	openAt(t, dir)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode after opening: %v, %v", info.Mode(), err)
	}
	onlyFile(t, dir)

	if err := s.DeleteCertificate(); err != nil {
		t.Fatal(err)
	}
	wantCertificate(t, s, Certificate{}, false, false)
	wantCertificate(t, openAt(t, dir), Certificate{}, false, false)
	if exists(dir, certName) {
		t.Error("the file is still there")
	}
}

// A certificate that has ended is still the one in use.
func TestCertificateEnded(t *testing.T) {
	dir := t.TempDir()
	c := makeCertificate(t, time.Now().Add(-1000*24*time.Hour))
	if err := openAt(t, dir).SetCertificate(c); err != nil {
		t.Fatal(err)
	}
	wantCertificate(t, openAt(t, dir), c, true, true)
}

// What cannot be read or used leaves the mode on, the file in place, and nothing
// of it in the log.
func TestCertificateUnusable(t *testing.T) {
	good, other := makeCertificate(t, time.Now()), makeCertificate(t, time.Now())
	encode := func(edit func(map[string]any)) string {
		data, err := json.Marshal(certificateFile{1, good})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		edit(fields)
		if data, err = json.Marshal(fields); err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	set := func(name string, value any) string { return encode(func(f map[string]any) { f[name] = value }) }
	without := func(name string) string { return encode(func(f map[string]any) { delete(f, name) }) }

	cases := map[string]string{
		"empty": "", "cut": "{", "null": "null", "a list": "[]",
		"no version": without("version"), "version 0": set("version", 0), "version text": set("version", "1"),
		"an unknown field": set("extra", 1), "more behind": encode(func(map[string]any) {}) + "{}",
		"no tag": without("tag"), "no network": without("network"), "a wide network": set("network", "192.168.0.0/16"),
		"a bad network": set("network", "192.168.1"), "a bad end": set("ends", "soon"),
		"no authority": without("authority"), "no server": without("server"), "no key": without("key"),
		"not base64": set("key", "%"), "another key": set("key", other.Key), "another authority": set("authority", other.Authority),
	}

	var log strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	for name, content := range cases {
		dir := t.TempDir()
		write(t, dir, certName, content)
		s := openAt(t, dir)
		c, on, usable := s.Certificate()
		if !on || usable || !reflect.DeepEqual(c, Certificate{}) {
			t.Errorf("%s: on %v, usable %v", name, on, usable)
		}
		if read(t, dir, certName) != content {
			t.Errorf("%s: the file was changed", name)
		}
		onlyFile(t, dir)
		// Turning the mode off is still possible.
		if err := s.DeleteCertificate(); err != nil {
			t.Fatal(err)
		}
		wantCertificate(t, openAt(t, dir), Certificate{}, false, false)
	}

	// A folder in the file's place.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, certName), 0o700); err != nil {
		t.Fatal(err)
	}
	wantCertificate(t, openAt(t, dir), Certificate{}, true, false)

	written := log.String()
	if !strings.Contains(written, certName) {
		t.Errorf("nothing was said: %s", written)
	}
	for _, secret := range []string{
		good.Tag + `"`, "macbook", "192.168.", base64.StdEncoding.EncodeToString(good.Key),
		base64.StdEncoding.EncodeToString(good.Authority),
	} {
		if strings.Contains(written, secret) {
			t.Error("the log holds something of the certificate")
		}
	}
}

func TestCertificateNewer(t *testing.T) {
	dir := t.TempDir()
	const content = `{"version":2,"more":true}`
	write(t, dir, certName, content)
	write(t, dir, "config.json", "{")
	if _, err := Open(dir); !errors.Is(err, ErrNewer) {
		t.Fatalf("Open: %v", err)
	}
	if read(t, dir, certName) != content || read(t, dir, "config.json") != "{" {
		t.Error("the folder was changed")
	}
}

// A call that fails changes nothing.
func TestCertificateFails(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	broken := makeCertificate(t, time.Now())
	broken.Key = makeCertificate(t, time.Now()).Key
	for _, c := range []Certificate{{}, broken} {
		if err := s.SetCertificate(c); err == nil || strings.Contains(err.Error(), "macbook") {
			t.Errorf("SetCertificate: %v", err)
		}
	}
	wantCertificate(t, s, Certificate{}, false, false)
	if _, err := os.Stat(filepath.Join(dir, certName)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file was written: %v", err)
	}

	// Neither can a file be written over a folder that is not empty, nor the
	// folder removed as a file.
	if err := os.MkdirAll(filepath.Join(dir, certName, "kept"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCertificate(makeCertificate(t, time.Now())); err == nil {
		t.Error("written")
	}
	wantCertificate(t, s, Certificate{}, false, false)
	onlyFile(t, dir)
	s = openAt(t, dir)
	// Opening took the right to enter the folder away, as it does for a file.
	if err := os.Chmod(filepath.Join(dir, certName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCertificate(); err == nil {
		t.Error("removed")
	}
	wantCertificate(t, s, Certificate{}, true, false)
}

// A switch that can't be saved leaves everything as it was: the phones with their
// rights and keys, their registrations and the connection, in memory and on disk.
func TestRule131(t *testing.T) {
	type kept struct {
		devices           []model.Device
		pushed            []push.Phone
		certificate       Certificate
		certified, usable bool
		private           bool
		name              string
	}
	look := func(s *Store) (k kept) {
		k.devices, k.pushed = s.Devices(), s.PushPhones()
		k.certificate, k.certified, k.usable = s.Certificate()
		k.private, k.name = s.Private()
		return k
	}
	// Without the values, which hold keys.
	same := func(t *testing.T, what string, got, want kept) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d phones, %d registrations, certificate %v, private %v; want %d, %d, %v, %v",
				what, len(got.devices), len(got.pushed), got.certified, got.private,
				len(want.devices), len(want.pushed), want.certified, want.private)
		}
	}
	// ready is a store with two paired phones that have signed up, and the state
	// that the switch leaves.
	ready := func(t *testing.T, before func(s *Store) error) (string, *Store) {
		t.Helper()
		dir := t.TempDir()
		s := pushOn(t, dir, "d_1", "d_2")
		if ok, err := s.SetDeviceMay("d_2", model.List[string]{model.MayMacros}); err != nil || !ok {
			t.Fatal(ok, err)
		}
		putPush(t, s, registration(t, "d_1"))
		putPush(t, s, registration(t, "d_2"))
		if before != nil {
			if err := before(s); err != nil {
				t.Fatal(err)
			}
		}
		return dir, s
	}
	certified := func(s *Store) error { return s.SetCertificate(makeCertificate(t, time.Now())) }
	private := func(s *Store) error { return s.SetPrivate(true, tailName) }

	for name, c := range map[string]struct {
		before func(s *Store) error
		file   string // the second file of the switch
		do     func(s *Store) ([]string, error)
	}{
		"to the certificate": {nil, certName, func(s *Store) ([]string, error) {
			return s.SwitchToCertificate(makeCertificate(t, time.Now()))
		}},
		"from the certificate": {certified, certName, (*Store).SwitchFromCertificate},
		"to private": {nil, privateName, func(s *Store) ([]string, error) {
			return s.SwitchToPrivate(tailName)
		}},
		"from private": {private, privateName, (*Store).SwitchFromPrivate},
	} {
		for _, blocked := range []string{c.file, devicesName} {
			t.Run(name+", "+blocked+" blocked", func(t *testing.T) {
				dir, s := ready(t, c.before)
				want := look(s)
				clear := block(t, dir, blocked)
				gone, err := c.do(s)
				if err == nil || errors.Is(err, ErrPhonesLost) || gone != nil {
					t.Errorf("gone %v, %v", gone, err)
				}
				same(t, "in memory", look(s), want)
				clear()
				same(t, "on disk", look(openAt(t, dir)), want)

				// And then it works.
				gone, err = c.do(s)
				if err != nil || !slices.Equal(gone, []string{"d_1", "d_2"}) {
					t.Errorf("tried again: gone %v, %v", gone, err)
				}
				if now := look(s); len(now.devices) != 0 || len(now.pushed) != 0 {
					t.Errorf("%d phones, %d registrations", len(now.devices), len(now.pushed))
				}
			})
		}
	}

	t.Run("an unusable certificate", func(t *testing.T) {
		dir, s := ready(t, nil)
		want, file := look(s), read(t, dir, devicesName)
		if gone, err := s.SwitchToCertificate(Certificate{}); !errors.Is(err, errUnusable) || gone != nil {
			t.Errorf("gone %v, %v", gone, err)
		}
		same(t, "in memory", look(s), want)
		if read(t, dir, devicesName) != file {
			t.Error("devices.json was written")
		}
	})

	// The way back is taken away too: memory then follows the disk.
	t.Run("the phones cannot be put back", func(t *testing.T) {
		dir, s := ready(t, nil)
		failed := errors.New("made to fail")
		var clear func()
		gone, err := s.withoutPhones(func() error {
			clear = block(t, dir, devicesName)
			return failed
		})
		if !errors.Is(err, ErrPhonesLost) || !errors.Is(err, failed) || !slices.Equal(gone, []string{"d_1", "d_2"}) {
			t.Errorf("gone %v, %v", gone, err)
		}
		got := look(s)
		clear()
		if len(got.devices) != 0 || len(got.pushed) != 0 {
			t.Errorf("in memory: %d phones, %d registrations", len(got.devices), len(got.pushed))
		}
		same(t, "on disk", look(openAt(t, dir)), got)
	})
}
