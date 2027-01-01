package main

// The requests of the design's pages, and of each word the program has for a
// request: -ask has them wait at the start, -wait says for how long, and -both
// that the computer asks too.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/model"
)

// askEntry is one request of design/asks.json.
type askEntry struct {
	Name    string         `json:"name"`
	Request model.Approval `json:"request"`
	// Repeat adds lines to the body, one for each number from From to To, which
	// stands in Line as {n}.
	Repeat *struct {
		Line string `json:"line"`
		From int    `json:"from"`
		To   int    `json:"to"`
	} `json:"repeat,omitempty"`
}

// askFlags is what -ask, -wait and -both say.
type askFlags struct {
	list []model.Approval // of -ask, in its order
	wait time.Duration    // 0 for the program's 45 s
	both bool
}

// readAsks returns every request of design/asks.json in dir, by its name, and
// the names in the order of the file.
func readAsks(dir string) (map[string]model.Approval, []string, error) {
	var file struct {
		Asks []askEntry `json:"asks"`
	}
	if err := readFixtures(dir, map[string]any{"design/asks": &file}); err != nil {
		return nil, nil, err
	}
	all, names := map[string]model.Approval{}, []string{}
	for _, e := range file.Asks {
		a := e.Request
		if r := e.Repeat; r != nil {
			var lines []string
			if a.Body != "" {
				lines = append(lines, a.Body)
			}
			for n := r.From; n <= r.To; n++ {
				lines = append(lines, strings.ReplaceAll(r.Line, "{n}", strconv.Itoa(n)))
			}
			a.Body = strings.Join(lines, "\n")
		}
		all[e.Name], names = a, append(names, e.Name)
	}
	return all, names, nil
}

// withAsks sets -ask, -wait (in seconds) and -both.
func withAsks(ask string, wait int, both bool, dir string) func(*mock) error {
	return func(m *mock) error {
		if wait < 0 {
			return fmt.Errorf("-wait must not be negative, not %d", wait)
		}
		m.ask = askFlags{wait: time.Duration(wait) * time.Second, both: both}
		if ask == "" {
			return nil
		}
		all, names, err := readAsks(dir)
		if err != nil {
			return err
		}
		for name := range strings.SplitSeq(ask, ",") {
			a, known := all[name]
			if !known {
				return fmt.Errorf("-ask takes some of %s with commas, not %q", strings.Join(names, ", "), name)
			}
			m.ask.list = append(m.ask.list, a)
		}
		return nil
	}
}

// life is how long a request waits.
func (m *mock) life() time.Duration {
	if m.ask.wait != 0 {
		return m.ask.wait
	}
	return approvalLife
}

// resetAsks puts the requests of -ask in place of those at the start, and gives
// those at the start the time of -wait and the flag of -both. The caller holds
// the lock, and starts their time afterwards.
func (m *mock) resetAsks(now time.Time) {
	if m.ask.list != nil {
		m.approvals.Items = nil
		for _, a := range m.ask.list {
			a = clone(a)
			a.ID = model.NewID("a")
			a.SessionID = m.sessionCalled(a, now)
			a.CreatedAt, a.ExpiresAt = model.Ms(now), model.Ms(now.Add(m.life()))
			m.approvals.Items = append(m.approvals.Items, a)
		}
	}
	for i := range m.approvals.Items {
		a := &m.approvals.Items[i]
		if m.ask.wait != 0 {
			a.ExpiresAt = model.Ms(now.Add(m.ask.wait))
		}
		a.Both = a.Both || m.ask.both
	}
}

// sessionCalled returns the ID of the session that a names, and adds the
// session if the deck has none of that name. The caller holds the lock.
func (m *mock) sessionCalled(a model.Approval, now time.Time) string {
	i := slices.IndexFunc(m.state.Sessions, func(s model.Session) bool { return s.Name == a.Session })
	if i >= 0 {
		return m.state.Sessions[i].ID
	}
	id := "s_ask" + strconv.Itoa(len(m.state.Sessions))
	m.state.Sessions = append(m.state.Sessions, model.Session{
		ID: id, Source: a.Source, Slot: len(m.state.Sessions), Name: a.Session, Project: a.Project, In: a.Project,
		Kind: "interactive", Status: model.StBusy, StartedAt: model.Ms(now.Add(-10 * time.Minute)),
	})
	return id
}
