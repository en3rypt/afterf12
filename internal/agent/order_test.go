package agent_test

// No list lacks a request whose release is not reported yet, whoever sends it,
// spec 90.2.

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	agents "deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/sessions"
)

// stuck only guards against hanging.
const stuck = 60 * time.Second

// hookOf is a hook of a session that works in cwd, about one tool call.
func hookOf(event, session, cwd string) []byte {
	return fmt.Appendf(nil, `{"session_id":%q,"cwd":%q,"hook_event_name":%q,`+
		`"tool_name":"Bash","tool_input":{"command":"ls"}}`, session, cwd, event)
}

// post hands a hook to the broker and returns at once. The channel is closed once
// the agent has its answer.
func post(ctx context.Context, b *agents.Broker, event string, body []byte) <-chan struct{} {
	done := make(chan struct{})
	req := httptest.NewRequest(http.MethodPost, "/hook/v1/"+event, bytes.NewReader(body)).WithContext(ctx)
	go func() {
		defer close(done)
		b.HandleHook(httptest.NewRecorder(), req, claude.Source, event)
	}()
	return done
}

func wait(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(stuck):
		t.Fatalf("stuck: %s", what)
	}
}

// atLock counts the goroutines that wait for a lock of the Broker's.
func atLock() int {
	buf := make([]byte, 1<<20)
	n := 0
	for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		head, frames, _ := strings.Cut(g, "\n")
		// The function that asked for the lock follows the frame of Lock.
		_, after, found := strings.Cut(frames, "\nsync.(*Mutex).Lock(")
		if !found || !strings.Contains(head, "[sync.Mutex.Lock") {
			continue
		}
		lines := strings.SplitN(after, "\n", 4)
		if len(lines) > 2 && strings.HasPrefix(lines[2], "deck/internal/agent.(*Broker).") {
			n++
		}
	}
	return n
}

// Check 1: while the release of one request is being reported, another request
// arrives, one is answered and one is ended by its agent's event. None of their
// lists comes before the report has ended.
func TestNoListBeforeTheReportEnds(t *testing.T) {
	var mu sync.Mutex
	var seen []string // "report begins", "report ends" and "list <sessions>"
	listed := make(chan []model.Approval, 64)
	entered, release := make(chan struct{}), make(chan struct{})
	note := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, s)
	}
	b := agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}},
		Phones:   func() int { return 1 },
		OnEvent: func(e agents.Event) {
			if e.Name != agents.EvReleased {
				return
			}
			note("report begins " + e.SessionID)
			if e.SessionID == "a" {
				close(entered)
				<-release
			}
			note("report ends " + e.SessionID)
		},
		OnChange: func(list []model.Approval) {
			var names []string
			for _, a := range list {
				names = append(names, a.SessionID)
			}
			slices.Sort(names)
			note("list " + strings.Join(names, ""))
			listed <- list
		},
	})
	next := func() []model.Approval {
		t.Helper()
		select {
		case list := <-listed:
			return list
		case <-time.After(stuck):
			t.Fatal("no list")
			return nil
		}
	}
	ids := map[string]string{}
	answered := map[string]<-chan struct{}{}
	for _, s := range []string{"a", "c", "d"} {
		answered[s] = post(t.Context(), b, "PermissionRequest", hookOf("PermissionRequest", s, "/tmp/"+s))
		for _, a := range next() {
			ids[a.SessionID] = a.ID
		}
	}

	decide := func(session, choice string) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := b.Decide(ids[session], model.Decision{Choice: choice}); err != nil {
				t.Error(err)
			}
		}()
		return done
	}
	back := decide("a", "release")
	wait(t, "the report", entered)

	answered["b"] = post(t.Context(), b, "PermissionRequest", hookOf("PermissionRequest", "b", "/tmp/b"))
	denied := decide("c", "deny")
	ran := post(t.Context(), b, "PostToolUse", hookOf("PostToolUse", "d", "/tmp/d"))
	// All three have come as far as they can: each waits for a lock, or has sent
	// its list.
	over := func(done <-chan struct{}) bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
	for end := time.Now().Add(stuck); ; runtime.Gosched() {
		n := atLock()
		for _, done := range []<-chan struct{}{denied, ran} {
			if over(done) {
				n++
			}
		}
		mu.Lock()
		if slices.ContainsFunc(seen, func(s string) bool {
			return strings.HasPrefix(s, "list ") && strings.Contains(s, "b")
		}) {
			n++ // the second request's list is out
		}
		mu.Unlock()
		if n >= 3 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the three did not come to the lock")
		}
	}
	mu.Lock()
	while := slices.Clone(seen)
	mu.Unlock()
	if want := []string{"list a", "list ac", "list acd", "report begins a"}; !slices.Equal(while, want) {
		t.Errorf("while the report was held up: %q", while)
	}

	close(release)
	for what, done := range map[string]<-chan struct{}{"release": back, "deny": denied, "the event": ran,
		"a": answered["a"], "c": answered["c"], "d": answered["d"]} {
		wait(t, what, done)
	}
	b.ReleaseAll()
	wait(t, "b", answered["b"])

	mu.Lock()
	defer mu.Unlock()
	ended := slices.Index(seen, "report ends a")
	for i, s := range seen {
		if list, ok := strings.CutPrefix(s, "list "); ok && i > 2 && !strings.Contains(list, "a") && i < ended {
			t.Errorf("a list without it before the report ended: %q", seen)
		}
	}
	if ended < 0 || seen[len(seen)-1] != "list " {
		t.Errorf("seen %q", seen)
	}
}

// storm is a Broker under requests of many sessions that end in every way there
// is, with the session table behind it.
type storm struct {
	t     *testing.T
	b     *agents.Broker
	table *sessions.Table // nil for none

	mu       sync.Mutex
	listed   map[string]bool     // by cwd: on some list
	gone     map[string]bool     // by cwd: was on a list and is no more
	reported map[string]int      // by cwd
	now      map[string]string   // by cwd: its approval ID, while on the latest list
	ids      map[string]string   // by cwd: its approval ID, kept
	statuses map[string][]string // by session: since its request was sent
	arrived  map[string]chan struct{}
	asked    int // rounds in which the table was seen to ask, and to go on
}

func yield() {
	for range rand.IntN(4) {
		runtime.Gosched()
	}
}

// observe notes what the table says of each session. s.mu is not held.
func (s *storm) observe() {
	if s.table == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.table.View() {
		if seen := s.statuses[v.ID]; len(seen) == 0 || seen[len(seen)-1] != v.Status {
			s.statuses[v.ID] = append(seen, v.Status)
		}
	}
}

func newStorm(t *testing.T, withTable bool) *storm {
	s := &storm{t: t, listed: map[string]bool{}, gone: map[string]bool{}, reported: map[string]int{},
		now: map[string]string{}, ids: map[string]string{}, statuses: map[string][]string{},
		arrived: map[string]chan struct{}{}}
	if withTable {
		s.table = sessions.New(nil)
	}
	s.b = agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}},
		// Phone first or both at once, at random: both are held.
		Hold: func(string) string {
			return []string{model.HoldHandoff, model.HoldRace}[rand.IntN(2)]
		},
		Phones: func() int { return 1 },
		// The project of a request says which one it is.
		Describe: func(_, cwd string) (string, string) { return "s", cwd },
		OnEvent: func(e agents.Event) {
			if e.Name == agents.EvReleased {
				yield() // a list that does not wait gets ahead here
				s.mu.Lock()
				if s.gone[e.Cwd] {
					s.t.Errorf("%s was reported after a list without it", e.Cwd)
				}
				s.reported[e.Cwd]++
				s.mu.Unlock()
			}
			if s.table != nil {
				s.table.Apply(e)
				s.observe()
			}
		},
		OnChange: func(list []model.Approval) {
			on := map[string]string{}
			for _, a := range list {
				on[a.Project] = a.ID
			}
			s.mu.Lock()
			for cwd := range s.now {
				if on[cwd] == "" {
					s.gone[cwd] = true
				}
			}
			s.now = on
			for cwd, id := range on {
				if !s.listed[cwd] {
					s.listed[cwd], s.ids[cwd] = true, id
					if c := s.arrived[cwd]; c != nil {
						close(c)
					}
				}
			}
			s.mu.Unlock()
			if s.table != nil {
				s.table.SetApprovals(list)
				s.observe()
			}
			yield()
		},
	})
	return s
}

// round sends one request of a session and ends it in one of all the ways.
func (s *storm) round(session, cwd string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	arrived := make(chan struct{})
	s.mu.Lock()
	s.arrived[cwd] = arrived
	s.mu.Unlock()
	<-post(ctx, s.b, "PreToolUse", hookOf("PreToolUse", session, cwd))
	s.mu.Lock()
	s.statuses[session] = nil
	s.mu.Unlock()
	done := post(ctx, s.b, "PermissionRequest", hookOf("PermissionRequest", session, cwd))
	select {
	case <-arrived:
	case <-done: // another's ReleaseAll came before it was on any list
	}
	s.mu.Lock()
	id := s.ids[cwd]
	s.mu.Unlock()

	released := false // Answer at computer succeeded
	decide := func(choice string) {
		err := s.b.Decide(id, model.Decision{Choice: choice, Held: true})
		released = choice == "release" && err == nil
		if err != nil && err != agents.ErrGone {
			s.t.Errorf("%s: %v", choice, err)
		}
	}
	event := func(name string) { <-post(ctx, s.b, name, hookOf(name, session, cwd)) }
	switch rand.IntN(17) {
	case 0:
		decide("allow")
	case 1:
		decide("deny")
	case 2, 3, 4:
		decide("release")
	case 5:
		s.b.RequestStop(session)
		s.b.ClearStop(session)
	case 6:
		event("PostToolUse")
	case 7:
		event("PostToolUseFailure")
	case 8:
		event("Stop")
	case 9:
		event("StopFailure")
	case 10:
		event("UserPromptSubmit")
	case 11:
		event("Interrupt")
	case 12:
		event("SessionEnd")
	case 13:
		cancel() // the hook's connection closes
	case 14:
		if rand.IntN(10) == 0 {
			s.b.ReleaseAll()
		}
	case 15: // the last deck closes, and maybe one opens again
		s.b.PhonesChanged(0)
		if rand.IntN(2) == 0 {
			s.b.PhonesChanged(1)
		}
	case 16: // the time runs out
	}
	<-done
	// The agent is answered before the shorter list is out. A call that takes the
	// same lock returns once it is.
	_ = s.b.Decide("none", model.Decision{})
	s.mu.Lock()
	defer s.mu.Unlock()
	if released && s.reported[cwd] != 1 {
		s.t.Errorf("%s: sent back and reported %d times", cwd, s.reported[cwd])
	}
	if s.reported[cwd] > 1 {
		s.t.Errorf("%s: reported %d times", cwd, s.reported[cwd])
	}
	// From what it asks, a session whose request goes back goes to waiting. What
	// comes after that is for the events of its agent to say.
	if s.table != nil && s.reported[cwd] == 1 {
		seen := s.statuses[session]
		if i := slices.Index(seen, model.StApproval); i >= 0 && i+1 < len(seen) {
			s.asked++
			if seen[i+1] != model.StWaiting {
				s.t.Errorf("%s: %q", cwd, seen)
			}
		}
	}
}

// run has 20 sessions send rounds requests each, and checks that nothing is left.
func (s *storm) run(rounds int) {
	var all sync.WaitGroup
	for i := range 20 {
		all.Go(func() {
			session := fmt.Sprintf("session-%02d", i)
			for n := range rounds {
				s.round(session, fmt.Sprintf("/tmp/%02d-%d", i, n))
				if s.t.Failed() {
					return
				}
			}
		})
	}
	all.Wait()
	synctest.Wait()
	s.b.PhonesChanged(1) // no grace is left to run
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.now) != 0 {
		s.t.Errorf("%d requests are left", len(s.now))
	}
}

// Check 2: 10,000 requests of 20 sessions. That every goroutine of a round has
// ended is what lets the bubble end.
func TestOrderAtRandom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStorm(t, false)
		s.run(500)
		back := 0
		for _, n := range s.reported {
			back += n
		}
		if len(s.listed) < 9000 || back < 1000 || len(s.gone) != len(s.listed) {
			t.Errorf("%d listed, %d gone, %d went back", len(s.listed), len(s.gone), back)
		}
	})
}

// Check 3: the same with the session table behind the Broker.
func TestOrderWithTheTable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStorm(t, true)
		s.run(150)
		if len(s.reported) < 500 || s.asked < 500 {
			t.Errorf("%d went back, %d were seen to", len(s.reported), s.asked)
		}
	})
}

// Check 4: the program ends with 20 open requests while the number of connected
// phones changes from all sides.
func TestEndWithOpenRequests(t *testing.T) {
	table := sessions.New(nil)
	var b *agents.Broker
	var mu sync.Mutex
	var latest []model.Approval
	full := make(chan struct{})
	var once sync.Once
	b = agents.NewBroker(agents.Options{
		Adapters: []agents.Adapter{claude.Adapter{}},
		Phones:   func() int { return 1 },
		// What takes only mu may be called from both, as the hub's callback may
		// run at any time.
		OnEvent: func(e agents.Event) {
			table.Apply(e)
			b.PhonesChanged(1)
			b.Stopping(e.SessionID)
		},
		OnChange: func(list []model.Approval) {
			table.SetApprovals(list)
			b.PhonesChanged(1)
			mu.Lock()
			defer mu.Unlock()
			latest = list
			if len(list) == agents.MaxPending {
				once.Do(func() { close(full) })
			}
		},
	})
	var open []<-chan struct{}
	for i := range agents.MaxPending {
		s := fmt.Sprintf("session-%02d", i)
		open = append(open, post(t.Context(), b, "PermissionRequest", hookOf("PermissionRequest", s, "/tmp/"+s)))
	}
	wait(t, "20 open requests", full)

	stop := make(chan struct{})
	var changing sync.WaitGroup
	for range 50 {
		changing.Go(func() {
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
					b.PhonesChanged(n % 2)
					runtime.Gosched()
				}
			}
		})
	}
	ended := make(chan struct{})
	go func() { defer close(ended); b.ReleaseAll() }()
	wait(t, "ReleaseAll", ended)
	for _, done := range open {
		wait(t, "a hook", done)
	}
	close(stop)
	changing.Wait()
	b.PhonesChanged(1)

	mu.Lock()
	defer mu.Unlock()
	if len(latest) != 0 {
		t.Errorf("%d requests are left", len(latest))
	}
	for _, v := range table.View() {
		if v.Status != model.StWaiting {
			t.Errorf("%s: %q", v.ID, v.Status)
		}
	}
}
