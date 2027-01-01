package main

// What became of a request, as the program tells it: GET /api/request, the
// last request and the rules allowed in a session. -end has the first request
// end by itself, -last says what the last one was before the mock started, and
// -lose-answer, -swallow-answer and -refuse-answer are for the answers to a
// request what -lose and -swallow are for the presses.

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/model"
)

// The values of -end and of -last, each also "" for none.
var (
	endStates  = []string{"computer", "other", "time", "ended", "gone", "left"}
	lastStates = []string{"phone", "other", "computer", "handed"}
)

const (
	endedAfter = 6 * time.Second  // of -end without a time
	endedFor   = 10 * time.Minute // as long as the program remembers a request
	maxEnded   = 50
	// The other phone of the mock's list, which -end other and -last other name.
	otherPhone = "d_fedcba9876543210"
)

// endFlags is what -end, -last and the flags for answers say.
type endFlags struct {
	how                 string
	after               time.Duration
	last                string
	loseAnswer, swallow int
	refuse              bool
}

// endedRequest is a request that is over.
type endedRequest struct {
	id, title, how, choice, device string
	at                             time.Time
}

// endedMock is what the mock remembers of requests, guarded by mu.
type endedMock struct {
	list    []endedRequest
	last    *endedRequest
	allowed model.List[model.AllowedRule]
	answers int  // requests of /api/approval since the reset
	refuse  bool // the next answer is refused
}

// withEnd sets -end and -last.
func withEnd(end, last string) func(*mock) error {
	return func(m *mock) error {
		if end != "" {
			how, seconds, timed := strings.Cut(end, ":")
			n, err := strconv.Atoi(seconds)
			if !slices.Contains(endStates, how) || timed && (err != nil || n < 1) {
				return fmt.Errorf("-end must be one of %s, with :SECONDS after it for another time than %v, not %q",
					strings.Join(endStates, ", "), endedAfter, end)
			}
			m.end.how, m.end.after = how, endedAfter
			if timed {
				m.end.after = time.Duration(n) * time.Second
			}
		}
		if last != "" && !slices.Contains(lastStates, last) {
			return fmt.Errorf("-last must be %s, not %q", strings.Join(lastStates, ", "), last)
		}
		m.end.last = last
		return nil
	}
}

// withAnswerCut sets -lose-answer, -swallow-answer and -refuse-answer.
func withAnswerCut(lose, swallow int, refuse bool) func(*mock) error {
	return func(m *mock) error {
		if lose < 0 || swallow < 0 {
			return fmt.Errorf("-lose-answer and -swallow-answer must not be negative")
		}
		m.end.loseAnswer, m.end.swallow, m.end.refuse = lose, swallow, refuse
		return nil
	}
}

// resetEnded forgets what was over and puts the request of -last in its place.
// Without -last, -calm of the design's sample has one that the mock's phone
// approved, at 16:20 of that sample's 16:32. The caller holds the lock.
func (m *mock) resetEnded(now time.Time) {
	m.ended = endedMock{refuse: m.end.refuse}
	what := m.end.last
	if what == "" && m.design && m.calmStart == "on" {
		what = "phone"
	}
	if what == "" {
		return
	}
	last := &endedRequest{title: "Run a command", at: now.Add(-12 * time.Minute), how: model.HowPhone, choice: "allow"}
	switch what {
	case "phone":
		last.device = pairedPhone
	case "other":
		last.device = otherPhone
	case "computer":
		last.how, last.choice = model.HowRan, ""
	case "handed":
		last.how, last.choice = model.HowTime, ""
	}
	m.ended.last = last
}

// armEnd starts the time of -end for the first request that waits. It is asked
// once the first phone has connected, and after each reset from then on. The
// caller holds the lock.
func (m *mock) armEnd() {
	if m.end.how == "" || len(m.approvals.Items) == 0 {
		return
	}
	id, gen := m.approvals.Items[0].ID, m.gen
	time.AfterFunc(m.end.after, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if i := m.findApproval(id); i >= 0 && gen == m.gen {
			m.endAs(i, m.end.how)
		}
	})
}

// endAs ends request i in the way a word of -end names. The caller holds the
// lock.
func (m *mock) endAs(i int, how string) {
	switch how {
	case "computer":
		m.finish(i, model.StBusy, model.HowComputer, "", "")
	case "other":
		m.finish(i, model.StBusy, model.HowPhone, "allow", otherPhone)
	case "time":
		m.finish(i, model.StWaiting, model.HowTime, "", "")
	case "left":
		m.finish(i, model.StWaiting, model.HowLeft, "", "")
	case "gone":
		m.finish(i, model.StBusy, model.HowGone, "", "")
	case "ended":
		// The session leaves the deck, with all that it asked and was allowed.
		id := m.approvals.Items[i].SessionID
		m.state.Sessions = slices.DeleteFunc(m.state.Sessions, func(s model.Session) bool { return s.ID == id })
		m.ended.allowed = slices.DeleteFunc(m.ended.allowed, func(r model.AllowedRule) bool { return r.Session == id })
		for j := len(m.approvals.Items) - 1; j >= 0; j-- {
			if m.approvals.Items[j].SessionID == id {
				m.finish(j, model.StIdle, model.HowEnded, "", "")
			}
		}
	}
}

// finish notes how request i ended and takes it off the list, in that order, so
// that a phone that hears of it can ask. The caller holds the lock.
func (m *mock) finish(i int, status, how, choice, device string) {
	a := m.approvals.Items[i]
	// The program's own title: no tool of a service, nothing of what is set apart.
	title, _, _ := strings.Cut(a.Title, ", ")
	if strings.HasPrefix(title, "Use ") {
		title = "Use a tool"
	}
	e := endedRequest{id: a.ID, title: title, how: how, choice: choice, device: device, at: m.now()}
	m.ended.list = append(m.ended.list, e)
	m.ended.list = slices.Delete(m.ended.list, 0, max(0, len(m.ended.list)-maxEnded))
	// A session that ended and an agent that hung up answered nothing.
	if how != model.HowEnded && how != model.HowGone {
		m.ended.last = &e
	}
	m.removeApproval(i, status)
}

// allow notes a rule that a phone gave to the session of a, by the choice it
// was offered. The caller holds the lock.
func (m *mock) allow(a model.Approval, suggestion *int) {
	if suggestion == nil {
		return
	}
	for _, c := range a.Always {
		if c.Index == *suggestion {
			rule := model.AllowedRule{Session: a.SessionID, Label: c.Label}
			m.ended.allowed = slices.DeleteFunc(m.ended.allowed, func(r model.AllowedRule) bool { return r == rule })
			m.ended.allowed = append(m.ended.allowed, rule)
		}
	}
}

// lastFor is what the phone device is told of the last request, or nil. The
// caller holds the lock.
func (m *mock) lastFor(device string) *model.LastRequest {
	e := m.ended.last
	if e == nil {
		return nil
	}
	out := &model.LastRequest{At: model.Ms(e.at), Title: e.title, By: model.ByComputer, Choice: model.LastHanded}
	if e.device != "" {
		out.By = model.ByPhone
		if e.device == device {
			out.By = model.ByHere
		}
	}
	switch e.how {
	case model.HowRan:
		out.Choice = model.LastApproved
	case model.HowComputer:
		out.Choice = model.LastAnswered
	case model.HowPhone:
		switch e.choice {
		case "allow", "always":
			out.Choice = model.LastApproved
		case "answer":
			out.Choice = model.LastAnswered
		default: // deny, with a reason or with a stop
			out.Choice = model.LastDenied
		}
	}
	return out
}

// request is GET /api/request: what became of one, for a phone that may answer.
func (m *mock) request(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	device, id := deviceOf(r), r.URL.Query().Get("id")
	if !model.Allows(m.mayOf(device), model.MayApprove) {
		write(w, notAllowed)
		return
	}
	if m.findApproval(id) >= 0 {
		writeJSON(w, http.StatusOK, model.RequestState{State: model.HowWaits})
		return
	}
	i := slices.IndexFunc(m.ended.list, func(e endedRequest) bool { return e.id == id })
	if i < 0 || m.now().Sub(m.ended.list[i].at) >= endedFor {
		write(w, fail(model.ErrNotFound, "No such request"))
		return
	}
	e := m.ended.list[i]
	state := model.RequestState{State: e.how}
	switch {
	case e.how == model.HowPhone && e.device == device:
		state.Choice = e.choice
	case e.how == model.HowPhone:
		state.State = model.HowOther
	case e.how == model.HowRan:
		state.State = model.HowComputer
	}
	writeJSON(w, http.StatusOK, state)
}
