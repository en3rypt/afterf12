package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/model"
)

// harness is a Table that runs, with everything it is given in the test's hands.
// It is made inside a synctest bubble, whose clock the test moves.
type harness struct {
	t       *testing.T
	tab     *Table
	dir     string // the Codex folder, in a temporary folder
	on      atomic.Bool
	changes atomic.Int32
	log     bytes.Buffer

	mu     sync.Mutex
	folder string // what CodexDir returns
	opened []string
	times  []time.Time // of the openings
}

func start(t *testing.T) *harness {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, dir: dir, folder: dir}
	h.on.Store(true)
	h.tab = New(Options{
		CodexDir: func() string {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.folder
		},
		CodexOn:  h.on.Load,
		OnChange: func() { h.changes.Add(1) },
		Log:      slog.New(slog.NewTextHandler(&h.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	h.tab.open = func(root *os.Root, name string) (*os.File, error) {
		h.mu.Lock()
		h.opened = append(h.opened, name)
		h.times = append(h.times, time.Now())
		h.mu.Unlock()
		return root.Open(name)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.tab.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	synctest.Wait()
	return h
}

func (h *harness) wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (h *harness) opens() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.opened)
}

// write makes a file below the Codex folder and returns its path.
func (h *harness) write(name, content string) string {
	h.t.Helper()
	path := filepath.Join(h.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return path
}

// rollout makes a session file.
func (h *harness) rollout(content string) string {
	h.t.Helper()
	return h.write("sessions/2000/01/01/rollout-a.jsonl", content)
}

func hook(name, session, path string) agent.Event {
	return agent.Event{Source: model.SourceCodex, SessionID: "codex/" + session, Name: name, Transcript: path}
}

// stop ends a turn of a Codex session and lets its file be read.
func (h *harness) stop(path string) {
	h.tab.Event(hook("Stop", "s", path))
	h.wait(time.Second)
}

func (h *harness) claude(body string) {
	h.tab.Claude([]byte(body))
	synctest.Wait()
}

// limit is one window of the status line's input.
func limit(field string, used float64, resets time.Time) string {
	return fmt.Sprintf(`%q:{"used_percentage":%g,"resets_at":%d}`, field, used, resets.Unix())
}

// input is what the status line is given, written by hand from 55.2. A duration
// below 0 is left out.
func input(session string, duration int, limits ...string) string {
	cost := ""
	if duration >= 0 {
		cost = fmt.Sprintf(`"cost":{"total_api_duration_ms":%d},`, duration)
	}
	return fmt.Sprintf(`{"session_id":%q,%s"rate_limits":{%s}}`, session, cost, strings.Join(limits, ","))
}

func in(d time.Duration) time.Time { return time.Now().Add(d) }

// part is one window of Codex's line.
func part(used float64, minutes int, resets time.Time) string {
	return fmt.Sprintf(`{"used_percent":%g,"window_minutes":%d,"resets_at":%d}`, used, minutes, resets.Unix())
}

// record is a token_count line of a session file, written by hand from 55.2.
// limitID is the member with its comma, or "".
func record(at time.Time, limitID, primary, secondary string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"note":"MARK-info"},`+
		`"rate_limits":{%s"primary":%s,"secondary":%s}}}`+"\n",
		at.UTC().Format("2006-01-02T15:04:05.000Z"), limitID, primary, secondary)
}

// simple is a record of one window of 5 hours.
func simple(used float64) string {
	return record(time.Now(), `"limit_id":"codex",`, part(used, 300, in(time.Hour)), "null")
}

// shown writes each window as "agent kind used".
func (h *harness) shown() []string {
	var out []string
	for _, w := range h.tab.Windows() {
		out = append(out, fmt.Sprintf("%s %s %d", w.Agent, w.Kind, w.Used))
	}
	return out
}

func (h *harness) want(windows ...string) {
	h.t.Helper()
	if got := h.shown(); !slices.Equal(got, windows) {
		h.t.Fatalf("got %q, want %q", got, windows)
	}
}

func run(t *testing.T, name string, f func(t *testing.T, h *harness)) {
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { f(t, start(t)) })
	})
}

// Rule 74: of the status line's input and of Codex's file only the fields of
// 55.2 are used. Codex's file is opened only with the switch on, only inside its
// sessions folder, and only its end is read.
func TestRule74(t *testing.T) {
	// clean fails if anything but the numbers got out.
	clean := func(t *testing.T, h *harness) {
		t.Helper()
		windows, err := json.Marshal(h.tab.Windows())
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"MARK", "rollout-", h.dir} {
			if bytes.Contains(windows, []byte(secret)) || strings.Contains(h.log.String(), secret) {
				t.Fatalf("%q got out: %s %s", secret, windows, h.log.String())
			}
		}
	}

	run(t, "status line", func(t *testing.T, h *harness) {
		reset := in(time.Hour).Unix()
		h.claude(fmt.Sprintf(`{"session_id":"MARK-id","transcript_path":"MARK-path","cwd":"MARK-cwd",
			"model":{"display_name":"MARK-model"},"cost":{"total_api_duration_ms":5,"total_cost_usd":1.5},
			"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":%d,"note":"MARK-note"},
			"other":{"used_percentage":50,"resets_at":%d},"Seven_Day":{"used_percentage":50,"resets_at":%d}}}`, reset, reset, reset))
		h.want("claude 5h 12")
		h.claude(`{"session_id":"MARK-id","rate_limits":"MARK-text"}`)
		h.claude(`MARK-not JSON`)
		h.claude(`["MARK-list"]`)
		h.want("claude 5h 12")
		clean(t, h)
	})

	run(t, "Codex's file", func(t *testing.T, h *harness) {
		path := h.rollout(`{"timestamp":"2000-01-01T00:00:00.000Z","type":"response_item","payload":{"type":"message","text":"MARK-prompt token_count rate_limits"}}` + "\n" +
			record(time.Now(), `"limit_id":"codex","limit_name":"MARK-name",`, part(7, 300, in(time.Hour)), "null") +
			`{"type":"event_msg","payload":{"type":"agent_message","message":"MARK-answer"}}` + "\n")
		h.stop(path)
		h.want("codex 5h 7")
		clean(t, h)
	})

	run(t, "only with the switch on", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		h.on.Store(false)
		h.stop(path)
		h.tab.Event(hook("PostToolUse", "t", path))
		h.wait(time.Minute)
		if h.opens() != 0 {
			t.Fatal("opened while off")
		}
		h.want()
		h.on.Store(true)
		h.stop(path)
		h.want("codex 5h 7")
	})

	run(t, "only Codex's events", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		claude := hook("Stop", "s", path)
		claude.Source = model.SourceClaude
		h.tab.Event(claude)
		for _, name := range []string{"UserPromptSubmit", "PreToolUse", "SessionEnd", "Interrupt", agent.EvReleased} {
			h.tab.Event(hook(name, "s", path))
		}
		h.tab.Event(hook("Stop", "s", ""))
		h.wait(time.Minute)
		if h.opens() != 0 {
			t.Fatal("opened")
		}
	})

	run(t, "only inside the sessions folder", func(t *testing.T, h *harness) {
		outside := filepath.Join(t.TempDir(), "rollout-out.jsonl")
		if err := os.WriteFile(outside, []byte(simple(99)), 0o600); err != nil {
			t.Fatal(err)
		}
		good := h.rollout(simple(7))
		beside := h.write("rollout-beside.jsonl", simple(99))
		refused := []string{
			outside, beside,
			h.write("sessions-old/rollout-b.jsonl", simple(99)),
			h.write("sessions/history.jsonl", simple(99)),
			h.write("sessions/rollout-a.json", simple(99)),
			h.write("sessions/rollout-a.jsonl.zst", simple(99)),
			h.dir + "/sessions/../rollout-beside.jsonl",
			filepath.Join(h.dir, "sessions", "rollout-missing.jsonl"),
			filepath.Join(h.dir, "sessions"),
			"sessions/2000/01/01/rollout-a.jsonl",
		}
		folder := filepath.Join(h.dir, "sessions", "rollout-folder.jsonl")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		refused = append(refused, folder)
		// Links that lead out, of a file and of a folder, and one to another name.
		for name, target := range map[string]string{
			"rollout-link.jsonl":  outside,
			"rollout-link2.jsonl": "../rollout-beside.jsonl",
			"linked":              filepath.Dir(outside),
			"rollout-named.jsonl": "history.jsonl",
		} {
			link := filepath.Join(h.dir, "sessions", name)
			if err := os.Symlink(target, link); err != nil {
				t.Skip("no links here:", err)
			}
			if name == "linked" {
				link = filepath.Join(link, "rollout-out.jsonl")
			}
			refused = append(refused, link)
		}
		for _, path := range refused {
			h.stop(path)
			if h.opens() != 0 || len(h.tab.Windows()) != 0 {
				t.Fatalf("%s was read", path)
			}
		}
		clean(t, h)

		// Without a full path of the Codex folder nothing is read.
		for _, folder := range []string{"", "relative"} {
			h.mu.Lock()
			h.folder = folder
			h.mu.Unlock()
			h.stop(good)
			if h.opens() != 0 {
				t.Fatal("opened without a folder")
			}
		}
		h.mu.Lock()
		h.folder = h.dir
		h.mu.Unlock()
		h.stop(good)
		h.want("codex 5h 7")
	})

	run(t, "a sessions folder that is a link", func(t *testing.T, h *harness) {
		elsewhere := t.TempDir()
		if err := os.Symlink(elsewhere, filepath.Join(h.dir, "sessions")); err != nil {
			t.Skip("no links here:", err)
		}
		h.stop(h.write("sessions/rollout-a.jsonl", simple(7)))
		h.want("codex 5h 7")
	})

	run(t, "only its end", func(t *testing.T, h *harness) {
		other := `{"type":"response_item","payload":{"text":"` + strings.Repeat("x", 1000) + `"}}` + "\n"
		far := strings.Repeat(other, maxTail/len(other)+1)
		h.stop(h.rollout(simple(7) + far))
		if h.opens() != 1 {
			t.Fatal(h.opens())
		}
		h.want()
		h.stop(h.rollout(far + simple(8) + other))
		h.want("codex 5h 8")
	})
}

// Rule 78, its part here: a limit is never given after its reset.
func TestRule78(t *testing.T) {
	run(t, "Claude", func(t *testing.T, h *harness) {
		h.claude(input("a", 1,
			limit("five_hour", 90, in(time.Hour)),
			limit("seven_day", 10, in(48*time.Hour)),
			limit("spend_limit", 10, in(-time.Second))))
		h.want("claude 5h 90", "claude week 10")
		h.wait(time.Hour - time.Second)
		h.want("claude 5h 90", "claude week 10")
		before := h.changes.Load()
		h.wait(time.Second)
		h.want("claude week 10")
		if got := h.changes.Load() - before; got != 1 {
			t.Fatal("OnChange at the reset:", got)
		}
		h.wait(48 * time.Hour)
		h.want()
		if got := h.changes.Load() - before; got != 2 {
			t.Fatal("OnChange at the resets:", got)
		}
	})

	run(t, "Codex", func(t *testing.T, h *harness) {
		h.stop(h.rollout(record(time.Now(), "", part(90, 300, in(time.Hour)), part(10, 10080, in(-time.Second)))))
		h.want("codex 5h 90")
		before := h.changes.Load()
		h.wait(time.Hour)
		h.want()
		if got := h.changes.Load() - before; got != 1 {
			t.Fatal("OnChange at the reset:", got)
		}
	})

	t.Run("without Run", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tab := New(Options{})
			tab.Claude([]byte(input("a", 1, limit("five_hour", 90, in(time.Hour)))))
			if len(tab.Windows()) != 1 {
				t.Fatal("none")
			}
			time.Sleep(time.Hour)
			if got := tab.Windows(); len(got) != 0 {
				t.Fatal(got)
			}
		})
	})
}

func TestClaudeReadings(t *testing.T) {
	run(t, "windows", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		h.claude(input("a", 1, limit("spend_limit", 120.4, reset), limit("seven_day", 17.5, reset), limit("five_hour", 41.5, reset)))
		at, resets := model.Ms(time.Now()), reset.Unix()*1000
		want := []model.UsageWindow{
			{Agent: "claude", Kind: "5h", Used: 42, ResetsAt: resets, At: at},
			{Agent: "claude", Kind: "week", Used: 18, ResetsAt: resets, At: at},
			{Agent: "claude", Kind: "spend", Used: 120, ResetsAt: resets, At: at},
		}
		if got := h.tab.Windows(); !slices.Equal(got, want) {
			t.Fatalf("got %+v\nwant %+v", got, want)
		}
		// A new reading replaces all of them.
		h.claude(input("a", 2, limit("seven_day", 19, reset)))
		h.want("claude week 19")
		h.claude(input("a", 3))
		h.want()
	})

	run(t, "a session with an API key", func(t *testing.T, h *harness) {
		h.claude(input("a", 1, limit("five_hour", 40, in(time.Hour))))
		h.claude(`{"session_id":"key","cost":{"total_api_duration_ms":7}}`)
		h.claude(`{"session_id":"key","rate_limits":null}`)
		h.claude(`{"session_id":"a","cost":{"total_api_duration_ms":2}}`)
		h.want("claude 5h 40")
		// Without limits nothing is noted: the duration is still news with them.
		h.claude(input("a", 2, limit("five_hour", 41, in(time.Hour))))
		h.want("claude 5h 41")
	})

	run(t, "old readings from a second session", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		idle := input("idle", 500, limit("five_hour", 10, reset))
		h.claude(idle)
		h.wait(time.Minute)
		h.claude(input("busy", 100, limit("five_hour", 40, reset)))
		at := h.tab.Windows()[0].At
		changes := h.changes.Load()
		for range 20 {
			h.wait(time.Minute)
			h.claude(idle)
		}
		h.want("claude 5h 40")
		if h.tab.Windows()[0].At != at || h.changes.Load() != changes {
			t.Fatal("an old reading counted")
		}
		// The same duration with other numbers is no new reading either.
		h.claude(input("busy", 100, limit("five_hour", 99, reset)))
		h.want("claude 5h 40")
		h.claude(input("idle", 501, limit("five_hour", 41, reset)))
		h.want("claude 5h 41")
	})

	run(t, "without the duration", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		first := input("old", -1, limit("five_hour", 10, reset))
		h.claude(first)
		h.claude(input("new", -1, limit("five_hour", 40, reset)))
		h.claude(first)
		h.want("claude 5h 40")
		h.claude(input("old", -1, limit("five_hour", 10.2, reset))) // a number changed
		h.want("claude 5h 10")
		h.claude(input("new", -1, limit("five_hour", 40, reset)))
		h.want("claude 5h 10")
		h.claude(input("new", -1, limit("five_hour", 40, reset.Add(time.Second))))
		h.want("claude 5h 40")
	})

	run(t, "many sessions", func(t *testing.T, h *harness) {
		reset := in(100 * time.Hour)
		h.claude(input("first", 1, limit("five_hour", 1, reset)))
		for i := range 2 * maxSessions {
			h.wait(time.Second)
			h.claude(input(strconv.Itoa(i)+strings.Repeat("x", 4096), 1, limit("five_hour", 2, reset)))
		}
		h.tab.mu.Lock()
		defer h.tab.mu.Unlock()
		if len(h.tab.claude) != maxSessions || h.tab.claude["first"] != nil {
			t.Fatal(len(h.tab.claude))
		}
		for id := range h.tab.claude {
			if len(id) > maxSessionID {
				t.Fatal(len(id))
			}
		}
	})
}

// The first reading of a session may be an idle one's old numbers.
func TestFirstReading(t *testing.T) {
	run(t, "after a restart", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		h.claude(input("busy", 100, limit("five_hour", 42, reset)))
		at, changes := h.tab.Windows()[0].At, h.changes.Load()
		h.wait(10 * time.Minute)
		idle := input("idle", 500, limit("five_hour", 10, reset))
		h.claude(idle)
		h.claude(idle)
		h.want("claude 5h 42")
		if h.tab.Windows()[0].At != at || h.changes.Load() != changes {
			t.Fatal("an old reading counted")
		}
		// The second reading of a session counts as before.
		h.claude(input("idle", 501, limit("five_hour", 10, reset)))
		h.want("claude 5h 10")
	})

	run(t, "after a reset", func(t *testing.T, h *harness) {
		h.claude(input("busy", 100, limit("five_hour", 42, in(time.Hour))))
		h.wait(time.Hour)
		h.want()
		h.claude(input("new", 1, limit("five_hour", 1, in(5*time.Hour))))
		h.want("claude 5h 1")
	})

	// Without Run a window stays in the table after its reset. It is not known.
	t.Run("a reset window is not known", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tab := New(Options{})
			tab.Claude([]byte(input("a", 1, limit("five_hour", 42, in(10*time.Second)))))
			time.Sleep(20 * time.Second)
			tab.Claude([]byte(input("b", 1, limit("five_hour", 1, in(30*time.Second)))))
			if got := tab.Windows(); len(got) != 1 || got[0].Used != 1 {
				t.Fatalf("%+v", got)
			}
		})
	})

	run(t, "after a restart with nothing known", func(t *testing.T, h *harness) {
		h.claude(input("idle", 500, limit("five_hour", 10, in(time.Hour)), limit("seven_day", 3, in(48*time.Hour))))
		h.want("claude 5h 10", "claude week 3")
	})

	// Only the week is known. An idle session has a 5 h window with a reset yet
	// to come, which is new to the table, and an older, lower week.
	run(t, "an idle session when only the week is known", func(t *testing.T, h *harness) {
		week := in(48 * time.Hour)
		h.claude(input("busy", 100, limit("seven_day", 20, week)))
		at, changes := h.tab.Windows()[0].At, h.changes.Load()
		h.wait(time.Minute)
		idle := input("idle", 500, limit("five_hour", 90, in(time.Hour)), limit("seven_day", 12, week))
		h.claude(idle)
		h.claude(idle)
		h.want("claude week 20")
		if h.tab.Windows()[0].At != at || h.changes.Load() != changes {
			t.Fatal("an old reading counted")
		}
		// Its second reading counts.
		h.claude(input("idle", 501, limit("five_hour", 2, in(5*time.Hour)), limit("seven_day", 21, week)))
		h.want("claude 5h 2", "claude week 21")
	})

	// What is known: 42 % of 5 hours and 20 % of the week.
	synctest.Test(t, func(t *testing.T) {
		reset, week := in(time.Hour), in(48*time.Hour)
		five := func(used float64, later time.Duration) string {
			return limit("five_hour", used, reset.Add(later))
		}
		seven := func(used float64) string { return limit("seven_day", used, week) }
		for _, c := range []struct {
			name   string
			limits []string
			taken  bool
		}{
			{"lower", []string{five(10, 0), seven(20)}, false},
			{"equal", []string{five(42, 0), seven(20)}, false},
			{"the same as shown", []string{five(42.4, 0), seven(20)}, false},
			{"higher", []string{five(43, 0), seven(20)}, true},
			{"one of two higher, the other lower", []string{five(10, 0), seven(21)}, false},
			{"later reset", []string{five(1, 61*time.Second)}, true},
			{"60 s later, lower", []string{five(10, time.Minute)}, false},
			{"60 s later, higher", []string{five(43, time.Minute)}, true},
			{"60 s earlier, higher", []string{five(43, -time.Minute)}, true},
			{"earlier reset", []string{five(99, -61*time.Second)}, false},
			{"a window not known yet, one lower", []string{five(10, 0), limit("spend_limit", 1, week)}, false},
			{"a window not known yet", []string{five(42, 0), limit("spend_limit", 1, week)}, true},
			{"one higher, the other equal", []string{five(42, 0), seven(21)}, true},
			{"one lower, the other higher", []string{five(43, 0), seven(19)}, false},
			{"the same week, a new 5 h window", []string{five(1, 5*time.Hour), seven(20)}, true},
			{"a higher week, a new 5 h window", []string{five(1, 5*time.Hour), seven(21)}, true},
			{"a lower week, a new 5 h window", []string{five(1, 5*time.Hour), seven(19)}, false},
			{"an earlier reset, the week higher", []string{five(99, -61*time.Second), seven(21)}, false},
			{"a later week reset, lower", []string{five(42, 0), limit("seven_day", 1, week.Add(61*time.Second))}, true},
			{"an earlier week reset, 5 h higher", []string{five(43, 0), limit("seven_day", 99, week.Add(-61*time.Second))}, false},
			{"only the week, higher", []string{seven(21)}, true},
			{"only the week, equal", []string{seven(20)}, false},
			{"only the week, lower", []string{seven(19)}, false},
			{"only 5 h, higher", []string{five(43, 0)}, true},
			{"5 h past its reset, the week lower", []string{limit("five_hour", 99, in(-time.Second)), seven(19)}, false},
			{"5 h past its reset, the week higher", []string{limit("five_hour", 99, in(-time.Second)), seven(21)}, true},
			{"no window", nil, false},
			{"only a window that was reset", []string{limit("five_hour", 99, in(-time.Second))}, false},
		} {
			tab := New(Options{})
			tab.Claude([]byte(input("a", 1, five(42, 0), seven(20))))
			before := tab.Windows()
			time.Sleep(time.Millisecond)
			tab.Claude([]byte(input("b", 1, c.limits...)))
			if got := !slices.Equal(tab.Windows(), before); got != c.taken {
				t.Errorf("%s: taken %v: %+v", c.name, got, tab.Windows())
			}
		}
	})
}

func TestIgnoredWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ok := in(time.Hour).Unix()
		far := in(400 * 24 * time.Hour).Unix()
		for _, c := range []struct {
			members string
			taken   bool
		}{
			{fmt.Sprintf(`{"used_percentage":0,"resets_at":%d}`, ok), true},
			{fmt.Sprintf(`{"used_percentage":1000,"resets_at":%d}`, far), true},
			{fmt.Sprintf(`{"used_percentage":1000.1,"resets_at":%d}`, ok), false},
			{fmt.Sprintf(`{"used_percentage":-0.1,"resets_at":%d}`, ok), false},
			{fmt.Sprintf(`{"used_percentage":5,"resets_at":%d}`, far+1), false},
			{fmt.Sprintf(`{"used_percentage":5,"resets_at":%d}`, time.Now().Unix()), false},
			{`{"used_percentage":5,"resets_at":1e300}`, false},
			{`{"used_percentage":1e999,"resets_at":1}`, false},
			{fmt.Sprintf(`{"resets_at":%d}`, ok), false},
			{`{"used_percentage":5}`, false},
			{fmt.Sprintf(`{"used_percentage":null,"resets_at":%d}`, ok), false},
			{fmt.Sprintf(`{"used_percentage":"5","resets_at":%d}`, ok), false},
			{`{"used_percentage":5,"resets_at":"2030-01-01T00:00:00Z"}`, false},
			{`null`, false},
			{`7`, false},
		} {
			tab := New(Options{})
			tab.Claude([]byte(input("a", 1, `"five_hour":`+c.members)))
			if got := len(tab.Windows()) == 1; got != c.taken {
				t.Errorf("%s: taken %v", c.members, got)
			}
		}
	})
}

func TestOnChange(t *testing.T) {
	run(t, "Claude", func(t *testing.T, h *harness) {
		reset := in(100 * time.Hour)
		n := 0
		send := func(used float64, changes int32) {
			t.Helper()
			n++
			h.claude(input("a", n, limit("five_hour", used, reset)))
			if got := h.changes.Load(); got != changes {
				t.Fatalf("reading %d: %d changes, want %d", n, got, changes)
			}
		}
		send(10, 1)
		send(10, 1)
		send(10.4, 1) // the same as shown
		send(11, 2)
		h.wait(5*time.Minute - time.Second)
		send(11, 2)
		if h.tab.Windows()[0].At != model.Ms(time.Now()) {
			t.Fatal("the newer time is not given")
		}
		h.wait(time.Second)
		send(11, 3)
		reset = reset.Add(time.Hour)
		send(11, 4)
	})

	run(t, "Codex", func(t *testing.T, h *harness) {
		reset := in(100 * time.Hour)
		read := func(used float64, changes int32) {
			t.Helper()
			h.stop(h.rollout(record(time.Now(), "", part(used, 300, reset), "null")))
			if got := h.changes.Load(); got != changes {
				t.Fatalf("%d changes, want %d", got, changes)
			}
		}
		read(10, 1)
		read(10, 1)
		read(11, 2)
		h.wait(5 * time.Minute)
		read(11, 3)
	})
}

func TestCodexFile(t *testing.T) {
	run(t, "other lines", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		line := func(used float64, id string) string {
			return record(time.Now(), id, part(used, 300, reset), "null")
		}
		h.stop(h.rollout(line(1, `"limit_id":"codex",`) +
			line(2, `"limit_id":"codex",`) +
			line(3, `"limit_id":"codex_other",`) +
			line(4, `"limit_id":7,`) +
			`{"timestamp":"2000-01-01T00:00:01.000Z","type":"event_msg","payload":{"type":"token_count","info":{},"rate_limits":null}}` + "\n" +
			`{"timestamp":"2000-01-01T00:00:01.000Z","type":"event_msg","payload":{"type":"agent_message","rate_limits":{},"note":"token_count"}}` + "\n" +
			`{"timestamp":"2000-01-01T00:00:01.000Z","type":"response_item","payload":{"type":"token_count","rate_limits":{}}}` + "\n" +
			"token_count {not JSON\n\n" +
			strings.TrimSuffix(line(5, ""), "}}\n"))) // half a last line
		h.want("codex 5h 2")

		for used, id := range map[float64]string{6: "", 7: `"limit_id":null,`} {
			h.wait(time.Second)
			h.stop(h.rollout(line(used, id)))
			h.want(fmt.Sprintf("codex 5h %g", used))
		}
		// A whole last line without its line break is not complete yet.
		h.wait(time.Second)
		h.stop(h.rollout(line(8, "") + strings.TrimSuffix(line(9, ""), "\n")))
		h.want("codex 5h 8")
	})

	run(t, "a line over 512 KiB", func(t *testing.T, h *harness) {
		huge := `{"type":"response_item","payload":{"output":"token_count ` + strings.Repeat("x", maxTail) + `"}}` + "\n"
		h.stop(h.rollout(simple(7)))
		h.wait(time.Second)
		h.stop(h.rollout(simple(8) + huge)) // nothing in reach: the last reading stays
		h.want("codex 5h 7")
		h.stop(h.rollout(huge + simple(9)))
		h.want("codex 5h 9")
		h.stop(h.rollout(strings.Repeat("y", 2*maxTail)))
		h.want("codex 5h 9")
		// Its beginning is out of reach, so what is left of it is not a line.
		h.wait(time.Second)
		long := strings.Replace(simple(10), `"note":"MARK-info"`, `"note":"`+strings.Repeat("z", maxTail)+`"`, 1)
		h.stop(h.rollout(long))
		h.want("codex 5h 9")
	})

	run(t, "older lines", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		h.wait(time.Minute)
		newer := time.Now()
		h.stop(h.rollout(record(newer, "", part(20, 300, reset), "null")))
		if at := h.tab.Windows()[0].At; at != model.Ms(newer) {
			t.Fatal("not the line's time:", at)
		}
		h.stop(h.rollout(record(newer.Add(-time.Second), "", part(10, 300, reset), "null")))
		h.want("codex 5h 20")
		h.stop(h.rollout(strings.Replace(record(newer, "", part(10, 300, reset), "null"), "2000-01-01T", "yesterday ", 1)))
		h.want("codex 5h 20")
		h.stop(h.rollout(record(newer.Add(time.Second), "", part(30, 300, reset), "null")))
		h.want("codex 5h 30")
		// A line without windows that can be taken leaves none.
		h.stop(h.rollout(record(newer.Add(2*time.Second), "", "null", "null")))
		h.want()
	})

	run(t, "names and order", func(t *testing.T, h *harness) {
		reset := in(time.Hour)
		n := 0
		for _, c := range []struct {
			minutes int
			kind    string
		}{
			{284, "other"}, {285, "5h"}, {300, "5h"}, {315, "5h"}, {316, "other"},
			{1440, "day"}, {1368, "day"}, {10080, "week"}, {10584, "week"},
			{43200, "month"}, {41040, "month"}, {60, "other"}, {525600, "other"},
		} {
			n++
			h.stop(h.rollout(record(time.Now(), "", part(float64(n), c.minutes, reset), "null")))
			h.want(fmt.Sprintf("codex %s %d", c.kind, n))
		}
		h.wait(time.Second)
		h.stop(h.rollout(record(time.Now(), "", part(1, 10080, reset), part(2, 300, reset))))
		h.want("codex 5h 2", "codex week 1")
		h.wait(time.Second)
		h.stop(h.rollout(record(time.Now(), "", part(1, 525600, reset), part(2, 60, reset))))
		h.want("codex other 2", "codex other 1")
		h.wait(time.Second)
		none := fmt.Sprintf(`{"used_percent":3,"window_minutes":null,"resets_at":%d}`, reset.Unix())
		h.stop(h.rollout(record(time.Now(), "", none, part(4, 43200, reset))))
		h.want("codex month 4", "codex other 3")

		// Claude's come first, each agent's shorter window first.
		h.claude(input("a", 1, limit("five_hour", 5, reset)))
		h.want("claude 5h 5", "codex month 4", "codex other 3")
	})

	run(t, "percentage", func(t *testing.T, h *harness) {
		// As 100 less Codex's own rounded "% left"; Claude's is rounded as it is.
		for _, c := range []struct {
			used  float64
			codex int
		}{{0, 0}, {0.4, 0}, {0.5, 0}, {0.6, 1}, {42.5, 42}, {42.6, 43}, {99.5, 99}, {100, 100}, {130, 130}} {
			h.wait(time.Second)
			h.stop(h.rollout(simple(c.used)))
			h.want(fmt.Sprintf("codex 5h %d", c.codex))
		}
		h.wait(time.Second)
		h.stop(h.rollout(record(time.Now(), "", part(1001, 300, in(time.Hour)),
			fmt.Sprintf(`{"used_percent":5,"window_minutes":10080,"resets_at":%d}`, in(401*24*time.Hour).Unix()))))
		h.want()
	})
}

func TestWhenCodexIsRead(t *testing.T) {
	run(t, "after Stop", func(t *testing.T, h *harness) {
		path := h.rollout("")
		h.tab.Event(hook("Stop", "s", path))
		h.wait(time.Second - time.Millisecond)
		if h.opens() != 0 {
			t.Fatal("too soon")
		}
		// What Codex writes meanwhile is read.
		h.rollout(simple(7))
		h.wait(time.Millisecond)
		if h.opens() != 1 {
			t.Fatal(h.opens())
		}
		h.want("codex 5h 7")
		h.wait(time.Hour)
		if h.opens() != 1 {
			t.Fatal("read again:", h.opens())
		}
	})

	run(t, "after tools", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		started := time.Now()
		for range 100 { // a tool every second, for 100 s
			h.tab.Event(hook("PostToolUse", "s", path))
			h.wait(time.Second)
		}
		h.wait(time.Minute)
		var after []time.Duration
		for _, at := range h.times {
			after = append(after, at.Sub(started))
		}
		if want := []time.Duration{0, 30 * time.Second, 60 * time.Second, 90 * time.Second}; !slices.Equal(after, want) {
			t.Fatal(after)
		}
	})

	run(t, "each session", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		h.tab.Event(hook("PostToolUse", "a", path))
		h.tab.Event(hook("PostToolUse", "b", path))
		h.wait(time.Second)
		if h.opens() != 2 {
			t.Fatal(h.opens())
		}
		// A turn's end is read whatever the tools did.
		h.tab.Event(hook("Stop", "a", path))
		h.tab.Event(hook("PostToolUse", "a", path))
		h.wait(time.Second)
		if h.opens() != 3 {
			t.Fatal(h.opens())
		}
		h.wait(time.Minute)
		h.tab.mu.Lock()
		defer h.tab.mu.Unlock()
		if len(h.tab.codex) != 0 {
			t.Fatal("kept:", len(h.tab.codex))
		}
	})
}

func TestClear(t *testing.T) {
	run(t, "Codex", func(t *testing.T, h *harness) {
		h.claude(input("a", 1, limit("five_hour", 5, in(time.Hour))))
		path := h.rollout(simple(7))
		h.stop(path)
		changes := h.changes.Load()
		h.tab.Clear(model.SourceCodex)
		synctest.Wait()
		h.want("claude 5h 5")
		if h.changes.Load() != changes+1 {
			t.Fatal("no OnChange")
		}
		h.tab.Clear(model.SourceCodex)
		synctest.Wait()
		if h.changes.Load() != changes+1 {
			t.Fatal("OnChange for nothing")
		}
		// The same line is news again.
		h.stop(path)
		h.want("claude 5h 5", "codex 5h 7")

		// A read that was asked for is dropped.
		h.tab.Event(hook("Stop", "s", path))
		h.tab.Clear(model.SourceCodex)
		opens := h.opens()
		h.wait(time.Minute)
		if h.opens() != opens {
			t.Fatal("read after Clear")
		}
	})

	run(t, "while the file is read", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		h.tab.open = func(root *os.Root, name string) (*os.File, error) {
			h.tab.Clear(model.SourceCodex)
			return root.Open(name)
		}
		h.stop(path)
		h.want()
	})

	run(t, "Claude", func(t *testing.T, h *harness) {
		old := input("a", 1, limit("five_hour", 5, in(time.Hour)))
		h.claude(old)
		changes := h.changes.Load()
		h.tab.Clear(model.SourceClaude)
		synctest.Wait()
		h.want()
		if h.changes.Load() != changes+1 {
			t.Fatal("no OnChange")
		}
		h.claude(old) // an idle session does not bring it back
		h.want()
		h.claude(input("a", 2, limit("five_hour", 5, in(time.Hour))))
		h.want("claude 5h 5")
	})
}

func TestConcurrent(t *testing.T) {
	run(t, "all at once", func(t *testing.T, h *harness) {
		path := h.rollout(simple(7))
		reset := in(time.Hour)
		var wg sync.WaitGroup
		for i := range 4 {
			wg.Go(func() {
				id := strconv.Itoa(i)
				for n := range 100 {
					h.tab.Claude([]byte(input(id, n, limit("five_hour", float64(n), reset))))
					h.tab.Event(hook("Stop", id, path))
					h.tab.Event(hook("PostToolUse", id, path))
					h.tab.Windows()
					time.Sleep(100 * time.Millisecond)
				}
			})
		}
		wg.Go(func() {
			for range 20 {
				h.tab.Clear(model.SourceCodex)
				time.Sleep(time.Second)
			}
		})
		wg.Wait()
		h.wait(time.Minute)
		h.stop(path)
		h.want("claude 5h 99", "codex 5h 7")
	})
}
