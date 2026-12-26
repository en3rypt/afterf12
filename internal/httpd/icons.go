package httpd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

const (
	iconSize   = 180
	iconIndex  = "index.json"
	iconPrefix = "/icon/"
)

// iconName is the only form of file name that is served.
var iconName = regexp.MustCompile(`^[0-9a-f]{16}\.png$`)

// Icons draws app icons once and serves them under names that follow from their
// content. It is safe for concurrent use.
type Icons struct {
	platform platform.Platform
	dir      string

	mu    sync.Mutex
	index map[string]string // "path|mtime" to hash
}

// NewIcons returns the icon cache kept in the folder dir.
func NewIcons(p platform.Platform, dir string) *Icons {
	i := &Icons{platform: p, dir: dir, index: map[string]string{}}
	// A missing or damaged index only means that icons are drawn again.
	if data, err := os.ReadFile(filepath.Join(dir, iconIndex)); err == nil {
		var index map[string]string
		if json.Unmarshal(data, &index) == nil && index != nil {
			i.index = index
		}
	}
	return i
}

// URL returns the address of an app's icon, or "" if the app is unknown or has
// no icon.
func (i *Icons) URL(appID string) string {
	path, ok := i.appPath(appID)
	if !ok {
		return ""
	}
	var modified int64
	if info, err := os.Stat(path); err == nil {
		modified = info.ModTime().UnixNano()
	}
	key := path + "|" + strconv.FormatInt(modified, 10)

	i.mu.Lock()
	defer i.mu.Unlock()
	if hash := i.index[key]; iconName.MatchString(hash + ".png") {
		if _, err := os.Stat(filepath.Join(i.dir, hash+".png")); err == nil {
			return iconPrefix + hash + ".png"
		}
	}
	png, err := i.platform.IconPNG(path, iconSize)
	if err != nil || len(png) == 0 {
		return ""
	}
	sum := sha256.Sum256(png)
	hash := hex.EncodeToString(sum[:8])
	if err := os.MkdirAll(i.dir, 0o700); err != nil {
		return ""
	}
	if err := writeFile(i.dir, hash+".png", png); err != nil {
		return ""
	}
	i.index[key] = hash
	// The index only saves work, so failing to write it is no harm.
	if data, err := json.Marshal(i.index); err == nil {
		_ = writeFile(i.dir, iconIndex, data)
	}
	return iconPrefix + hash + ".png"
}

func (i *Icons) appPath(appID string) (string, bool) {
	match := func(a platform.App) bool { return a.ID == appID && a.Path != "" }
	installed, _ := i.platform.InstalledApps()
	if n := slices.IndexFunc(installed, match); n >= 0 {
		return installed[n].Path, true
	}
	// A pinned or running app may live outside the usual folders.
	pinned, _ := i.platform.PinnedApps()
	if n := slices.IndexFunc(pinned, match); n >= 0 {
		return pinned[n].Path, true
	}
	running := i.platform.RunningApps()
	if n := slices.IndexFunc(running, match); n >= 0 {
		return running[n].Path, true
	}
	return "", false
}

// writeFile replaces the file name in dir, so that a reader never sees half of
// it.
func writeFile(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails harmlessly after the rename
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

// ServeHTTP serves GET /icon/{hash}.png.
func (i *Icons) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, iconPrefix)
	if !ok || !iconName.MatchString(name) || r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	data, err := os.ReadFile(filepath.Join(i.dir, name))
	if err != nil {
		writeError(w, model.ErrNotFound, msgNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
