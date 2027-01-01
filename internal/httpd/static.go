package httpd

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/brand"
)

const (
	namePlaceholder = "%NAME%"
	// pagePlaceholder is where an index carries the mark of the files it was
	// served with.
	pagePlaceholder = "%PAGE%"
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
// and the files of from, each served under /s/: every file of a folder, or the
// one file that is named. No other file is served. The comments of stylesheets
// and scripts are not sent.
func loadStatic(files fs.FS, page string, log *slog.Logger, from ...string) static {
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
		data = withoutComments(name, data)
		if edit != nil {
			data = edit(data)
		}
		// A video is asked for in ranges and is already compressed.
		s[url] = newAsset(data, kind, path.Ext(name) != ".mp4")
	}

	for _, dir := range from {
		if path.Ext(dir) != "" {
			add("/s/"+dir, dir, nil)
			continue
		}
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
	// Last, as it carries the mark of the others.
	mark := s.mark()
	add("/", page+"/"+indexFile, func(data []byte) []byte {
		data = bytes.ReplaceAll(data, []byte(namePlaceholder), []byte(brand.Name))
		return bytes.ReplaceAll(data, []byte(pagePlaceholder), []byte(mark))
	})
	return s
}

// mark tells one set of page files from another: it changes with any byte that
// is sent under /s/, and with a file that comes or goes.
func (s static) mark() string {
	sum := sha256.New()
	for _, url := range slices.Sorted(maps.Keys(s)) {
		if strings.HasPrefix(url, "/s/") {
			fmt.Fprintf(sum, "%s %s\n", url, s[url].etag)
		}
	}
	return hex.EncodeToString(sum.Sum(nil)[:8])
}

// withoutComments returns a stylesheet without what stands between /* and */,
// and a script without the lines that begin with //. The ends of the lines stay,
// so that a line has the same number as in the source. Nothing else is touched,
// and any other file is returned as it is.
//
// It knows nothing of the languages: web's TestNoFalseComments sees to it that
// no file has one of these marks where it is not a comment.
func withoutComments(name string, data []byte) []byte {
	switch path.Ext(name) {
	case ".js":
		var out []byte
		for line := range bytes.Lines(data) {
			if bytes.HasPrefix(bytes.TrimLeft(line, " \t"), []byte("//")) {
				line = line[len(bytes.TrimRight(line, "\r\n")):]
			}
			out = append(out, line...)
		}
		return out
	case ".css":
		var out []byte
		for {
			before, rest, found := bytes.Cut(data, []byte("/*"))
			out = append(out, before...)
			if !found {
				return out
			}
			comment, after, closed := bytes.Cut(rest, []byte("*/"))
			out = append(out, bytes.Repeat([]byte("\n"), bytes.Count(comment, []byte("\n")))...)
			if !closed {
				return out
			}
			data = after
		}
	}
	return data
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
