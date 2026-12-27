package audio

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreAudio -framework AudioToolbox -framework Foundation
#include "audio_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
	"unsafe"

	"deck/internal/platform"
)

var (
	// ErrNoVolume means the device has no volume control.
	ErrNoVolume = platform.ErrNoVolume
	// ErrNoMic means there is no input device.
	ErrNoMic = platform.ErrNoMic

	errCoreAudio = errors.New("CoreAudio call failed")
)

// mergeWindow is how long changes are collected before fn is called once.
const mergeWindow = 100 * time.Millisecond

// side is the output or the input, as C's input argument.
type side int

const (
	output side = iota
	input
)

// property is a device property, as named in C.
type property int

const (
	volume property = C.deckAudioVolume
	mute   property = C.deckAudioMute
)

// unknownVolume is restored by unmuting when the volume before is not known.
var unknownVolume = [...]float32{output: 0.50, input: 0.75}

// hardware is the part of CoreAudio that the rules need. Tests replace it, so
// that they change nothing on the computer.
type hardware interface {
	// defaultDevice returns 0 when there is no device.
	defaultDevice(s side) uint32
	has(device uint32, s side, p property) bool
	settable(device uint32, s side, p property) bool
	get(device uint32, s side, p property) (float32, error)
	set(device uint32, s side, p property, value float32) error
}

type deviceSide struct {
	device uint32
	side   side
}

type mixer struct {
	hw hardware

	mu sync.Mutex
	// remembered holds the volume from before a mute that set the volume to 0.
	remembered map[deviceSide]float32
}

func newMixer(hw hardware) *mixer {
	return &mixer{hw: hw, remembered: map[deviceSide]float32{}}
}

var system = newMixer(coreAudio{})

// Get returns the output volume and mute, and the microphone state. An output
// without a volume control has volume 100 and no HasVolume.
func Get() (platform.Audio, error) { return system.get() }

// SetVolume sets the output volume, from 0 to 100. Above 0 it also unmutes.
func SetVolume(pct int) error { return system.setVolume(pct) }

// SetMuted mutes or unmutes the output.
func SetMuted(on bool) error { return system.setMuted(output, on) }

// SetMicMuted mutes or unmutes the microphone.
func SetMicMuted(on bool) error { return system.setMuted(input, on) }

func (m *mixer) get() (platform.Audio, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := platform.Audio{Volume: 100}
	var err error
	if d := m.hw.defaultDevice(output); d != 0 {
		if a.Volume, a.Muted, err = m.read(d, output); err != nil {
			return platform.Audio{}, err
		}
		a.HasVolume = m.canSet(d, output, volume)
	}
	if d := m.hw.defaultDevice(input); d != 0 {
		a.HasMic = true
		if _, a.MicMuted, err = m.read(d, input); err != nil {
			return platform.Audio{}, err
		}
	}
	return a, nil
}

// read returns the volume, 100 without a volume control, and whether the device
// is muted: by its mute property, or, where that cannot be set, by a volume of 0.
func (m *mixer) read(d uint32, s side) (pct int, muted bool, err error) {
	pct = 100
	if m.hw.has(d, s, volume) {
		v, err := m.hw.get(d, s, volume)
		if err != nil {
			return 0, false, err
		}
		pct = percent(v)
	}
	if m.hw.has(d, s, mute) {
		v, err := m.hw.get(d, s, mute)
		if err != nil {
			return 0, false, err
		}
		muted = v == 1
	}
	if !muted && pct == 0 && !m.canSet(d, s, mute) {
		muted = true
	}
	return pct, muted, nil
}

func (m *mixer) canSet(d uint32, s side, p property) bool {
	return m.hw.has(d, s, p) && m.hw.settable(d, s, p)
}

func (m *mixer) setVolume(pct int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pct = min(max(pct, 0), 100)
	d := m.hw.defaultDevice(output)
	if d == 0 || !m.canSet(d, output, volume) {
		return ErrNoVolume
	}
	if err := m.hw.set(d, output, volume, float32(pct)/100); err != nil {
		return err
	}
	if pct > 0 && m.canSet(d, output, mute) {
		return m.hw.set(d, output, mute, 0)
	}
	return nil
}

func (m *mixer) setMuted(s side, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.hw.defaultDevice(s)
	if d == 0 {
		if s == input {
			return ErrNoMic
		}
		return ErrNoVolume
	}
	if m.canSet(d, s, mute) {
		var v float32
		if on {
			v = 1
		}
		return m.hw.set(d, s, mute, v)
	}

	// The volume stands in for the missing mute.
	if !m.canSet(d, s, volume) {
		return ErrNoVolume
	}
	now, err := m.hw.get(d, s, volume)
	if err != nil {
		return err
	}
	silent := percent(now) == 0
	key := deviceSide{d, s}
	switch {
	case on && !silent:
		m.remembered[key] = now
		return m.hw.set(d, s, volume, 0)
	case !on && silent:
		before, ok := m.remembered[key]
		if !ok {
			before = unknownVolume[s]
		}
		return m.hw.set(d, s, volume, before)
	}
	return nil
}

// percent turns a volume of 0 to 1 into the nearest whole number of 0 to 100.
func percent(v float32) int {
	return min(max(int(math.Round(float64(v)*100)), 0), 100)
}

// coreAudio is the real hardware.
type coreAudio struct{}

func (coreAudio) defaultDevice(s side) uint32 {
	return uint32(C.deckAudioDefaultDevice(C.int(s)))
}

func (coreAudio) has(d uint32, s side, p property) bool {
	return C.deckAudioHas(C.uint32_t(d), C.int(s), C.int(p)) != 0
}

func (coreAudio) settable(d uint32, s side, p property) bool {
	return C.deckAudioSettable(C.uint32_t(d), C.int(s), C.int(p)) != 0
}

func (coreAudio) get(d uint32, s side, p property) (float32, error) {
	var v C.float
	if status := C.deckAudioGet(C.uint32_t(d), C.int(s), C.int(p), &v); status != 0 {
		return 0, fmt.Errorf("%w: status %d", errCoreAudio, int32(status))
	}
	return float32(v), nil
}

func (coreAudio) set(d uint32, s side, p property, value float32) error {
	if status := C.deckAudioSet(C.uint32_t(d), C.int(s), C.int(p), C.float(value)); status != 0 {
		return fmt.Errorf("%w: status %d", errCoreAudio, int32(status))
	}
	return nil
}

var (
	observeOnce sync.Once
	changes     = make(chan struct{}, 1)
)

// Observe calls fn when the volume, a mute state or a default device changes.
// Changes within 100 ms of each other give one call. Call it once.
func Observe(fn func()) {
	observeOnce.Do(func() {
		go merge(changes, fn)
		listen() // for as long as the program runs
	})
}

// merge calls fn once for all the changes of one window, until in is closed.
// in must have room for one value, so that a change during fn is not lost.
func merge(in <-chan struct{}, fn func()) {
	for range in {
		time.Sleep(mergeWindow)
		select {
		case <-in:
		default:
		}
		fn()
	}
}

// deckAudioChanged runs on the listener queue, so it never blocks. A full
// channel already holds a change that makes the receiver read the state again.
//
//export deckAudioChanged
func deckAudioChanged() {
	select {
	case changes <- struct{}{}:
	default:
	}
}

// listener is one set of CoreAudio property listeners. Only the tests remove
// one.
type listener struct{ p unsafe.Pointer }

func listen() listener { return listener{C.deckAudioListen()} }

func (l listener) count() int { return int(C.deckAudioListenerCount(l.p)) }

// close removes the listeners and returns how many could not be removed. The
// listener must not be used again.
func (l listener) close() int { return int(C.deckAudioUnlisten(l.p)) }
