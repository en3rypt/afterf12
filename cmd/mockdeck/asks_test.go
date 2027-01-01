package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"deck/internal/agent"
	"deck/internal/model"
)

// The names the plan gives to -ask, in its order.
var planned = strings.Fields(`agent one long one-line edit create replace notebook many nine plan web search read tool
	network permissions typing sandbox cut cut-reason cut-change hidden raw question picked several four long-question
	sentence third lines2000`)

// Every request of design/asks.json is one the program could send: what a phone
// shows of it hangs together.
func TestAsksFile(t *testing.T) {
	all, names, err := readAsks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names[:min(len(names), len(planned))], planned) {
		t.Errorf("the first names: %v", names)
	}
	if len(all) != len(names) {
		t.Errorf("%d requests for %d names", len(all), len(names))
	}
	whys := map[string]bool{}
	for name, a := range all {
		whys[a.Why] = true
		question := a.Kind == model.KindQuestion
		if a.Session == "" || a.Project == "" || a.Cwd == "" || a.Title == "" || a.Tool == "" ||
			a.Source != model.SourceClaude && a.Source != model.SourceCodex {
			t.Errorf("%s: a part is missing: %+v", name, a)
		}
		if a.Truncated != (len(a.Cut) > 0) || a.Truncated && (a.Why != "" || len(a.Always) > 0 || a.Tier != model.TierHold) {
			t.Errorf("%s: truncated %v, cut %v, why %q, tier %s", name, a.Truncated, a.Cut, a.Why, a.Tier)
		}
		if !a.Truncated && !question && a.Why == "" {
			t.Errorf("%s: no word for why", name)
		}
		switch a.Why {
		case model.WhyHarmless, model.WhyInside:
			if a.Tier != model.TierTap {
				t.Errorf("%s: %s with tier %s", name, a.Why, a.Tier)
			}
		case model.WhyPlan, model.WhySearch, "":
		default:
			if a.Tier != model.TierHold {
				t.Errorf("%s: %s with tier %s", name, a.Why, a.Tier)
			}
		}
		if a.Raw && (a.BodyKind != model.BodyJSON || a.Why != model.WhyUnknown) {
			t.Errorf("%s: raw with %s, %q", name, a.BodyKind, a.Why)
		}
		if named := strings.Count("\n"+a.Body, "\n@ "); a.BodyKind == model.BodyDiff && len(a.Files) != named ||
			a.BodyKind != model.BodyDiff && len(a.Files) != 0 {
			t.Errorf("%s: %d words for %d lines that name a file", name, len(a.Files), named)
		}
		if a.BodyKind == model.BodyJSON && !json.Valid([]byte(a.Body)) {
			t.Errorf("%s: the body is not JSON", name)
		}
		// What can be approved is whole: the program would have cut anything longer.
		if !a.Truncated && (len(a.Body) > agent.MaxShown || strings.Count(a.Body, "\n") >= agent.MaxLines) {
			t.Errorf("%s: %d bytes in %d lines", name, len(a.Body), strings.Count(a.Body, "\n")+1)
		}
		units := utf16.Encode([]rune(a.Body))
		for _, at := range a.Hidden["body"] {
			if at+1 >= len(units) || units[at] != '\\' || units[at+1] != 'u' {
				t.Errorf("%s: no written-out character at %d", name, at)
			}
		}
		if written := strings.Count(a.Body, `\u`); a.Why == model.WhyHidden && written != len(a.Hidden["body"]) {
			t.Errorf("%s: %d starts for %d written-out characters", name, len(a.Hidden["body"]), written)
		}
	}
	for _, why := range []string{
		model.WhyHarmless, model.WhyListed, model.WhySandbox, model.WhyNetwork, model.WhyInside, model.WhyOutside,
		model.WhySimple, model.WhyHidden, model.WhyWeb, model.WhySearch, model.WhyService, model.WhyPlan,
		model.WhyGrants, model.WhyUnknown, model.WhyCodex, model.WhyDotfile, model.WhyLink, model.WhySecret,
		model.WhyUnchecked,
	} {
		if !whys[why] {
			t.Errorf("no request with why %q", why)
		}
	}
	for name, lines := range map[string]int{"cut": 2000, "cut-change": 2000, "lines2000": 2000, "long": 40} {
		if got := strings.Count(all[name].Body, "\n") + 1; got != lines {
			t.Errorf("%s: %d lines", name, got)
		}
	}
	if a := all["raw-question"]; a.Kind != model.KindQuestion || !a.Raw || len(a.Questions) != 1 {
		t.Errorf("raw-question: %+v", a)
	}
}

func asking(names string) func(*mock) error { return withAsks(names, 0, false, dataDir) }

func TestAsk(t *testing.T) {
	for _, deck := range []string{"full", "design"} {
		m, phone := startedWith(t, withDeck(deck, dataDir), asking("nine,question,tap,plan"))
		o := heard(t, phone)
		items := o.approvals.Items
		if len(items) != 4 || items[0].Title != "Change 9 files" || items[1].Kind != model.KindQuestion ||
			items[2].Body != "npm test" || items[3].Kind != model.KindPlan {
			t.Fatalf("-deck %s: %+v", deck, items)
		}
		for i, a := range items {
			s := slices.IndexFunc(o.state.Sessions, func(s model.Session) bool { return s.ID == a.SessionID })
			if s < 0 || o.state.Sessions[s].Name != a.Session {
				t.Errorf("-deck %s: request %d is of no session: %s %q", deck, i, a.SessionID, a.Session)
				continue
			}
			want := model.StApproval
			if a.Kind != model.KindTool {
				want = model.StQuestion
			}
			if got := o.state.Sessions[s].Status; got != want {
				t.Errorf("-deck %s: %s is %s, want %s", deck, a.Session, got, want)
			}
			if left := a.ExpiresAt - a.CreatedAt; left != 45_000 || a.Both || !strings.HasPrefix(a.ID, "a_") {
				t.Errorf("-deck %s: %s waits %d ms, both %v", deck, a.ID, left, a.Both)
			}
		}
		// Trigger 0 brings them back.
		m.trigger("6")
		m.trigger("0")
		if got := heard(t, phone).approvals.Items; len(got) != 4 {
			t.Errorf("-deck %s: %d after a reset", deck, len(got))
		}
	}
	// -ask goes before -calm.
	_, phone := startedWith(t, withDeck("design", dataDir), withStart("on", "", ""), asking("tap"))
	if got := heard(t, phone).approvals.Items; len(got) != 1 {
		t.Errorf("with -calm: %d", len(got))
	}
	if err := withAsks("tap,nothing", 0, false, dataDir)(&mock{}); err == nil || !strings.Contains(err.Error(), "-ask takes") {
		t.Errorf("an unknown name: %v", err)
	}
}

func TestWaitAndBoth(t *testing.T) {
	m, phone := startedWith(t, withDeck("design", dataDir), withAsks("", 600, true, dataDir))
	check := func(what string) {
		t.Helper()
		o := heard(t, phone)
		for _, a := range o.approvals.Items {
			if left := a.ExpiresAt - o.hello.Now; !a.Both || left < 590_000 || left > 600_000 {
				t.Errorf("%s: %s, both %v, %d ms left", what, a.Title, a.Both, left)
			}
		}
	}
	check("at the start")
	m.trigger("1")
	check("after a trigger")

	_, short := startedWith(t, withAsks("tap", 1, false, dataDir))
	for deadline := time.Now().Add(10 * time.Second); len(heard(t, short).approvals.Items) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the request did not go")
		}
	}
	if err := withAsks("", -1, false, dataDir)(&mock{}); err == nil {
		t.Error("a wait below nothing was taken")
	}
}

// asked answers GET /api/request as device.
func asked(t *testing.T, phone *httptest.Server, device, id string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("GET", phone.URL+"/api/request?id="+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", "v1 "+device+" 0 n s")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(data))
}

// answered sends one decision about the request id as the mock's phone.
func answered(t *testing.T, phone *httptest.Server, rid, id, decision string) (int, error) {
	t.Helper()
	code, _, err := post(t, phone, "/api/approval", `{"rid":"`+rid+`","id":"`+id+`",`+decision+`}`)
	return code, err
}

// heardAs is the approvals event that device is sent.
func heardAs(t *testing.T, phone *httptest.Server, device string) model.Approvals {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", phone.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Auth", "v1 "+device+" 0 n s")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var text []byte
	buffer := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buffer)
		text = append(text, buffer[:n]...)
		if _, after, found := strings.Cut(string(text), "event: approvals\ndata: "); found {
			if data, _, whole := strings.Cut(after, "\n\n"); whole {
				var out model.Approvals
				if err := json.Unmarshal([]byte(data), &out); err != nil {
					t.Fatal(err)
				}
				return out
			}
		}
		if err != nil {
			t.Fatalf("the stream ended: %v", err)
		}
	}
}

func ids(t *testing.T, phone *httptest.Server) []string {
	t.Helper()
	var out []string
	for _, a := range heard(t, phone).approvals.Items {
		out = append(out, a.ID)
	}
	return out
}

// What became of a request, the last one and the allowed rules are told as the
// program tells them.
func TestRequestState(t *testing.T) {
	m, phone := startedWith(t, asking("tap,rules,one,one,one,one,question,cut"))
	all := ids(t, phone)
	check := func(id, want string) {
		t.Helper()
		if code, got := asked(t, phone, pairedPhone, id); code != http.StatusOK || got != want {
			t.Errorf("%s: %d %s, want %s", id, code, got, want)
		}
	}
	check(all[0], `{"state":"waits"}`)
	if code, got := asked(t, phone, pairedPhone, "a_none"); code != http.StatusNotFound ||
		got != `{"error":"notfound","message":"No such request"}` {
		t.Errorf("unknown: %d %s", code, got)
	}
	if a := heardAs(t, phone, pairedPhone); a.Last != nil || len(a.Allowed) != 0 {
		t.Errorf("at the start: %+v %v", a.Last, a.Allowed)
	}

	for i, tc := range []struct{ decision, state, choice string }{
		{`"decision":"allow"`, `{"state":"phone","choice":"allow"}`, model.LastApproved},
		{`"decision":"always","held":true,"suggestion":1`, `{"state":"phone","choice":"always"}`, model.LastApproved},
		{`"decision":"deny"`, `{"state":"phone","choice":"deny"}`, model.LastDenied},
		{`"decision":"deny","interrupt":true,"held":true`, `{"state":"phone","choice":"stop"}`, model.LastDenied},
		{`"decision":"release"`, `{"state":"handed"}`, model.LastHanded},
	} {
		if code, err := answered(t, phone, "r"+all[i], all[i], tc.decision); code != http.StatusOK {
			t.Fatalf("%s: %d %v", tc.decision, code, err)
		}
		check(all[i], tc.state)
		a := heardAs(t, phone, pairedPhone)
		if a.Last == nil || a.Last.Choice != tc.choice || a.Last.By != model.ByHere || a.Last.Title != "Run a command" {
			t.Errorf("%s: last %+v", tc.decision, a.Last)
		}
	}
	// Another phone is told neither the choice nor that it was its own.
	if _, got := asked(t, phone, otherPhone, all[0]); got != `{"state":"other"}` {
		t.Errorf("another phone: %s", got)
	}
	if a := heardAs(t, phone, otherPhone); a.Last == nil || a.Last.By != model.ByPhone {
		t.Errorf("another phone: %+v", a.Last)
	}
	rule := model.AllowedRule{Session: heard(t, phone).state.Sessions[0].ID, Label: "Read src/**"}
	if a := heardAs(t, phone, pairedPhone); len(a.Allowed) != 1 || a.Allowed[0].Label != rule.Label || a.Allowed[0].Session == "" {
		t.Errorf("allowed: %+v", a.Allowed)
	}

	// Without the right to answer, nothing of requests is told.
	m.mu.Lock()
	m.devices[0].May = model.List[string]{model.MayKeys}
	m.mu.Unlock()
	if code, _ := asked(t, phone, pairedPhone, all[0]); code != http.StatusForbidden {
		t.Errorf("without the right: %d", code)
	}
	if a := heardAs(t, phone, pairedPhone); len(a.Items) != 0 || a.Last != nil || len(a.Allowed) != 0 {
		t.Errorf("without the right: %+v", a)
	}
	m.trigger("0")
	if a := heardAs(t, phone, pairedPhone); a.Last != nil || len(a.Allowed) != 0 {
		t.Errorf("after a reset: %+v %+v", a.Last, a.Allowed)
	}
}

func TestEnd(t *testing.T) {
	for _, tc := range []struct{ how, state, choice, status string }{
		{"computer", "computer", model.LastAnswered, model.StBusy},
		{"other", "other", model.LastApproved, model.StBusy},
		{"time", "time", model.LastHanded, model.StWaiting},
		{"left", "left", model.LastHanded, model.StWaiting},
		{"gone", "gone", "", model.StBusy},
		{"ended", "ended", "", ""},
	} {
		t.Run(tc.how, func(t *testing.T) {
			t.Parallel()
			// A second request of the same session, and one of another.
			_, phone := startedWith(t, withDeck("design", dataDir), asking("rules,one,plan"), withEnd(tc.how+":1", ""))
			all := ids(t, phone) // the first stream, which starts the time
			if len(all) != 3 {
				t.Fatalf("%d requests", len(all))
			}
			began := time.Now()
			for len(ids(t, phone)) == 3 {
				if time.Since(began) > 10*time.Second {
					t.Fatal("the first request did not go")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if took := time.Since(began); took < 500*time.Millisecond {
				t.Errorf("gone after %v", took)
			}
			if _, got := asked(t, phone, pairedPhone, all[0]); got != `{"state":"`+tc.state+`"}` {
				t.Errorf("state: %s", got)
			}
			o := heard(t, phone)
			if tc.how == "ended" {
				if len(o.approvals.Items) != 1 || o.approvals.Items[0].ID != all[2] ||
					slices.ContainsFunc(o.state.Sessions, func(s model.Session) bool { return s.Name == "API refactor" }) {
					t.Errorf("the session: %d requests, %+v", len(o.approvals.Items), o.state.Sessions)
				}
			} else if len(o.approvals.Items) != 2 {
				t.Errorf("%d requests are left", len(o.approvals.Items))
			}
			switch last := o.approvals.Last; {
			case tc.choice == "" && last != nil:
				t.Errorf("last: %+v", last)
			case tc.choice != "" && (last == nil || last.Choice != tc.choice):
				t.Errorf("last: %+v, want %s", last, tc.choice)
			}
		})
	}
	for _, wrong := range []string{"now", "time:0", "time:x", "time:", "computer:-1"} {
		if err := withEnd(wrong, "")(&mock{}); err == nil {
			t.Errorf("-end %s was taken", wrong)
		}
	}
	m := &mock{}
	if err := withEnd("gone", "")(m); err != nil || m.end.after != 6*time.Second {
		t.Errorf("without a time: %v %v", m.end.after, err)
	}
	if err := withEnd("", "nobody")(&mock{}); err == nil {
		t.Error("-last nobody was taken")
	}
}

func TestLast(t *testing.T) {
	design := withDeck("design", dataDir)
	at := withNow("16:32")
	for name, tc := range map[string]struct {
		options    []func(*mock) error
		by, choice string
	}{
		"none":     {[]func(*mock) error{design, at}, "", ""},
		"phone":    {[]func(*mock) error{design, at, withEnd("", "phone")}, model.ByHere, model.LastApproved},
		"other":    {[]func(*mock) error{design, at, withEnd("", "other")}, model.ByPhone, model.LastApproved},
		"computer": {[]func(*mock) error{design, at, withEnd("", "computer")}, model.ByComputer, model.LastApproved},
		"handed":   {[]func(*mock) error{design, at, withEnd("", "handed")}, model.ByComputer, model.LastHanded},
		"calm":     {[]func(*mock) error{design, at, withStart("on", "", "")}, model.ByHere, model.LastApproved},
		// A deck where nothing ever waited has no last request.
		"calm=first": {[]func(*mock) error{design, at, withStart("first", "", "")}, "", ""},
		"calm, full": {[]func(*mock) error{withStart("on", "", "")}, "", ""},
	} {
		_, phone := startedWith(t, tc.options...)
		last := heardAs(t, phone, pairedPhone).Last
		switch {
		case tc.by == "" && last != nil:
			t.Errorf("%s: %+v", name, last)
		case tc.by != "" && (last == nil || last.By != tc.by || last.Choice != tc.choice || last.Title != "Run a command"):
			t.Errorf("%s: %+v", name, last)
		case last != nil && time.UnixMilli(last.At).Format("15:04") != "16:20":
			t.Errorf("%s: at %s", name, time.UnixMilli(last.At).Format("15:04"))
		}
	}
}

func TestAnswerCut(t *testing.T) {
	// -lose-answer: the answer is taken, and its reply is lost.
	_, phone := startedWith(t, asking("tap,one"), withAnswerCut(1, 0, false))
	all := ids(t, phone)
	if code, err := answered(t, phone, "a", all[0], `"decision":"allow"`); err == nil {
		t.Fatalf("answered: %d", code)
	}
	if _, got := asked(t, phone, pairedPhone, all[0]); got != `{"state":"phone","choice":"allow"}` {
		t.Errorf("lost: %s", got)
	}
	if code, got, err := post(t, phone, "/api/outcome", `{"rid":"o","of":"a"}`); code != http.StatusOK ||
		got != `{"known":true,"ok":true,"answer":{"status":"ok"}}` {
		t.Errorf("the outcome: %d %s %v", code, got, err)
	}
	if code, err := answered(t, phone, "b", all[1], `"decision":"deny"`); code != http.StatusOK {
		t.Errorf("the second: %d %v", code, err)
	}

	// -swallow-answer: nothing is taken.
	m, phone := startedWith(t, asking("tap"), withAnswerCut(0, 1, false))
	all = ids(t, phone)
	if code, err := answered(t, phone, "a", all[0], `"decision":"allow"`); err == nil {
		t.Fatalf("answered: %d", code)
	}
	if _, got := asked(t, phone, pairedPhone, all[0]); got != `{"state":"waits"}` {
		t.Errorf("swallowed: %s", got)
	}
	// A press is not counted with the answers.
	if code, _, err := post(t, phone, "/api/press", `{"rid":"p","keyId":"k_mic","held":false}`); code != http.StatusOK {
		t.Errorf("a press: %d %v", code, err)
	}
	m.mu.Lock()
	if m.ended.answers != 1 || m.presses != 1 {
		t.Errorf("%d answers, %d presses", m.ended.answers, m.presses)
	}
	m.mu.Unlock()

	// -refuse-answer: the next one only.
	_, phone = startedWith(t, asking("tap"), withAnswerCut(0, 0, true))
	all = ids(t, phone)
	if code, err := answered(t, phone, "a", all[0], `"decision":"allow"`); code != http.StatusInternalServerError {
		t.Errorf("refused: %d %v", code, err)
	}
	if code, err := answered(t, phone, "b", all[0], `"decision":"allow"`); code != http.StatusOK {
		t.Errorf("then: %d %v", code, err)
	}
	if err := withAnswerCut(-1, 0, false)(&mock{}); err == nil {
		t.Error("a number below nothing was taken")
	}
}
