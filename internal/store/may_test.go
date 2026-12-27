package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// devicesJSON is a device list of the version. Each entry of may is the rest of
// one device after its fields: its "may", or nothing.
func devicesJSON(version string, may ...string) string {
	devices := make([]string, len(may))
	for i, rights := range may {
		id := "d_" + strconv.Itoa(i+1)
		devices[i] = `{"id":"` + id + `","name":"Phone","key":"a2V5","createdAt":1,"lastSeen":1` + rights + `}`
	}
	return `{"version":` + version + `,"inst":"i_1","devices":[` + strings.Join(devices, ",") + `]}`
}

// onDisk returns the version of devices.json and the rights of each device as
// they are written there.
func onDisk(t *testing.T, dir string) (version int, may [][]string) {
	t.Helper()
	var f struct {
		Version int `json:"version"`
		Devices []struct {
			May []string `json:"may"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(read(t, dir, devicesName)), &f); err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Devices {
		may = append(may, d.May)
	}
	return f.Version, may
}

// wantMay checks what each device may do, by May and by the record itself.
func wantMay(t *testing.T, s *Store, want map[string][]string) {
	t.Helper()
	devices := s.Devices()
	if len(devices) != len(want) {
		t.Fatalf("%d devices, want %d", len(devices), len(want))
	}
	for _, d := range devices {
		rights := want[d.ID]
		if got := s.May(d.ID); !slices.Equal(got, rights) {
			t.Errorf("%s: May = %v, want %v", d.ID, got, rights)
		}
		for _, right := range append(model.Rights(), "write", "") {
			if got, want := model.Allows(d.May, right), slices.Contains(rights, right); got != want {
				t.Errorf("%s: allows %q = %v, want %v", d.ID, right, got, want)
			}
		}
	}
}

func TestRule43(t *testing.T) {
	full := []string{"keys", "macros", "approve", "sessions"}

	t.Run("version 2", func(t *testing.T) {
		dir := t.TempDir()
		content := devicesJSON("2",
			``,
			`,"may":null`,
			`,"may":[]`,
			`,"may":["write",""," keys","Keys"]`,
			`,"may":["read","keys"]`,
		)
		write(t, dir, devicesName, content)
		s := open(t, dir)
		want := map[string][]string{"d_1": nil, "d_2": nil, "d_3": nil, "d_4": nil, "d_5": {"keys", "read"}}
		wantMay(t, s, want)
		if _, ok := s.DeviceKey("d_1"); !ok {
			t.Error("a phone without rights is not paired")
		}
		if read(t, dir, devicesName) != content {
			t.Error("opening changed the file")
		}

		// An unknown right of a later version survives a rewrite.
		if found, err := s.RenameDevice("d_1", "Desk phone"); !found || err != nil {
			t.Fatalf("RenameDevice: %v, %v", found, err)
		}
		version, may := onDisk(t, dir)
		written := [][]string{{}, {}, {}, {"write", "", " keys", "Keys"}, {"read", "keys"}}
		if version != 2 || !reflect.DeepEqual(may, written) {
			t.Errorf("written: version %d, may %q", version, may)
		}
		wantMay(t, open(t, dir), want)
	})

	t.Run("version 1", func(t *testing.T) {
		// Whatever a version 1 file says about rights, its phones had all.
		content := devicesJSON("1", ``, `,"may":[]`)
		want := map[string][]string{"d_1": full, "d_2": full}
		for name, next := range map[string]func(*testing.T, *Store){
			"rename": func(t *testing.T, s *Store) {
				if _, err := s.RenameDevice("d_1", "Desk phone"); err != nil {
					t.Fatal(err)
				}
			},
			"last seen": func(t *testing.T, s *Store) {
				s.written = s.now() // so that only Close writes
				s.Touch("d_1", time.Now())
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			},
		} {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				write(t, dir, devicesName, content)
				s := open(t, dir)
				wantMay(t, s, want)
				if read(t, dir, devicesName) != content {
					t.Error("opening changed the file")
				}
				next(t, s)
				version, may := onDisk(t, dir)
				if version != 2 || !reflect.DeepEqual(may, [][]string{full, full}) {
					t.Errorf("written: version %d, may %q", version, may)
				}
				wantMay(t, open(t, dir), want)
			})
		}
	})

	// An older copy refuses any version above its own, which was 1.
	t.Run("a new folder", func(t *testing.T) {
		dir := t.TempDir()
		open(t, dir)
		if version, _ := onDisk(t, dir); version != 2 {
			t.Errorf("version %d", version)
		}
	})

	t.Run("other versions", func(t *testing.T) {
		for _, version := range []string{"0", "1.5", "-1"} {
			dir := t.TempDir()
			write(t, dir, devicesName, devicesJSON(version, `,"may":["keys"]`))
			if s := open(t, dir); len(s.Devices()) != 0 || len(brokenFiles(t, dir, devicesName)) != 1 {
				t.Errorf("version %s was accepted", version)
			}
		}
	})
}

func TestSetDeviceMay(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, id := range []string{"d_1", "d_2"} {
		d := device(id)
		d.May = model.FullControl()
		if err := s.PutDevice(d); err != nil {
			t.Fatal(err)
		}
	}
	full := []string{"keys", "macros", "approve", "sessions"}

	before := read(t, dir, devicesName)
	if found, err := s.SetDeviceMay("d_3", model.FullControl()); found || err != nil {
		t.Fatalf("unknown device: %v, %v", found, err)
	}
	if got := s.May("d_3"); got != nil {
		t.Errorf("unknown device may %v", got)
	}
	if read(t, dir, devicesName) != before {
		t.Error("an unknown ID changed the file")
	}
	wantMay(t, s, map[string][]string{"d_1": full, "d_2": full})

	for _, rights := range [][]string{{"approve"}, {}, {"keys", "sessions"}} {
		given := model.List[string](slices.Clone(rights))
		if found, err := s.SetDeviceMay("d_1", given); !found || err != nil {
			t.Fatalf("SetDeviceMay(%v): %v, %v", rights, found, err)
		}
		// Neither the slice that was given nor one that was returned is the
		// store's own.
		if len(given) > 0 {
			given[0] = "macros"
		}
		for _, got := range []model.List[string]{s.May("d_1"), s.Devices()[0].May, s.Devices()[1].May} {
			if len(got) > 0 {
				got[0] = "changed"
			}
		}
		want := map[string][]string{"d_1": rights, "d_2": full}
		wantMay(t, s, want)
		wantMay(t, open(t, dir), want)
	}

	// A file that cannot be written: nothing changes, also not at Close.
	before = read(t, dir, devicesName)
	devices := s.Devices()
	file := filepath.Join(dir, devicesName)
	if err := os.Rename(file, file+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(file, "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if found, err := s.SetDeviceMay("d_1", model.FullControl()); !found || err == nil {
		t.Fatalf("unwritable file: %v, %v", found, err)
	}
	if !reflect.DeepEqual(s.Devices(), devices) {
		t.Error("memory changed")
	}
	if err := os.RemoveAll(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file+".aside", file); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, devicesName) != before {
		t.Error("the file changed")
	}
	s.written = s.now()
	s.Touch("d_2", time.UnixMilli(1))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	wantMay(t, open(t, dir), map[string][]string{"d_1": {"keys", "sessions"}, "d_2": full})
}
