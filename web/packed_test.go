//go:build packed

package web

import (
	"bytes"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

// The released program holds the page files of the disk, under their names and
// byte for byte.
func TestPacked(t *testing.T) {
	names := func(entries []fs.DirEntry) []string {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	for _, dir := range []string{"shared", "phone", "extra", "admin", "setup"} {
		disk, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		// Hidden files, such as the Finder's, are in no program.
		disk = slices.DeleteFunc(disk, func(e fs.DirEntry) bool { return strings.HasPrefix(e.Name(), ".") })
		held, err := fs.ReadDir(FS, dir)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := names(held), names(disk); !slices.Equal(got, want) {
			t.Errorf("%s holds %v, on the disk are %v", dir, got, want)
		}
		for _, e := range disk {
			name := dir + "/" + e.Name()
			want, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			got, err := fs.ReadFile(FS, name)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s: %d bytes, not the %d of the disk", name, len(got), len(want))
			}
		}
	}
	if _, err := fs.ReadFile(FS, "shared/nothing.js"); err == nil {
		t.Error("an unknown name gives no error")
	}
}
