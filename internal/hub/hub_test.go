package hub

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

func subscribe(t *testing.T, h *Hub, device string) *Sub {
	t.Helper()
	s, err := h.Subscribe(device)
	if err != nil {
		t.Fatalf("Subscribe(%q): %v", device, err)
	}
	return s
}

// next reads one event, checks its name and decodes it. Inside a synctest
// bubble the second is not real time.
func next[T any](t *testing.T, s *Sub, want string) T {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	event, data, err := s.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v, want %s", err, want)
	}
	if event != want {
		t.Fatalf("event = %s, want %s", event, want)
	}
	var v T
	if err := model.DecodeStrict(bytes.NewReader(data), &v); err != nil {
		t.Fatalf("%s: %v", event, err)
	}
	return v
}

func layout(t *testing.T, s *Sub) model.Layout { return next[model.Layout](t, s, model.EvLayout) }
func state(t *testing.T, s *Sub) model.State   { return next[model.State](t, s, model.EvState) }
func approvals(t *testing.T, s *Sub) model.Approvals {
	return next[model.Approvals](t, s, model.EvApprovals)
}

func widgetsOf(t *testing.T, s *Sub) model.Widgets {
	return next[model.Widgets](t, s, model.EvWidgets)
}

func drain(t *testing.T, s *Sub) {
	t.Helper()
	layout(t, s)
	state(t, s)
	approvals(t, s)
	widgetsOf(t, s)
}

// quiet checks that the stream has nothing to send for d.
func quiet(t *testing.T, s *Sub, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	event, data, err := s.Next(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Next = %q %s %v, want nothing", event, data, err)
	}
}

func closedStream(t *testing.T, s *Sub) {
	t.Helper()
	if _, _, err := s.Next(t.Context()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Next: %v, want ErrClosed", err)
	}
}

func volume(h *Hub, v int) {
	h.Update(func(s *model.State) { s.Audio.Volume = v })
}

func oneProfile(name string) model.Layout {
	return model.Layout{Profiles: model.List[model.ProfileView]{{ID: "main", Name: name}}}
}

func TestInitialOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		if l := layout(t, s); l.Rev != 1 {
			t.Errorf("layout rev = %d, want 1", l.Rev)
		}
		if st := state(t, s); st.Rev != 1 {
			t.Errorf("state rev = %d, want 1", st.Rev)
		}
		if a := approvals(t, s); a.Rev != 1 {
			t.Errorf("approvals rev = %d, want 1", a.Rev)
		}
		if w := widgetsOf(t, s); w.Rev != 1 || w.Items == nil || len(w.Items) != 0 {
			t.Errorf("widgets = %+v", w)
		}
		quiet(t, s, time.Second)

		// Changes made in the other order are still sent in the fixed order.
		h.SetApprovals([]model.Approval{{ID: "a_1"}})
		volume(h, 5)
		time.Sleep(stateDelay)
		synctest.Wait()
		h.SetLayout(oneProfile("Main"))
		layout(t, s)
		state(t, s)
		approvals(t, s)
		quiet(t, s, time.Second)

		// A new stream gets what is current.
		late := subscribe(t, h, "d2")
		if l := layout(t, late); l.Rev != 2 || len(l.Profiles) != 1 {
			t.Errorf("layout = %+v", l)
		}
		if st := state(t, late); st.Rev != 2 || st.Audio.Volume != 5 {
			t.Errorf("state = %+v", st)
		}
		if a := approvals(t, late); a.Rev != 2 || len(a.Items) != 1 {
			t.Errorf("approvals = %+v", a)
		}
	})
}

func TestCoalesce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		drain(t, s)

		start := time.Now()
		for i := 1; i <= 100; i++ {
			volume(h, i)
		}
		if got := h.State().Audio.Volume; got != 100 {
			t.Fatalf("State().Audio.Volume = %d before the send, want 100", got)
		}
		quiet(t, s, 40*time.Millisecond)
		// A later change joins the pending send and does not put it off.
		h.Update(func(st *model.State) { st.Front = "com.apple.Notes" })

		st := state(t, s)
		if d := time.Since(start); d != stateDelay {
			t.Errorf("sent after %v, want %v", d, stateDelay)
		}
		if st.Rev != 2 || st.Audio.Volume != 100 || st.Front != "com.apple.Notes" {
			t.Errorf("state = %+v", st)
		}
		quiet(t, s, time.Second)

		volume(h, 7)
		if st := state(t, s); st.Rev != 3 || st.Audio.Volume != 7 {
			t.Errorf("second send = %+v", st)
		}
	})
}

func TestUnchangedSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		drain(t, s)

		h.Update(func(*model.State) {})
		h.Update(func(st *model.State) { st.Rev = 99 })
		h.Update(func(st *model.State) { st.Running = model.List[string]{} })
		volume(h, 10)
		volume(h, 0)
		h.SetLayout(model.Layout{Rev: 42})
		h.SetApprovals(nil)
		h.SetApprovals([]model.Approval{})
		quiet(t, s, time.Second)
		if rev := h.State().Rev; rev != 1 {
			t.Errorf("state rev = %d, want 1", rev)
		}

		h.SetLayout(oneProfile("Main"))
		h.SetApprovals([]model.Approval{{ID: "a_1"}})
		volume(h, 10)
		if l := layout(t, s); l.Rev != 2 {
			t.Errorf("layout rev = %d, want 2", l.Rev)
		}
		// The approvals do not wait for the state.
		if a := approvals(t, s); a.Rev != 2 {
			t.Errorf("approvals rev = %d, want 2", a.Rev)
		}
		if st := state(t, s); st.Rev != 2 {
			t.Errorf("state rev = %d, want 2", st.Rev)
		}

		same := oneProfile("Main")
		same.Rev = 7
		h.SetLayout(same)
		h.SetApprovals([]model.Approval{{ID: "a_1"}})
		volume(h, 10)
		quiet(t, s, time.Second)
	})
}

func TestSlowClientLatestOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		slow := subscribe(t, h, "slow")
		fast := subscribe(t, h, "fast")
		drain(t, fast)

		start := time.Now()
		const rounds = 100
		for i := 1; i <= rounds; i++ {
			h.SetLayout(oneProfile(fmt.Sprint(i)))
			h.SetApprovals([]model.Approval{{ID: fmt.Sprintf("a_%d", i)}})
			volume(h, i)
			time.Sleep(stateDelay)
			synctest.Wait()
			layout(t, fast)
			state(t, fast)
			approvals(t, fast)
		}
		if d := time.Since(start); d != rounds*stateDelay {
			t.Errorf("publishing took %v: the slow stream blocked it", d)
		}

		if l := layout(t, slow); l.Rev != rounds+1 || l.Profiles[0].Name != "100" {
			t.Errorf("layout = %+v", l)
		}
		if st := state(t, slow); st.Rev != rounds+1 || st.Audio.Volume != rounds {
			t.Errorf("state = %+v", st)
		}
		if a := approvals(t, slow); a.Rev != rounds+1 || a.Items[0].ID != "a_100" {
			t.Errorf("approvals = %+v", a)
		}
		widgetsOf(t, slow) // what it had not read since it began
		quiet(t, slow, time.Second)
	})
}

func TestFourthReplacesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		var counts []int
		h.OnPhones(func(n int) { counts = append(counts, n) })
		first := subscribe(t, h, "d1")
		second := subscribe(t, h, "d1")
		third := subscribe(t, h, "d1")
		drain(t, first)

		waiting := make(chan error)
		go func() {
			_, _, err := first.Next(t.Context())
			waiting <- err
		}()
		synctest.Wait()

		fourth := subscribe(t, h, "d1")
		if err := <-waiting; !errors.Is(err, ErrClosed) {
			t.Errorf("waiting Next: %v, want ErrClosed", err)
		}
		closedStream(t, first)
		for _, s := range []*Sub{second, third, fourth} {
			drain(t, s)
		}
		if n := h.Phones(); n != 3 {
			t.Errorf("Phones = %d, want 3", n)
		}
		if want := []int{1, 2, 3}; !slices.Equal(counts, want) {
			t.Errorf("counts = %v, want %v", counts, want)
		}
		first.Close()
		if n := h.Phones(); n != 3 {
			t.Errorf("Phones = %d after closing the replaced stream, want 3", n)
		}
	})
}

func TestFull(t *testing.T) {
	h := New()
	defer h.Close()
	var subs []*Sub
	for _, device := range []string{"d1", "d1", "d1", "d2", "d2", "d2", "d3", "d3"} {
		subs = append(subs, subscribe(t, h, device))
	}
	for _, device := range []string{"d3", "d4"} {
		if s, err := h.Subscribe(device); s != nil || !errors.Is(err, ErrFull) {
			t.Errorf("Subscribe(%q) = %v, %v, want ErrFull", device, s, err)
		}
	}
	if h.Online("d4") || h.Phones() != 8 {
		t.Errorf("a refused stream was kept: %d phones", h.Phones())
	}

	// A device at its own limit still reconnects when the hub is full.
	subscribe(t, h, "d1")
	closedStream(t, subs[0])
	if n := h.Phones(); n != 8 {
		t.Errorf("Phones = %d, want 8", n)
	}

	subs[7].Close()
	subscribe(t, h, "d4")
}

func TestKick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		a := subscribe(t, h, "d1")
		b := subscribe(t, h, "d1")
		c := subscribe(t, h, "d2")
		drain(t, a)

		waiting := make(chan error)
		go func() {
			_, _, err := a.Next(t.Context())
			waiting <- err
		}()
		synctest.Wait()

		h.Kick("nobody")
		h.Kick("d1")
		if err := <-waiting; !errors.Is(err, ErrClosed) {
			t.Errorf("waiting Next: %v, want ErrClosed", err)
		}
		// Unread events are not delivered after a kick.
		closedStream(t, b)
		if h.Online("d1") || !h.Online("d2") || h.Phones() != 1 {
			t.Errorf("online d1=%v d2=%v, phones %d", h.Online("d1"), h.Online("d2"), h.Phones())
		}
		drain(t, c)

		c.Close()
		c.Close()
		closedStream(t, c)

		d := subscribe(t, h, "d1")
		volume(h, 1)
		h.Close()
		h.Close()
		closedStream(t, d)
		if s, err := h.Subscribe("d1"); s != nil || !errors.Is(err, ErrClosed) {
			t.Errorf("Subscribe after Close = %v, %v, want ErrClosed", s, err)
		}
		volume(h, 2)
		h.SetLayout(oneProfile("Main"))
		h.SetApprovals(nil)
		if h.Phones() != 0 || h.State().Audio.Volume != 2 {
			t.Errorf("phones %d, volume %d", h.Phones(), h.State().Audio.Volume)
		}
	})
}

func TestPhonesCallback(t *testing.T) {
	h := New()
	var counts []int
	var extra *Sub
	depth := 0
	h.OnPhones(func(n int) {
		depth++
		defer func() { depth-- }()
		if depth > 1 {
			t.Error("callback ran inside itself")
		}
		if got := h.Phones(); got != n {
			t.Errorf("Phones = %d in the callback for %d", got, n)
		}
		counts = append(counts, n)
		// The callback may change the count; that is reported afterwards.
		if extra != nil {
			s := extra
			extra = nil
			s.Close()
		}
	})

	a := subscribe(t, h, "d1")
	b := subscribe(t, h, "d2")
	a.Close()
	a.Close()
	h.Kick("nobody")
	h.Kick("d2")
	closedStream(t, b)
	extra = subscribe(t, h, "d3")
	extra.Close()
	extra = nil
	c := subscribe(t, h, "d4")
	extra = c
	subscribe(t, h, "d5")
	subscribe(t, h, "d5")
	h.Close()
	if want := []int{1, 2, 1, 0, 1, 0, 1, 2, 1, 2, 0}; !slices.Equal(counts, want) {
		t.Errorf("counts = %v, want %v", counts, want)
	}

	// Under concurrent use the calls never overlap and arrive in order: each
	// count differs from the one before by one.
	h = New()
	var running atomic.Int32
	last, calls := 0, 0
	h.OnPhones(func(n int) {
		if running.Add(1) != 1 {
			t.Error("two callbacks at once")
		}
		defer running.Add(-1)
		if n != last+1 && n != last-1 {
			t.Errorf("count %d after %d", n, last)
		}
		last = n
		calls++
	})
	var wg sync.WaitGroup
	for i := range maxStreams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				s, err := h.Subscribe(fmt.Sprint("d", i))
				if err != nil {
					t.Error(err)
					return
				}
				s.Close()
			}
		}()
	}
	wg.Wait()
	if last != 0 || calls != maxStreams*200*2 {
		t.Errorf("last count %d after %d calls", last, calls)
	}
}

func TestContextKeepsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, _, err := s.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Next: %v, want context.Canceled", err)
		}
		drain(t, s)

		// A heartbeat that times out does not lose the next change.
		quiet(t, s, 15*time.Second)
		h.SetApprovals([]model.Approval{{ID: "a_1"}})
		approvals(t, s)
	})
}

func TestStateIsACopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		drain(t, s)

		running := []string{"a"}
		sessions := []model.Session{{ID: "s1"}}
		runs := []model.Run{{ID: "r1"}}
		h.Update(func(st *model.State) {
			st.Running, st.Sessions, st.Runs = running, sessions, runs
		})
		running[0], sessions[0].ID, runs[0].ID = "x", "x", "x"

		got := h.State()
		got.Running[0], got.Sessions[0].ID, got.Runs[0].ID = "y", "y", "y"

		sent := state(t, s)
		for _, st := range []model.State{sent, h.State()} {
			if st.Running[0] != "a" || st.Sessions[0].ID != "s1" || st.Runs[0].ID != "r1" {
				t.Errorf("state was changed from outside: %+v", st)
			}
		}
	})
}

func TestStateUsageIsACopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		drain(t, s)

		usage := []model.UsageWindow{{Agent: model.SourceClaude, Kind: "5h", Used: 42}}
		h.Update(func(st *model.State) { st.Usage = usage })
		usage[0].Used = 1

		got := h.State()
		got.Usage[0].Used = 2

		sent := state(t, s)
		for _, st := range []model.State{sent, h.State()} {
			if len(st.Usage) != 1 || st.Usage[0].Used != 42 {
				t.Errorf("usage was changed from outside: %+v", st.Usage)
			}
		}
	})
}

func TestRace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		var phones atomic.Int32
		h.OnPhones(func(n int) { phones.Store(int32(n)) })

		var readers, writers sync.WaitGroup
		for i := range 4 {
			device := fmt.Sprint("d", i%2)
			readers.Add(1)
			go func() {
				defer readers.Done()
				for {
					s, err := h.Subscribe(device)
					if errors.Is(err, ErrClosed) {
						return
					}
					if err != nil {
						t.Error(err)
						return
					}
					for range 5 {
						if _, _, err := s.Next(t.Context()); err != nil {
							break
						}
					}
					s.Close()
				}
			}()
		}
		for i := range 4 {
			writers.Add(1)
			go func() {
				defer writers.Done()
				for j := range 50 {
					volume(h, i*100+j)
					h.Update(func(st *model.State) {
						st.Running = append(st.Running[:0], fmt.Sprint(j))
					})
					h.SetLayout(oneProfile(fmt.Sprint(j)))
					h.SetApprovals([]model.Approval{{ID: fmt.Sprint(i, "_", j)}})
					_ = h.State()
					_ = h.Phones()
					_ = h.Online("d0")
					if j%10 == 0 {
						h.Kick("d1")
					}
					time.Sleep(20 * time.Millisecond)
				}
			}()
		}
		writers.Wait()
		h.Close()
		readers.Wait()
		if n := phones.Load(); n != 0 || h.Phones() != 0 {
			t.Errorf("phones left: callback %d, Phones %d", n, h.Phones())
		}
	})
}

func TestDevices(t *testing.T) {
	h := New()
	defer h.Close()
	want := func(devices ...string) {
		t.Helper()
		got := h.Devices()
		slices.Sort(got)
		if !slices.Equal(got, devices) {
			t.Errorf("Devices = %v, want %v", got, devices)
		}
	}
	want()
	a := subscribe(t, h, "d1")
	b := subscribe(t, h, "d2")
	subscribe(t, h, "d1")
	want("d1", "d1", "d2")
	h.Devices()[0] = "changed"
	want("d1", "d1", "d2")
	a.Close()
	want("d1", "d2")
	b.Close()
	b.Close()
	want("d1")
	h.Kick("d1")
	want()

	// A replaced stream has ended.
	for range maxPerDevice + 1 {
		subscribe(t, h, "d3")
	}
	want("d3", "d3", "d3")
	h.Close()
	want()
}

// The widgets are the fourth section: sent after the approvals, only when they
// change, and never with null for the items.
func TestWidgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		defer h.Close()
		s := subscribe(t, h, "d1")
		drain(t, s)

		h.SetWidgets(nil)
		h.SetWidgets(map[string]model.WidgetView{})
		quiet(t, s, time.Second)

		items := map[string]model.WidgetView{"k": {Lines: model.List[string]{"42%"}, At: 1}}
		h.SetWidgets(items)
		h.SetApprovals([]model.Approval{{ID: "a_1"}})
		approvals(t, s)
		if w := widgetsOf(t, s); w.Rev != 2 || len(w.Items) != 1 || w.Items["k"].Lines[0] != "42%" {
			t.Errorf("widgets = %+v", w)
		}
		// The caller keeps its map, and may change it.
		items["k2"] = model.WidgetView{}
		quiet(t, s, time.Second)
		h.SetWidgets(map[string]model.WidgetView{"k": {Lines: model.List[string]{"42%"}, At: 1}})
		quiet(t, s, time.Second)

		late := subscribe(t, h, "d2")
		layout(t, late)
		state(t, late)
		approvals(t, late)
		if w := widgetsOf(t, late); w.Rev != 2 || len(w.Items) != 1 {
			t.Errorf("a new stream: %+v", w)
		}

		h.SetWidgets(nil)
		if w := widgetsOf(t, s); w.Rev != 3 || w.Items == nil || len(w.Items) != 0 {
			t.Errorf("emptied: %+v", w)
		}
	})
}
