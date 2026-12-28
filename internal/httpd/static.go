package httpd

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"deck/internal/brand"
)

const (
	namePlaceholder = "%NAME%"
	indexFile       = "index.html"
)

// asset is one file of a page, ready to send.
type asset struct {
	data   []byte
	zipped []byte // nil for a file that is sent as it is
	etag   string
	kind   string // Content-Type
}

// static holds the files of one server by URL path.
type static map[string]*asset

func contentType(name string) (string, bool) {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8", true
	case ".css":
		return "text/css; charset=utf-8", true
	case ".js":
		return "text/javascript; charset=utf-8", true
	case ".mp4":
		return "video/mp4", true
	case ".png":
		return "image/png", true
	}
	return "", false
}

// loadStatic reads and gzips the index of page, "phone", "admin" or "setup",
// and the files of folders, each served under /s/<folder>/. No other file is
// served.
func loadStatic(files fs.FS, page string, log *slog.Logger, folders ...string) static {
	s := static{}
	add := func(url, name string, edit func([]byte) []byte) {
		kind, known := contentType(name)
		if !known {
			return
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			log.Error("page file not read", "file", name, "err", err)
			return
		}
		if edit != nil {
			data = edit(data)
		}
		// A video is asked for in ranges and is already compressed.
		s[url] = newAsset(data, kind, path.Ext(name) != ".mp4")
	}

	add("/", page+"/"+indexFile, func(data []byte) []byte {
		return bytes.ReplaceAll(data, []byte(namePlaceholder), []byte(brand.Name))
	})
	for _, dir := range folders {
		entries, err := fs.ReadDir(files, dir)
		if err != nil {
			log.Error("page folder not read", "folder", dir, "err", err)
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || strings.HasPrefix(name, ".") || strings.EqualFold(name, indexFile) {
				continue
			}
			add("/s/"+dir+"/"+name, dir+"/"+name, nil)
		}
	}
	return s
}

// newAsset makes a file ready to send. packed is false for one that is sent as
// it is.
func newAsset(data []byte, kind string, packed bool) *asset {
	sum := sha256.Sum256(data)
	a := &asset{data: data, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, kind: kind}
	if packed {
		a.zipped = zip(data)
	}
	return a
}

func zip(data []byte) []byte {
	var out bytes.Buffer
	w, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		panic(err) // the level is a valid constant
	}
	// Writing to a buffer cannot fail.
	_, _ = w.Write(data)
	_ = w.Close()
	return out.Bytes()
}

// serve answers a request for one of the files and reports whether it was one.
func (s static) serve(w http.ResponseWriter, r *http.Request) bool {
	a := s[r.URL.Path]
	if a == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", a.kind)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", a.etag)
	if a.zipped == nil {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(a.data))
		return true
	}
	h.Set("Vary", "Accept-Encoding")
	if matchesTag(r.Header.Get("If-None-Match"), a.etag) {
		h.Del("Content-Type")
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	body := a.data
	if acceptsGzip(r) {
		body = a.zipped
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body) // the other side has gone if this fails
	}
	return true
}

func matchesTag(header, etag string) bool {
	for tag := range strings.SplitSeq(header, ",") {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/")
		if tag == etag || tag == "*" {
			return true
		}
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for coding := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(coding, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.TrimSpace(params), "q=")
		if !ok {
			return true
		}
		weight, err := strconv.ParseFloat(q, 64)
		return err == nil && weight > 0
	}
	return false
}
