package apps

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework SystemConfiguration
#include <stdlib.h>
#include "apps_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/cgo"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"deck/internal/platform"
)

// ErrNotFound means there is no such app, or no file to draw an icon of.
var ErrNotFound = platform.ErrAppNotFound

var (
	errNoOwner     = errors.New("no owner app")
	errIconSize    = errors.New("icon size must be 16 to 512 pixels")
	errIcon        = errors.New("cannot draw the icon")
	errNotAddress  = errors.New("Not a valid address")
	errOpenTimeout = errors.New("Timed out opening the app")
)

const (
	finderPath  = "/System/Library/CoreServices/Finder.app"
	cacheFor    = time.Minute
	openTimeout = 10 * time.Second
	maxParents  = 20
	maxEnvValue = 1024
)

var installedCache struct {
	sync.Mutex
	at   time.Time
	list []platform.App
}

// Installed returns the apps of the Applications folders and Finder, sorted by
// name. The list is kept for a minute.
func Installed() ([]platform.App, error) {
	installedCache.Lock()
	defer installedCache.Unlock()
	if installedCache.list != nil && time.Since(installedCache.at) < cacheFor {
		return slices.Clone(installedCache.list), nil
	}

	roots := []string{"/Applications", "/System/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	paths, err := bundlePaths(roots)
	if err != nil {
		return nil, err
	}

	var list []platform.App
	seen := map[string]bool{}
	for _, path := range append(paths, finderPath) {
		if app, ok := readBundle(path, true); ok && !seen[app.ID] {
			seen[app.ID] = true
			list = append(list, app)
		}
	}
	sortByName(list)
	installedCache.list, installedCache.at = list, time.Now()
	return slices.Clone(list), nil
}

// bundlePaths lists the .app folders in each root and one folder deeper, never
// inside a bundle. Hidden entries and roots that do not exist are skipped.
func bundlePaths(roots []string) ([]string, error) {
	var out []string
	for _, root := range roots {
		apps, folders, err := scanFolder(root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, apps...)
		for _, folder := range folders {
			// A folder we may not read, or a link to a file, holds nothing.
			apps, _, err := scanFolder(folder)
			if err == nil {
				out = append(out, apps...)
			}
		}
	}
	return out, nil
}

// scanFolder splits the entries of dir into bundles and other folders.
func scanFolder(dir string) (apps, folders []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, "."):
		case strings.HasSuffix(name, ".app"):
			apps = append(apps, filepath.Join(dir, name))
		case e.IsDir() || e.Type()&fs.ModeSymlink != 0:
			folders = append(folders, filepath.Join(dir, name))
		}
	}
	return apps, folders, nil
}

// Pinned returns the apps kept in the Dock, in the Dock's order.
func Pinned() ([]platform.App, error) {
	var n C.int
	p := C.deckAppsDock(&n)
	var paths []string
	if err := json.Unmarshal(take(p, n), &paths); err != nil {
		return nil, err
	}
	var list []platform.App
	for _, path := range paths {
		if app, ok := readBundle(path, false); ok {
			list = append(list, app)
		}
	}
	return list, nil
}

// Running returns the apps that have a Dock icon now, sorted by name.
func Running() []platform.App {
	var n C.int
	p := C.deckAppsRunning(&n)
	var list []platform.App
	if !decode(take(p, n), &list) {
		return nil
	}
	sortByName(list)
	return list
}

// Front returns the frontmost app, if it has a bundle identifier.
func Front() (platform.App, bool) {
	var n C.int
	p := C.deckAppsFront(&n)
	var app platform.App
	ok := decode(take(p, n), &app)
	return app, ok
}

// IconPNG draws the icon of the file at path as a PNG of px by px pixels, with
// px from 16 to 512.
func IconPNG(path string, px int) ([]byte, error) {
	if px < 16 || px > 512 {
		return nil, errIconSize
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var n C.int
	p := C.deckAppsIcon(cpath, C.int(px), &n)
	data := take(p, n)
	if data == nil {
		return nil, errIcon
	}
	return data, nil
}

// Open starts the app with the bundle identifier id, or brings it forward.
func Open(ctx context.Context, id string) error {
	if strings.ContainsRune(id, 0) {
		return ErrNotFound
	}
	cid := C.CString(id)
	defer C.free(unsafe.Pointer(cid))
	return open(ctx, nil, func(handle C.uintptr_t) C.int {
		return C.deckAppsOpen(cid, handle)
	})
}

// OpenPath opens the file or folder at path with the app appID, or with the
// default app when appID is empty.
func OpenPath(ctx context.Context, path, appID string) error {
	if _, err := os.Stat(path); err != nil {
		return platform.ErrFileNotFound
	}
	if strings.ContainsRune(appID, 0) {
		return ErrNotFound
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	cid := C.CString(appID)
	defer C.free(unsafe.Pointer(cid))
	return open(ctx, platform.ErrFileNotFound, func(handle C.uintptr_t) C.int {
		return C.deckAppsOpenPath(cpath, cid, handle)
	})
}

// OpenURL opens url with the app registered for it.
func OpenURL(ctx context.Context, url string) error {
	if strings.ContainsRune(url, 0) {
		return errNotAddress
	}
	curl := C.CString(url)
	defer C.free(unsafe.Pointer(curl))
	return open(ctx, errNotAddress, func(handle C.uintptr_t) C.int {
		return C.deckAppsOpenURL(curl, handle)
	})
}

// open runs one of the C open functions and waits for its completion block.
// badItem is the error for an item that C could not use.
func open(ctx context.Context, badItem error, start func(C.uintptr_t) C.int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	handle := cgo.NewHandle(done)
	// Once started, the handle belongs to deckAppsOpenDone, which deletes it
	// even when nobody waits any longer.
	switch start(C.uintptr_t(handle)) {
	case C.deckOpenStarted:
	case C.deckOpenNoApp:
		handle.Delete()
		return ErrNotFound
	default:
		handle.Delete()
		return badItem
	}
	timeout := time.NewTimer(openTimeout)
	defer timeout.Stop()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timeout.C:
		return errOpenTimeout
	}
}

//export deckAppsOpenDone
func deckAppsOpenDone(handle C.uintptr_t, message *C.char) {
	h := cgo.Handle(handle)
	done := h.Value().(chan error)
	h.Delete()
	var err error
	if message != nil {
		err = errors.New(C.GoString(message))
	}
	done <- err
}

// ProcessEnv returns the environment variable name of the running process pid
// of this user, at most maxEnvValue bytes of it. ok is false if the process, the
// variable or the right to read it is missing. Nothing else of the process's
// environment leaves C, and nothing is logged.
func ProcessEnv(pid int, name string) (string, bool) {
	if pid <= 0 || pid > math.MaxInt32 || name == "" || strings.ContainsAny(name, "=\x00") {
		return "", false
	}
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	var value [maxEnvValue]byte
	n := C.deckAppsProcessEnv(C.int(pid), cname, (*C.char)(unsafe.Pointer(&value[0])), maxEnvValue)
	if n < 0 {
		return "", false
	}
	return string(value[:n]), true
}

// Owner returns the app that the process pid runs in, and whether that app
// should also be asked to open cwd.
func Owner(pid int, cwd string) (platform.App, bool, error) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,ppid=,command=").Output()
	if err != nil {
		return platform.App{}, false, err
	}
	path, openCwd, ok := ownerFrom(string(out), pid, cwd)
	if !ok {
		return platform.App{}, false, errNoOwner
	}
	app, ok := readBundle(path, false)
	if !ok {
		return platform.App{}, false, errNoOwner
	}
	return app, openCwd, nil
}

type process struct {
	parent  int
	command string
}

// ownerFrom finds, in the output of ps, the outermost app among the ancestors
// of pid. openCwd is true when one of them is an extension host whose title
// names the folder of cwd.
func ownerFrom(psOutput string, pid int, cwd string) (appPath string, openCwd bool, ok bool) {
	processes := map[int]process{}
	for line := range strings.Lines(psOutput) {
		first, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		second, command, _ := strings.Cut(strings.TrimLeft(rest, " "), " ")
		id, err1 := strconv.Atoi(first)
		parent, err2 := strconv.Atoi(second)
		if err1 == nil && err2 == nil {
			processes[id] = process{parent, strings.TrimLeft(command, " ")}
		}
	}

	self, found := processes[pid]
	if !found {
		return "", false, false
	}
	folder := filepath.Base(cwd)
	if folder == "." || folder == "/" {
		folder = ""
	}
	// The limit also ends a loop of parents.
	next := self.parent
	for range maxParents {
		p, found := processes[next]
		if !found {
			break
		}
		if strings.Contains(p.command, ".app/Contents/MacOS/") {
			appPath = p.command[:strings.Index(p.command, ".app/")+len(".app")]
		}
		if folder != "" && strings.Contains(p.command, "extension-host") && strings.Contains(p.command, folder) {
			openCwd = true
		}
		next = p.parent
	}
	if appPath == "" {
		return "", false, false
	}
	return appPath, openCwd, true
}

// Hostname returns this computer's "name.local", or "".
func Hostname() string {
	var n C.int
	p := C.deckAppsHostName(&n)
	name := take(p, n)
	if len(name) == 0 {
		return ""
	}
	return strings.ToLower(string(name)) + ".local"
}

var (
	observeOnce sync.Once
	events      = make(chan platform.EventKind, 64)
)

// Observe calls fn when apps start or stop, the front app changes or the
// computer wakes. Call it once. Events arrive only while the main run loop
// runs.
func Observe(fn func(platform.EventKind)) {
	observeOnce.Do(func() {
		go func() {
			for kind := range events {
				fn(kind)
			}
		}()
		C.deckAppsObserve()
	})
}

// deckAppsEvent runs on the main thread, so it never blocks. A full channel
// already holds events that make the receiver read the state again.
//
//export deckAppsEvent
func deckAppsEvent(kind C.int) {
	var k platform.EventKind
	switch kind {
	case C.deckAppsChanged:
		k = platform.AppsChanged
	case C.deckFrontChanged:
		k = platform.FrontChanged
	case C.deckWoke:
		k = platform.Woke
	default:
		return
	}
	select {
	case events <- k:
	default:
	}
}

// pumpRunLoop runs the calling thread's run loop. The tests need it on the main
// thread, because macOS updates the front and running apps only from there.
func pumpRunLoop(d time.Duration) {
	C.deckAppsPumpRunLoop(C.double(d.Seconds()))
}

// readBundle reads the app at path. It reports false when there is no bundle
// with an identifier there, or the app is skipped as background only.
func readBundle(path string, skipBackground bool) (platform.App, bool) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var skip C.int
	if skipBackground {
		skip = 1
	}
	var n C.int
	p := C.deckAppsBundle(cpath, skip, &n)
	var app platform.App
	ok := decode(take(p, n), &app)
	return app, ok
}

// take copies a buffer from C and frees it.
func take(p unsafe.Pointer, n C.int) []byte {
	if p == nil {
		return nil
	}
	defer C.free(p)
	return C.GoBytes(p, n)
}

func decode(data []byte, v any) bool {
	return data != nil && json.Unmarshal(data, v) == nil
}

func sortByName(list []platform.App) {
	slices.SortStableFunc(list, func(a, b platform.App) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}
