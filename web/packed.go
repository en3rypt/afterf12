//go:build packed

package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"path"
	"strings"
)

// The files of FS as "make pack" writes them: each one packed by gzip, with .gz
// added to its name. Only the released program is built this way.
//
//go:embed packed
var packed embed.FS

const packedDir = "packed"

// FS holds the same files as in a build without the tag, under the same names.
// Use fs.ReadFile and fs.ReadDir: a file can't be opened.
var FS = unpacked{}

type unpacked struct{}

func (unpacked) Open(name string) (fs.File, error) {
	return packed.Open(path.Join(packedDir, name))
}

func (unpacked) ReadFile(name string) ([]byte, error) {
	data, err := packed.ReadFile(path.Join(packedDir, name+".gz"))
	if err != nil {
		return nil, err
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func (unpacked) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := packed.ReadDir(path.Join(packedDir, name))
	for i, e := range entries {
		entries[i] = entry{e}
	}
	return entries, err
}

// entry is a file under its own name.
type entry struct{ fs.DirEntry }

func (e entry) Name() string { return strings.TrimSuffix(e.DirEntry.Name(), ".gz") }
