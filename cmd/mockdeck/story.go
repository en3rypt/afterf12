package main

// The story of -story: after the first stream has opened, sessions of the test
// data change at set seconds, so that the alerts of the phone page can be tried.

import (
	"context"
	"time"

	"deck/internal/model"
)

// The story begins again after this long.
const storyLength = 120 * time.Second

// storyBeat is one moment of the story: a session gets a status, or, with no
// session named, a tool asks for approval.
type storyBeat struct {
	at      time.Duration // after the story began, in seconds of the story
	session string
	status  string
}

var storyBeats = []storyBeat{
	{0, "s_2", model.StIdle}, // nothing waits
	{8 * time.Second, "s_3", model.StDone},
	{14 * time.Second, "s_7", model.StFailed},
	{20 * time.Second, "s_0", model.StDone},
	{20500 * time.Millisecond, "s_1", model.StDone},
	{28 * time.Second, "s_6", model.StBusy},
	{32 * time.Second, "s_6", model.StDone},
	{36 * time.Second, "s_5", model.StBusy},
	{40 * time.Second, "s_5", model.StWaiting},
	{50 * time.Second, "s_5", model.StBusy},
	{at: 66 * time.Second},
}

// withStory sets -story.
func withStory(story bool) func(*mock) error {
	return func(m *mock) error {
		m.story = story
		return nil
	}
}

// streamOpened lets the story and the time of -end begin.
func (m *mock) streamOpened() {
	m.openedOnce.Do(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		close(m.opened)
		m.armEnd()
	})
}

// tellStory plays the story from the moment the first stream has opened, over
// and over, until ctx ends.
func (m *mock) tellStory(ctx context.Context) {
	select {
	case <-m.opened:
	case <-ctx.Done():
		return
	}
	var now time.Duration // how far this round is
	until := func(at time.Duration) bool {
		if at == now {
			return ctx.Err() == nil
		}
		// Multiplying two durations would overflow.
		wait := time.Duration((at - now).Seconds() * float64(m.storySecond))
		now = at
		select {
		case <-m.storyAfter(wait):
			return true
		case <-ctx.Done():
			return false
		}
	}
	for again := false; ; again = true {
		for i, beat := range storyBeats {
			if !until(beat.at) {
				return
			}
			m.tell(beat, again && i == 0)
		}
		if !until(storyLength) {
			return
		}
		now = 0
	}
}

// tell makes the change of one beat. With again it first returns to the start
// state, and the streams see both as one change.
func (m *mock) tell(beat storyBeat, again bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if again {
		m.startOver()
	}
	if beat.session == "" {
		m.inject(m.fx.tools, &m.toolNext, "") // as trigger 1
		return
	}
	if s := m.session(beat.session); s != nil {
		s.Status = beat.status
	}
	m.publish(true, again)
}
