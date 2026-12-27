package audio

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/platform"
)

// The tests that change the sound settings run only when asked for. All others
// either read this computer's state or use a fake device.
func changesSettings(t *testing.T) {
	t.Helper()
	if os.Getenv("DECK_UI_TESTS") != "1" {
		t.Skip("changes the sound settings; set DECK_UI_TESTS=1 to run")
	}
}

// Tests that change the computer's settings.

// keep restores the volume and mute of the default device when the test ends.
func keep(t *testing.T, s side) uint32 {
	t.Helper()
	hw := coreAudio{}
	d := hw.defaultDevice(s)
	if d == 0 {
		t.Skip("no device")
	}
	type saved struct {
		p property
		v float32
	}
	var before []saved
	// Mute comes last, in case setting the volume changes it.
	for _, p := range []property{volume, mute} {
		if !system.canSet(d, s, p) {
			continue
		}
		v, err := hw.get(d, s, p)
		if err != nil {
			t.Fatal(err)
		}
		before = append(before, saved{p, v})
	}
	t.Cleanup(func() {
		// A muted device is muted first, so that it stays silent meanwhile.
		if i := slices.IndexFunc(before, func(b saved) bool { return b.p == mute && b.v == 1 }); i >= 0 {
			if err := hw.set(d, s, mute, 1); err != nil {
				t.Errorf("restoring mute of side %d: %v", s, err)
			}
		}
		for _, b := range before {
			if err := hw.set(d, s, b.p, b.v); err != nil {
				t.Errorf("restoring property %d of side %d to %v: %v", b.p, s, b.v, err)
			}
		}
	})
	return d
}

func need(t *testing.T, d uint32, s side, p property) {
	t.Helper()
	if !(coreAudio{}).has(d, s, p) {
		t.Skipf("the device has no property %d", p)
	}
}

// wait reads the state until ok accepts it, for at most 2 s.
func wait(t *testing.T, what string, ok func(platform.Audio) bool) {
	t.Helper()
	var a platform.Audio
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var err error
		if a, err = Get(); err != nil {
			t.Fatal(err)
		}
		if ok(a) {
			return
		}
	}
	t.Fatalf("%s: state stayed %+v", what, a)
}

func TestVolumeRoundTrip(t *testing.T) {
	changesSettings(t)
	d := keep(t, output)
	need(t, d, output, volume)

	if err := SetVolume(30); err != nil {
		t.Fatal(err)
	}
	wait(t, "volume 30", func(a platform.Audio) bool { return a.Volume >= 29 && a.Volume <= 31 })

	out, err := exec.Command("/usr/bin/osascript", "-e", "output volume of (get volume settings)").Output()
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("osascript said %q: %v", out, err)
	}
	if got < 29 || got > 31 {
		t.Errorf("osascript reads volume %d, want 29 to 31", got)
	}
}

func TestMuteRoundTrip(t *testing.T) {
	changesSettings(t)
	d := keep(t, output)
	need(t, d, output, mute)

	for _, on := range []bool{true, false} {
		if err := SetMuted(on); err != nil {
			t.Fatal(err)
		}
		wait(t, "output mute "+strconv.FormatBool(on), func(a platform.Audio) bool { return a.Muted == on })
	}
}

func TestMicRoundTrip(t *testing.T) {
	changesSettings(t)
	d := keep(t, input)
	need(t, d, input, mute)

	for _, on := range []bool{true, false} {
		if err := SetMicMuted(on); err != nil {
			t.Fatal(err)
		}
		wait(t, "mic mute "+strconv.FormatBool(on), func(a platform.Audio) bool { return a.MicMuted == on })
	}
}

var (
	observeTest sync.Once
	observed    = make(chan struct{}, 1)
)

func TestObserveFires(t *testing.T) {
	changesSettings(t)
	d := keep(t, output)
	need(t, d, output, volume)
	observeTest.Do(func() {
		Observe(func() {
			select {
			case observed <- struct{}{}:
			default:
			}
		})
	})
	select {
	case <-observed:
	default:
	}

	// A small step, written directly so that a muted output stays muted.
	hw := coreAudio{}
	v, err := hw.get(d, output, volume)
	if err != nil {
		t.Fatal(err)
	}
	step := float32(0.10)
	if v > 0.5 {
		step = -step
	}
	if err := hw.set(d, output, volume, v+step); err != nil {
		t.Fatal(err)
	}
	select {
	case <-observed:
	case <-time.After(2 * time.Second):
		t.Fatal("no call within 2 s of a volume change")
	}
}

func TestClamp(t *testing.T) {
	changesSettings(t)
	d := keep(t, output)
	need(t, d, output, volume)

	// The loud value comes last, so that it lasts only until the cleanup.
	for _, c := range []struct{ in, want int }{{-20, 0}, {250, 100}} {
		if err := SetVolume(c.in); err != nil {
			t.Fatal(err)
		}
		wait(t, "volume "+strconv.Itoa(c.in), func(a platform.Audio) bool { return a.Volume == c.want })
	}
}

// Tests that only read this computer's state.

func TestGetReadsTheComputer(t *testing.T) {
	first, err := Get()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Get()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("state: %+v", first)
	if first.Volume < 0 || first.Volume > 100 {
		t.Errorf("volume %d is not 0 to 100", first.Volume)
	}
	if first != second {
		t.Errorf("two reads differ: %+v and %+v", first, second)
	}
	if has := (coreAudio{}).defaultDevice(input) != 0; first.HasMic != has {
		t.Errorf("HasMic %v, default input device %v", first.HasMic, has)
	}
}

func TestDeviceProperties(t *testing.T) {
	hw := coreAudio{}
	for _, s := range []side{output, input} {
		name := [...]string{output: "output", input: "input"}[s]
		d := hw.defaultDevice(s)
		if d == 0 {
			t.Logf("%s: no device", name)
			continue
		}
		for _, p := range []property{volume, mute} {
			what := [...]string{volume: "volume", mute: "mute"}[p]
			if !hw.has(d, s, p) {
				t.Logf("%s device %d: %s missing", name, d, what)
				if hw.settable(d, s, p) {
					t.Errorf("%s %s is missing but settable", name, what)
				}
				continue
			}
			v, err := hw.get(d, s, p)
			if err != nil {
				t.Errorf("reading %s %s: %v", name, what, err)
			}
			t.Logf("%s device %d: %s %v, settable %v", name, d, what, v, hw.settable(d, s, p))
			if v < 0 || v > 1 {
				t.Errorf("%s %s is %v, not 0 to 1", name, what, v)
			}
		}
	}
}

func TestListenerAddAndRemove(t *testing.T) {
	want := 2
	for _, s := range []side{output, input} {
		if (coreAudio{}).defaultDevice(s) != 0 {
			want += 2
		}
	}
	for range 20 {
		l := listen()
		if n := l.count(); n != want {
			t.Errorf("%d listeners, want %d", n, want)
		}
		if failed := l.close(); failed != 0 {
			t.Fatalf("%d listeners could not be removed", failed)
		}
	}
}

// Tests of the rules on a fake device.

const (
	speaker = 7
	micro   = 9
)

type key struct {
	device uint32
	side   side
	p      property
}

// fake holds the properties that exist and their values.
type fake struct {
	devices  [2]uint32
	values   map[key]float32
	readOnly map[key]bool
	writes   []key
	err      error
}

// newFake has a speaker at 40 and a microphone at 60, both with mute.
func newFake() *fake {
	return &fake{
		devices: [2]uint32{output: speaker, input: micro},
		values: map[key]float32{
			{speaker, output, volume}: 0.40,
			{speaker, output, mute}:   0,
			{micro, input, volume}:    0.60,
			{micro, input, mute}:      0,
		},
		readOnly: map[key]bool{},
	}
}

func (f *fake) defaultDevice(s side) uint32 { return f.devices[s] }

func (f *fake) has(d uint32, s side, p property) bool {
	_, ok := f.values[key{d, s, p}]
	return ok
}

func (f *fake) settable(d uint32, s side, p property) bool {
	return f.has(d, s, p) && !f.readOnly[key{d, s, p}]
}

func (f *fake) get(d uint32, s side, p property) (float32, error) {
	if !f.has(d, s, p) {
		return 0, errCoreAudio
	}
	return f.values[key{d, s, p}], f.err
}

func (f *fake) set(d uint32, s side, p property, v float32) error {
	k := key{d, s, p}
	if !f.settable(d, s, p) {
		return errCoreAudio
	}
	if f.err != nil {
		return f.err
	}
	f.values[k] = v
	f.writes = append(f.writes, k)
	return nil
}

func state(t *testing.T, m *mixer) platform.Audio {
	t.Helper()
	a, err := m.get()
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPercent(t *testing.T) {
	for _, c := range []struct {
		in   float32
		want int
	}{{0, 0}, {0.004, 0}, {0.006, 1}, {0.3, 30}, {0.375, 38}, {0.996, 100}, {1, 100}, {-1, 0}, {2, 100}} {
		if got := percent(c.in); got != c.want {
			t.Errorf("percent(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestRulesRead(t *testing.T) {
	f := newFake()
	m := newMixer(f)
	if got, want := state(t, m), (platform.Audio{Volume: 40, HasMic: true, HasVolume: true}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	// With a mute that can be set, a volume of 0 is not muted.
	f.values[key{speaker, output, volume}] = 0
	f.values[key{micro, input, volume}] = 0
	if got := state(t, m); got.Muted || got.MicMuted {
		t.Errorf("volume 0 with a settable mute reads as muted: %+v", got)
	}
	f.values[key{speaker, output, mute}] = 1
	f.values[key{micro, input, mute}] = 1
	if got := state(t, m); !got.Muted || !got.MicMuted {
		t.Errorf("mute 1 reads as unmuted: %+v", got)
	}

	// Without one, it is.
	delete(f.values, key{speaker, output, mute})
	delete(f.values, key{micro, input, mute})
	if got := state(t, m); !got.Muted || !got.MicMuted {
		t.Errorf("volume 0 without mute reads as unmuted: %+v", got)
	}

	delete(f.values, key{speaker, output, volume})
	delete(f.values, key{micro, input, volume})
	if got, want := state(t, m), (platform.Audio{Volume: 100, HasMic: true}); got != want {
		t.Errorf("no controls: got %+v, want %+v", got, want)
	}

	f.devices = [2]uint32{}
	if got, want := state(t, m), (platform.Audio{Volume: 100}); got != want {
		t.Errorf("no devices: got %+v, want %+v", got, want)
	}
}

// HasVolume says that there is an output whose volume can be set.
func TestRulesHasVolume(t *testing.T) {
	vol := key{speaker, output, volume}
	for _, c := range []struct {
		name   string
		change func(*fake)
		want   bool
	}{
		{"a device with a control", func(*fake) {}, true},
		{"muted", func(f *fake) { f.values[key{speaker, output, mute}] = 1 }, true},
		{"volume 0", func(f *fake) { f.values[vol] = 0 }, true},
		{"no mute", func(f *fake) { delete(f.values, key{speaker, output, mute}) }, true},
		{"no device", func(f *fake) { f.devices[output] = 0 }, false},
		{"no control", func(f *fake) { delete(f.values, vol) }, false},
		{"a control that cannot be set", func(f *fake) { f.readOnly[vol] = true }, false},
	} {
		f := newFake()
		c.change(f)
		if got := state(t, newMixer(f)); got.HasVolume != c.want {
			t.Errorf("%s: HasVolume %v, want %v (%+v)", c.name, got.HasVolume, c.want, got)
		}
		if len(f.writes) != 0 {
			t.Errorf("%s: reading wrote %v", c.name, f.writes)
		}
	}
}

func TestRulesSetVolume(t *testing.T) {
	f := newFake()
	m := newMixer(f)
	for _, c := range []struct{ in, want int }{{30, 30}, {-20, 0}, {250, 100}} {
		must(t, m.setVolume(c.in))
		if got := state(t, m).Volume; got != c.want {
			t.Errorf("setVolume(%d) gives %d, want %d", c.in, got, c.want)
		}
	}

	f.values[key{speaker, output, mute}] = 1
	must(t, m.setVolume(0))
	if !state(t, m).Muted {
		t.Error("volume 0 unmuted")
	}
	must(t, m.setVolume(1))
	if state(t, m).Muted {
		t.Error("volume 1 did not unmute")
	}

	// A mute that cannot be set is left alone.
	f.readOnly[key{speaker, output, mute}] = true
	must(t, m.setVolume(20))

	f.readOnly[key{speaker, output, volume}] = true
	if err := m.setVolume(20); !errors.Is(err, platform.ErrNoVolume) {
		t.Errorf("read-only volume: %v", err)
	}
	delete(f.values, key{speaker, output, volume})
	if err := m.setVolume(20); !errors.Is(err, ErrNoVolume) {
		t.Errorf("no volume: %v", err)
	}
	f.devices[output] = 0
	if err := m.setVolume(20); !errors.Is(err, ErrNoVolume) {
		t.Errorf("no device: %v", err)
	}
}

func TestRulesMuteProperty(t *testing.T) {
	f := newFake()
	m := newMixer(f)
	for _, s := range []side{output, input} {
		d := f.devices[s]
		for _, on := range []bool{true, false} {
			f.writes = nil
			must(t, m.setMuted(s, on))
			if want := []key{{d, s, mute}}; !slices.Equal(f.writes, want) {
				t.Errorf("side %d on %v wrote %v, want %v", s, on, f.writes, want)
			}
			if got := f.values[key{d, s, mute}] == 1; got != on {
				t.Errorf("side %d mute is %v, want %v", s, got, on)
			}
		}
	}
}

func TestRulesMuteByVolume(t *testing.T) {
	cases := []struct {
		name    string
		side    side
		device  uint32
		before  float32
		unknown float32
	}{
		{"output", output, speaker, 0.40, 0.50},
		{"input", input, micro, 0.60, 0.75},
	}
	for _, c := range cases {
		for _, how := range []string{"missing", "read-only"} {
			t.Run(c.name+" mute "+how, func(t *testing.T) {
				f := newFake()
				m := newMixer(f)
				vol := key{c.device, c.side, volume}
				if how == "missing" {
					delete(f.values, key{c.device, c.side, mute})
				} else {
					f.readOnly[key{c.device, c.side, mute}] = true
				}
				muted := func() bool {
					a := state(t, m)
					return [...]bool{output: a.Muted, input: a.MicMuted}[c.side]
				}

				// Unmuting what is not muted keeps the volume.
				must(t, m.setMuted(c.side, false))
				if f.values[vol] != c.before {
					t.Fatalf("volume changed to %v", f.values[vol])
				}
				// Muting twice keeps the first volume.
				must(t, m.setMuted(c.side, true))
				must(t, m.setMuted(c.side, true))
				if f.values[vol] != 0 || !muted() {
					t.Fatalf("not muted: volume %v", f.values[vol])
				}
				must(t, m.setMuted(c.side, false))
				if f.values[vol] != c.before || muted() {
					t.Fatalf("volume %v, want %v", f.values[vol], c.before)
				}

				// Another device has nothing remembered.
				other := key{c.device + 100, c.side, volume}
				f.devices[c.side] = other.device
				f.values[other] = 0
				must(t, m.setMuted(c.side, false))
				if f.values[other] != c.unknown {
					t.Errorf("unknown volume restored as %v, want %v", f.values[other], c.unknown)
				}
			})
		}
	}
}

func TestRulesMuteErrors(t *testing.T) {
	f := newFake()
	m := newMixer(f)
	f.devices = [2]uint32{}
	for _, on := range []bool{true, false} {
		if err := m.setMuted(output, on); !errors.Is(err, platform.ErrNoVolume) {
			t.Errorf("no output device: %v", err)
		}
		if err := m.setMuted(input, on); !errors.Is(err, platform.ErrNoMic) {
			t.Errorf("no input device: %v", err)
		}
	}

	f = newFake()
	m = newMixer(f)
	clear(f.values)
	for _, s := range []side{output, input} {
		if err := m.setMuted(s, true); !errors.Is(err, ErrNoVolume) {
			t.Errorf("side %d without controls: %v", s, err)
		}
	}
}

func TestRulesPassOnFailures(t *testing.T) {
	broken := errors.New("broken")
	f := newFake()
	m := newMixer(f)
	f.err = broken
	if a, err := m.get(); !errors.Is(err, broken) || a != (platform.Audio{}) {
		t.Errorf("get: %+v, %v", a, err)
	}
	if err := m.setVolume(10); !errors.Is(err, broken) {
		t.Errorf("setVolume: %v", err)
	}
	if err := m.setMuted(input, true); !errors.Is(err, broken) {
		t.Errorf("setMuted: %v", err)
	}
}

func TestMergeChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := make(chan struct{}, 1)
		var calls atomic.Int32
		go merge(in, func() { calls.Add(1) })
		change := func() {
			select {
			case in <- struct{}{}:
			default:
			}
		}
		settle := func(want int32) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if n := calls.Load(); n != want {
				t.Fatalf("%d calls, want %d", n, want)
			}
		}

		for range 5 {
			change()
			time.Sleep(10 * time.Millisecond)
			synctest.Wait()
		}
		if calls.Load() != 0 {
			t.Fatal("called before the window ended")
		}
		settle(1)
		change()
		settle(2)
		close(in)
	})
}
