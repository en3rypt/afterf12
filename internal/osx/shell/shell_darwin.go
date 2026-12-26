package shell

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework CoreImage -framework Foundation
#include <stdlib.h>
#include "shell_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"deck/internal/brand"
	"deck/internal/platform"
)

var (
	errNotMainThread = errors.New("Run must be called on the main thread")
	errRunTwice      = errors.New("Run may be called only once")
	errNotText       = errors.New("the text is not valid UTF-8")
	errClipboard     = errors.New("cannot write the clipboard")
	errNoText        = errors.New("no text for the QR code")
	errQR            = errors.New("cannot draw the QR code")
)

// stopAgain is how long to wait for the loop to return before asking again. A
// request made before the loop has started is lost.
const stopAgain = 100 * time.Millisecond

var loop struct {
	// The lock is held for reading by a call that may wait for the main thread.
	sync.RWMutex
	started, running atomic.Bool
}

// onMenuClick is Run's onMenu. It is set before the loop starts and read by its
// clicks, both on the main thread.
var onMenuClick func(id string)

// Run shows the menu bar item and runs the main loop until ctx ends. It must be
// called on the main thread, with the goroutine locked to it, and only once.
// ready is called in a goroutine of its own, and so is onMenu for every click.
func Run(ctx context.Context, ready func(platform.UI), onMenu func(id string)) error {
	if !onMainThread() {
		return errNotMainThread
	}
	if !loop.started.CompareAndSwap(false, true) {
		return errRunTwice
	}
	onMenuClick = onMenu
	name := C.CString(brand.Name)
	C.deckShellSetup(name)
	C.free(unsafe.Pointer(name))
	loop.running.Store(true)

	returned := make(chan struct{})
	go stopWhenDone(ctx, returned)
	go ready(ui{})
	C.deckShellRunLoop()
	close(returned)

	// Calls still waiting for this thread are let through before it leaves.
	loop.running.Store(false)
	for !loop.TryLock() {
		C.deckShellDrain()
	}
	loop.Unlock()
	C.deckShellTeardown()
	return nil
}

// stopWhenDone stops the loop when ctx ends. It ends when the loop has returned.
func stopWhenDone(ctx context.Context, returned <-chan struct{}) {
	select {
	case <-returned:
		return
	case <-ctx.Done():
	}
	for {
		C.deckShellStop()
		select {
		case <-returned:
			return
		case <-time.After(stopAgain):
		}
	}
}

func onMainThread() bool { return C.deckShellOnMainThread() != 0 }

// ui is the menu bar item. Its methods may be called from any goroutine.
type ui struct{}

func (ui) SetMenu(items []platform.MenuItem) {
	data := menuJSON(items)
	C.deckShellSetMenu(unsafe.Pointer(&data[0]), C.int(len(data)))
}

func (ui) SetAttention(on bool) { C.deckShellSetAttention(cbool(on)) }

type menuEntry struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Checked   bool   `json:"checked"`
	Disabled  bool   `json:"disabled"`
	Separator bool   `json:"separator"`
}

// menuJSON is the menu as C reads it. It is never empty.
func menuJSON(items []platform.MenuItem) []byte {
	entries := make([]menuEntry, len(items))
	for i, item := range items {
		entries[i] = menuEntry(item)
	}
	data, err := json.Marshal(entries)
	if err != nil {
		panic(err) // strings and booleans always encode
	}
	return data
}

// deckShellClicked runs on the main thread, so it never blocks.
//
//export deckShellClicked
func deckShellClicked(itemID *C.char) {
	clicked(C.GoString(itemID))
}

func clicked(id string) {
	go onMenuClick(id)
}

// reopen does what macOS does when the user opens the app again. It reports
// whether AppKit is to go on. Only the tests use it.
func reopen() bool { return C.deckShellReopen() != 0 }

// SetClipboard replaces the clipboard with text.
func SetClipboard(text string) error {
	if !utf8.ValidString(text) {
		return errNotText
	}
	ctext := C.CString(text)
	defer C.free(unsafe.Pointer(ctext))
	loop.RLock()
	defer loop.RUnlock()
	if C.deckShellSetClipboard(ctext, C.int(len(text)), cbool(loop.running.Load())) == 0 {
		return errClipboard
	}
	return nil
}

// Lock locks the screen. Where that fails it puts the display to sleep instead.
//
// Lock has no test, since a test would lock the screen. It is checked by hand.
func Lock() error {
	if C.deckShellLock() == 0 {
		return nil
	}
	if err := exec.Command("/usr/bin/pmset", "displaysleepnow").Run(); err != nil {
		return fmt.Errorf("cannot lock the screen: %w", err)
	}
	return nil
}

// lockFound reports whether the function Lock prefers is there, without calling
// it.
func lockFound() bool { return C.deckShellLockFound() != 0 }

// QRMatrix returns the QR code of text, with error correction M and no border.
// It is square, indexed [row][column], and true is dark.
func QRMatrix(text string) ([][]bool, error) {
	if text == "" {
		return nil, errNoText
	}
	ctext := C.CString(text)
	defer C.free(unsafe.Pointer(ctext))
	var width, height C.int
	p := C.deckShellQR(ctext, C.int(len(text)), &width, &height)
	if p == nil {
		return nil, errQR
	}
	defer C.free(p)
	return trim(C.GoBytes(p, width*height), int(width), int(height))
}

// trim turns a grey image into a matrix, without the all-light rows and columns
// around it.
func trim(grey []byte, width, height int) ([][]bool, error) {
	dark := func(x, y int) bool { return grey[y*width+x] < 128 }
	left, right, top, bottom := width, -1, height, -1
	for y := range height {
		for x := range width {
			if dark(x, y) {
				left, right = min(left, x), max(right, x)
				top, bottom = min(top, y), max(bottom, y)
			}
		}
	}
	if right < 0 || right-left != bottom-top {
		return nil, errQR
	}
	matrix := make([][]bool, bottom-top+1)
	for row := range matrix {
		matrix[row] = make([]bool, right-left+1)
		for column := range matrix[row] {
			matrix[row][column] = dark(left+column, top+row)
		}
	}
	return matrix, nil
}

// decodeQR reads the QR code in a grey image. Only the tests use it.
func decodeQR(grey []byte, width, height int) (string, bool) {
	var n C.int
	p := C.deckShellDecodeQR(unsafe.Pointer(&grey[0]), C.int(width), C.int(height), &n)
	if p == nil {
		return "", false
	}
	defer C.free(p)
	return C.GoStringN((*C.char)(p), n), true
}

var activityLock sync.Mutex

// KeepResponsive stops macOS from slowing the program down while on is true. It
// does not keep the computer awake.
func KeepResponsive(on bool) { keepResponsive(on) }

// keepResponsive reports whether anything changed.
func keepResponsive(on bool) bool {
	activityLock.Lock()
	defer activityLock.Unlock()
	return C.deckShellKeepResponsive(cbool(on)) != 0
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}
