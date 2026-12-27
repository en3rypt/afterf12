package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// storyServer serves a mock that tells the story, with one stream open on it.
// next returns the following event of the stream. change sets the mock up
// before anything runs.
func storyServer(t *testing.T, change func(*mock)) (next func() (string, []byte)) {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	change(m)
	s := httptest.NewServer(m.phoneHandler())
	// The limit only guards against hanging.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	told := make(chan struct{})
	go func() {
		defer close(told)
		m.tellStory(ctx)
	}()
	// The stream and the story end with ctx, so that the server can close.
	t.Cleanup(func() { cancel(); <-told; s.Close() })

	lines := bufio.NewScanner(request(t, ctx, "GET", s.URL+"/api/events", "").Body)
	lines.Buffer(nil, 1<<20)
	return func() (string, []byte) {
		t.Helper()
		var name string
		for lines.Scan() {
			if event, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				name = event
			} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				return name, []byte(data)
			}
		}
		t.Fatalf("the stream ended: %v", lines.Err())
		return "", nil
	}
}

// event reads the following event, which must have the name.
func event[T any](t *testing.T, next func() (string, []byte), name string) T {
	t.Helper()
	got, data := next()
	if got != name {
		t.Fatalf("event %q, want %q: %s", got, name, data)
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The story of 54.8: what arrives on a stream, in which order, and after how
// long a pause. The test releases each pause, so that no change can be missed.
func TestStory(t *testing.T) {
	const second = time.Millisecond // the shortened unit
	asked, release := make(chan time.Duration), make(chan time.Time)
	over := make(chan struct{})
	next := storyServer(t, func(m *mock) {
		m.storySecond = second
		m.storyAfter = func(d time.Duration) <-chan time.Time {
			select {
			case asked <- d:
			case <-over:
			}
			return release
		}
	})
	t.Cleanup(func() { close(over) }) // runs first, and lets the story end

	rev := 0
	// state reads a state, which must be the next revision, with these statuses
	// of s_0 to s_7.
	state := func(when, want string) {
		t.Helper()
		s := event[model.State](t, next, model.EvState)
		var got []string
		for _, session := range s.Sessions {
			got = append(got, session.Status)
		}
		if statuses := strings.Join(got, " "); statuses != want {
			t.Errorf("%s: %s, want %s", when, statuses, want)
		}
		if rev != 0 && s.Rev != rev+1 {
			t.Errorf("%s: revision %d after %d", when, s.Rev, rev)
		}
		rev = s.Rev
	}
	pause := func(seconds float64) {
		t.Helper()
		select {
		case got := <-asked:
			if want := time.Duration(seconds * float64(second)); got != want {
				t.Errorf("pause of %v, want %v", got, want)
			}
		case <-time.After(time.Minute):
			t.Fatal("the story asked for no pause")
		}
		release <- time.Time{}
	}

	event[model.Hello](t, next, model.EvHello)
	event[model.Layout](t, next, model.EvLayout)
	// What the page starts with is the start state, before any change.
	state("at the start", "busy busy waiting busy done failed idle busy")
	if a := event[model.Approvals](t, next, model.EvApprovals); len(a.Items) != 0 {
		t.Errorf("at the start: %d approvals", len(a.Items))
	}
	event[model.Widgets](t, next, model.EvWidgets)

	const zero = "busy busy idle busy done failed idle busy"
	for round := 1; round <= 3; round++ {
		state("second 0", zero) // one change, also when the round before is undone
		if round > 1 {
			if a := event[model.Approvals](t, next, model.EvApprovals); len(a.Items) != 0 {
				t.Errorf("round %d: %d approvals after the restart", round, len(a.Items))
			}
		}
		pause(8)
		state("second 8", "busy busy idle done done failed idle busy")
		pause(6)
		state("second 14", "busy busy idle done done failed idle failed")
		pause(6)
		state("second 20", "done busy idle done done failed idle failed")
		pause(0.5)
		state("second 20.5", "done done idle done done failed idle failed")
		pause(7.5)
		state("second 28", "done done idle done done failed busy failed")
		pause(4)
		state("second 32", "done done idle done done failed done failed")
		pause(4)
		state("second 36", "done done idle done done busy done failed")
		pause(4)
		state("second 40", "done done idle done done waiting done failed")
		pause(10)
		state("second 50", "done done idle done done busy done failed")
		pause(16)
		state("second 66", "approval done idle done done busy done failed")
		a := event[model.Approvals](t, next, model.EvApprovals)
		if len(a.Items) != 1 || a.Items[0].Kind != model.KindTool || a.Items[0].SessionID != "s_0" {
			t.Errorf("second 66: %+v", a.Items)
		}
		pause(54) // to second 120, the start of the next round
	}
}

// With its own clock the story goes on by itself, round after round.
func TestStoryRunsByItself(t *testing.T) {
	next := storyServer(t, func(m *mock) { m.storySecond = 5 * time.Millisecond })
	// A slow reader is sent only the newest state, so this waits for what each
	// round keeps for a long part of it: the approval, and then its absence.
	for _, want := range []int{1, 0, 1} {
		for {
			name, data := next()
			if name != model.EvApprovals {
				continue
			}
			var a model.Approvals
			if err := json.Unmarshal(data, &a); err != nil {
				t.Fatal(err)
			}
			// The first approvals are those of the start, with no request.
			if len(a.Items) == want && a.Rev > 1 {
				break
			}
		}
	}
}
