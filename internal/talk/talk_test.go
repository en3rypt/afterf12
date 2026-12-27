package talk

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"deck/internal/agent"
	"deck/internal/model"
)

func on() bool { return true }

func ev(session string, said ...agent.Said) agent.Event {
	return agent.Event{Source: model.SourceClaude, SessionID: session, Name: "PostToolUse", Said: said}
}

func prompt(text string) agent.Said { return agent.Said{Kind: "prompt", Text: text, OK: true} }

func tool(text string) agent.Said {
	return agent.Said{Kind: "tool", Word: "Ran", Text: text, OK: true}
}

func entries(l *Log, session string) []model.TalkEntry { return l.View(session, 0).Entries }

func texts(l *Log, session string) []string {
	var out []string
	for _, e := range entries(l, session) {
		out = append(out, e.Text)
	}
	return out
}

// The part of rule 75 that is this package's: conversations exist only in memory
// and only while the switch is on, and switching off empties them at once.
func TestRule75(t *testing.T) {
	t.Run("memory only", func(t *testing.T) {
		// It imports nothing that could write a file, a log or a connection.
		allowed := []string{"slices", "strings", "sync", "time", "unicode/utf8", "deck/internal/agent", "deck/internal/model"}
		files, err := filepath.Glob("*.go")
		if err != nil || len(files) == 0 {
			t.Fatal(files, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				if path, _ := strconv.Unquote(imp.Path.Value); !slices.Contains(allowed, path) {
					t.Errorf("%s imports %s", file, path)
				}
			}
		}
	})

	t.Run("only while on", func(t *testing.T) {
		var keep atomic.Bool
		l := New(keep.Load)
		l.Event(ev("s", prompt("while off")))
		if v := l.View("s", 0); v.Kept || v.Since != 0 || len(v.Entries) != 0 {
			t.Fatalf("off: %+v", v)
		}
		keep.Store(true)
		if v := l.View("s", 0); !v.Kept || v.Since == 0 || len(v.Entries) != 0 {
			t.Fatalf("on: %+v", v)
		}
		l.Event(ev("s", prompt("while on")))
		if got := texts(l, "s"); !slices.Equal(got, []string{"while on"}) {
			t.Fatal(got)
		}
		// Even without Clear, nothing is held once it is seen to be off.
		keep.Store(false)
		l.Event(ev("s", prompt("again off")))
		if len(l.sessions) != 0 || l.bytes != 0 {
			t.Fatal("held while off")
		}
		keep.Store(true)
		if got := texts(l, "s"); got != nil {
			t.Fatal(got)
		}
	})

	t.Run("cleared at once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var keep atomic.Bool
			keep.Store(true)
			l := New(keep.Load)
			since := model.Ms(time.Now())
			l.Event(ev("a", prompt("one")))
			l.Event(ev("b", prompt("two")))
			time.Sleep(time.Minute)
			keep.Store(false)
			l.Clear()
			if len(l.sessions) != 0 || l.bytes != 0 {
				t.Fatal("still held")
			}
			time.Sleep(time.Minute)
			keep.Store(true)
			l.Clear() // switched on
			on := model.Ms(time.Now())
			time.Sleep(time.Minute)
			v := l.View("a", 0)
			if !v.Kept || len(v.Entries) != 0 || v.Since != on || v.Since == since {
				t.Fatalf("%+v, on at %d", v, on)
			}
		})
	})
}

func TestEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := model.Ms(time.Now())
		l := New(on)
		time.Sleep(time.Second)
		l.Event(ev("s",
			agent.Said{Kind: "prompt", Text: "p", OK: true},
			agent.Said{Kind: "tool", Word: "Ran", Text: "go test", OK: false},
			agent.Said{Kind: "answer", Word: "dropped", Text: "a", OK: true},
			agent.Said{Kind: "error", Text: "e"},
			agent.Said{Kind: "stop", Text: "no text"},
			agent.Said{Kind: "thought", Text: "unknown"},
		))
		at := model.Ms(time.Now())
		want := []model.TalkEntry{
			{N: start, Kind: "prompt", Text: "p", OK: true, At: at},
			{N: start + 1, Kind: "tool", Word: "Ran", Text: "go test", At: at},
			{N: start + 2, Kind: "answer", Text: "a", OK: true, At: at},
			{N: start + 3, Kind: "error", Text: "e", At: at},
			{N: start + 4, Kind: "stop", At: at},
		}
		if got := entries(l, "s"); !slices.Equal(got, want) {
			t.Fatalf("got %+v\nwant %+v", got, want)
		}
		if v := l.View("s", start+2); v.Since != start || !slices.Equal(v.Entries, want[3:]) {
			t.Fatalf("%+v", v)
		}
		if v := l.View("s", start+4); !v.Kept || len(v.Entries) != 0 {
			t.Fatalf("%+v", v)
		}
		if v := l.View("unknown", 0); !v.Kept || len(v.Entries) != 0 {
			t.Fatalf("%+v", v)
		}
		// Numbers never repeat, neither after Clear nor in another session.
		l.Clear()
		l.Event(ev("t", prompt("q")))
		if got := entries(l, "t"); len(got) != 1 || got[0].N != start+5 {
			t.Fatalf("%+v", got)
		}
	})
}

func TestLeftOut(t *testing.T) {
	l := New(on)
	sub := ev("s", prompt("of a subagent"))
	sub.AgentID = "a1"
	l.Event(sub)
	released := ev("s", prompt("released"))
	released.Name = agent.EvReleased
	l.Event(released)
	l.Event(ev("", prompt("of no session")))
	l.Event(ev("s")) // says nothing
	if len(l.sessions) != 0 {
		t.Fatalf("%d sessions", len(l.sessions))
	}
}

func TestTexts(t *testing.T) {
	const hidden = "\u202e"
	for _, c := range []struct {
		name string
		said agent.Said
		want string
		cut  bool
	}{
		{"whole", prompt(strings.Repeat("a", maxText)), strings.Repeat("a", maxText), false},
		{"one more", prompt(strings.Repeat("a", maxText+1)), strings.Repeat("a", maxText), true},
		{"very long", prompt(strings.Repeat("a", 1<<20)), strings.Repeat("a", maxText), true},
		{"whole characters", prompt("a" + strings.Repeat("é", maxText)), "a" + strings.Repeat("é", (maxText-1)/2), true},
		{"four bytes", prompt(strings.Repeat("a", maxText-3) + "😀😀"), strings.Repeat("a", maxText-3), true},
		{"tool line", tool(strings.Repeat("b", maxLine+1)), strings.Repeat("b", maxLine), true},
		{"tool line whole", tool(strings.Repeat("b", maxLine)), strings.Repeat("b", maxLine), false},
		{"hidden", prompt("rm " + hidden + "gpj.exe\x00\r\n\tok"), "rm \\u202Egpj.exe\\u0000\\u000D\n\tok", false},
		{"not UTF-8", prompt("x\xffy"), `x\uFFFDy`, false},
		// Written out first, then cut: the escape makes it too long.
		{"visible before cut", prompt(strings.Repeat("a", maxText-3) + hidden), strings.Repeat("a", maxText-3) + `\u2`, true},
		{"only hidden", prompt(strings.Repeat(hidden, maxText)), strings.Repeat(`\u202E`, maxText/6) + `\u`, true},
		{"error", agent.Said{Kind: "error", Text: strings.Repeat("c", maxText+1)}, strings.Repeat("c", maxText), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := New(on)
			l.Event(ev("s", c.said))
			got := entries(l, "s")
			if len(got) != 1 || got[0].Text != c.want || got[0].Cut != c.cut {
				t.Fatalf("%d bytes, cut %v; want %d, %v", len(got[0].Text), got[0].Cut, len(c.want), c.cut)
			}
			if !utf8.ValidString(got[0].Text) {
				t.Fatal("half a character")
			}
		})
	}
	l := New(on)
	l.Event(ev("s", agent.Said{Kind: "tool", Word: "Used" + hidden, Text: "x"}))
	if got := entries(l, "s"); got[0].Word != `Used\u202E` {
		t.Fatalf("%q", got[0].Word)
	}
}

func TestWithoutText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := model.Ms(time.Now())
		l := New(on)
		var none []agent.Said
		for _, kind := range []string{"prompt", "answer", "error"} {
			for _, text := range []string{"", " ", " \t\r\n ", strings.Repeat(" ", maxText+1)} {
				none = append(none, agent.Said{Kind: kind, Word: "word", Text: text, OK: true})
			}
		}
		for _, said := range none {
			l.Event(ev("s", said))
		}
		l.Event(ev("s", none...))
		if len(l.sessions) != 0 || l.bytes != 0 {
			t.Fatal(len(l.sessions), l.bytes)
		}
		// A tool and a stop need no text, and no number was used up.
		l.Event(ev("s", append(none, tool(""), agent.Said{Kind: "stop"}, prompt(" p "))...))
		at := model.Ms(time.Now())
		want := []model.TalkEntry{
			{N: start, Kind: "tool", Word: "Ran", OK: true, At: at},
			{N: start + 1, Kind: "stop", At: at},
			{N: start + 2, Kind: "prompt", Text: " p ", OK: true, At: at},
		}
		if got := entries(l, "s"); !slices.Equal(got, want) {
			t.Fatalf("got %+v\nwant %+v", got, want)
		}
	})
}

// numbered makes what is said from a letter per entry: t is a tool, p a prompt.
func numbered(kinds string) []agent.Said {
	var said []agent.Said
	for i, k := range kinds {
		if k == 't' {
			said = append(said, tool(strconv.Itoa(i)))
		} else {
			said = append(said, prompt(strconv.Itoa(i)))
		}
	}
	return said
}

// without returns "0" to "n-1" but the given numbers.
func without(n int, gone ...int) []string {
	var out []string
	for i := range n {
		if !slices.Contains(gone, i) {
			out = append(out, strconv.Itoa(i))
		}
	}
	return out
}

func TestEntriesLimit(t *testing.T) {
	for _, c := range []struct {
		name, kinds string
		gone        []int
	}{
		{"full", strings.Repeat("p", 50), nil},
		{"prompts: the oldest", strings.Repeat("p", 52), []int{0, 1}},
		{"25 tools: the oldest entry", strings.Repeat("p", 26) + strings.Repeat("t", 25), []int{0}},
		{"26 tools: the oldest tool", strings.Repeat("p", 25) + strings.Repeat("t", 26), []int{25}},
		// Tools go until 25 are left, then the oldest entry.
		{"both", "p" + strings.Repeat("t", 27) + strings.Repeat("p", 25), []int{0, 1, 2}},
		{"one by one", strings.Repeat("t", 40) + strings.Repeat("p", 24), []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := New(on)
			for _, said := range numbered(c.kinds) {
				l.Event(ev("s", said))
			}
			if got, want := texts(l, "s"), without(len(c.kinds), c.gone...); !slices.Equal(got, want) {
				t.Fatalf("got %v\nwant %v", got, want)
			}
		})
	}
}

func total(list []model.TalkEntry) (n int) {
	for _, e := range list {
		n += len(e.Word) + len(e.Text)
	}
	return n
}

func TestSessionBytes(t *testing.T) {
	l := New(on)
	long := strings.Repeat("a", maxText)
	for range maxSession / maxText {
		l.Event(ev("s", prompt(long)))
	}
	if got := entries(l, "s"); len(got) != 32 || total(got) != 256<<10 {
		t.Fatal(len(got), total(got))
	}
	first := entries(l, "s")[0].N
	l.Event(ev("s", prompt("x")))
	if got := entries(l, "s"); len(got) != 32 || got[0].N != first+1 || total(got) > maxSession {
		t.Fatal(len(got), got[0].N-first, total(got))
	}
}

func TestAllBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(on)
		long := strings.Repeat("a", maxText)
		fill := func(id string) {
			for range maxSession / maxText {
				l.Event(ev(id, prompt(long)))
			}
			time.Sleep(time.Second)
		}
		full := maxAll / maxSession // 32 sessions
		for i := range full {
			fill(strconv.Itoa(i))
		}
		if len(l.sessions) != full || l.bytes != 8<<20 {
			t.Fatal(len(l.sessions), l.bytes)
		}
		// The first speaks again, so the second is now silent for longest.
		l.Event(ev("0"))
		fill("new")
		if len(l.sessions) != full || l.bytes > maxAll || entries(l, "1") != nil {
			t.Fatal(len(l.sessions), l.bytes, len(entries(l, "1")))
		}
		for _, id := range []string{"0", "2", "new"} {
			if len(entries(l, id)) != 32 {
				t.Fatal(id, len(entries(l, id)))
			}
		}
	})
}

func TestSilentAndEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(on)
		l.Event(ev("quiet", prompt("q")))
		l.Event(ev("busy", prompt("b")))
		l.Event(ev("sub", prompt("s")))
		time.Sleep(11 * time.Hour)
		l.Event(ev("busy"))
		working := ev("sub")
		working.AgentID = "a1"
		l.Event(working)
		time.Sleep(time.Hour - time.Millisecond)
		if len(entries(l, "quiet")) != 1 {
			t.Fatal("removed too soon")
		}
		time.Sleep(time.Millisecond)
		if entries(l, "quiet") != nil || len(entries(l, "busy")) != 1 || len(entries(l, "sub")) != 1 {
			t.Fatal(len(l.sessions))
		}
		if l.bytes != 2 {
			t.Fatal(l.bytes)
		}

		end := agent.Event{SessionID: "busy", Name: "SessionEnd", AgentID: "a1"}
		l.Event(end)
		if len(entries(l, "busy")) != 1 {
			t.Fatal("removed by a subagent's end")
		}
		end.AgentID = ""
		l.Event(end)
		if entries(l, "busy") != nil || l.bytes != 1 {
			t.Fatal(l.bytes)
		}

		// A session that speaks after 12 hours starts anew.
		time.Sleep(12 * time.Hour)
		l.Event(ev("sub", prompt("later")))
		if got := texts(l, "sub"); !slices.Equal(got, []string{"later"}) {
			t.Fatal(got)
		}
	})
}

func TestConcurrent(t *testing.T) {
	var keep atomic.Bool
	keep.Store(true)
	l := New(keep.Load)
	var wg sync.WaitGroup
	for i := range 4 {
		id := strconv.Itoa(i)
		wg.Go(func() {
			for range 200 {
				l.Event(ev(id, prompt("p"), tool("t")))
				l.View(id, 0)
			}
		})
	}
	wg.Go(func() {
		for i := range 100 {
			keep.Store(i%2 == 0)
			l.Clear()
		}
	})
	wg.Wait()
	keep.Store(false)
	l.Clear()
	if len(l.sessions) != 0 || l.bytes != 0 {
		t.Fatal("still held")
	}
}
