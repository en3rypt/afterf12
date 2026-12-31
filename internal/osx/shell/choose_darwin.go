package shell

/*
#include "choose_darwin.h"
#include "shell_darwin.h"
*/
import "C"

import (
	"context"
	"sync"

	"deck/internal/platform"
)

// chooser hands the end of a window to the call that opened it.
var chooser struct {
	sync.Mutex
	last    uint64
	waiting map[uint64]chan string // by token
}

// openPanel and closePanel are variables so that a test shows no window.
var (
	openPanel  = func(token uint64) { C.deckShellChoose(C.uint64_t(token)) }
	closePanel = func(token uint64) { C.deckShellChooseCancel(C.uint64_t(token)) }
)

// ChooseFolder shows the system's window for choosing a folder and returns its
// path, "" if the user gave up. It waits until then or until ctx ends, which
// closes the window. Without the loop of Run nothing could show one.
//
// The window is checked by hand.
func ChooseFolder(ctx context.Context) (string, error) {
	if !loop.running.Load() {
		return "", platform.ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	chosen := make(chan string, 1)
	chooser.Lock()
	chooser.last++
	token := chooser.last
	if chooser.waiting == nil {
		chooser.waiting = map[uint64]chan string{}
	}
	chooser.waiting[token] = chosen
	chooser.Unlock()
	defer func() {
		chooser.Lock()
		delete(chooser.waiting, token)
		chooser.Unlock()
	}()

	openPanel(token)
	select {
	case path := <-chosen:
		return path, nil
	case <-ctx.Done():
		closePanel(token)
		return "", ctx.Err()
	}
}

// deckShellChose runs on the main thread, so it never blocks.
//
//export deckShellChose
func deckShellChose(token C.uint64_t, path *C.char) {
	chose(uint64(token), C.GoString(path)) // "" for NULL
}

// chose gives path to the call that waits for token. Nobody waits for a window
// that was closed because its call ended.
func chose(token uint64, path string) {
	chooser.Lock()
	defer chooser.Unlock()
	if waiting, ok := chooser.waiting[token]; ok {
		delete(chooser.waiting, token)
		waiting <- path // it has room for one
	}
}

// drain runs what is waiting for the main thread. Only the tests use it.
func drain() { C.deckShellDrain() }
