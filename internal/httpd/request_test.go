package httpd

// Rule 172 at the routes: what became of a request, the last one and the allowed
// rules, told only to phones that may answer and without what was asked.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// became asks what became of a request, signed by d.
func (r *rig) became(d device, id string) *httptest.ResponseRecorder {
	return serve(r.phone, signed(d, http.MethodGet, "/api/request?id="+id, ""))
}

// ruled is rig.hook for a command that may be allowed for good, by a rule for
// rule.
func (r *rig) ruled(folder, command, reason, rule string) *held {
	r.t.Helper()
	body, err := json.Marshal(map[string]any{
		"session_id":      "11111111-1111-4111-8111-111111111111",
		"cwd":             folder,
		"hook_event_name": "PermissionRequest",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": command, "description": reason},
		"permission_suggestions": []any{map[string]any{
			"type": "addRules", "behavior": "allow", "destination": "session",
			"rules": []any{map[string]any{"toolName": "Bash", "ruleContent": rule}},
		}},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return r.send("PermissionRequest", string(body))
}

// send hands a hook to the admin server, and for a permission request waits
// until it is pending.
func (r *rig) send(event, body string) *held {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req := adminRequest(http.MethodPost, "/hook/v1/"+event, body)
	local := req.Context().Value(http.LocalAddrContextKey)
	req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, local))
	req.Header.Set("X-Deck-Hook", r.store.HookToken())
	h := &held{answer: httptest.NewRecorder(), done: make(chan struct{})}
	go func() {
		defer close(h.done)
		r.admin.ServeHTTP(h.answer, req)
	}()
	r.t.Cleanup(func() {
		cancel()
		<-h.done
	})
	if event != "PermissionRequest" {
		<-h.done
		return h
	}
	select {
	case h.approval = <-r.pending:
	case <-h.done:
		r.t.Fatalf("the hook was answered at once: %d %s", h.answer.Code, h.answer.Body)
	}
	return h
}

// nextList reads the stream up to its next list of requests.
func nextList(t *testing.T, s *stream) (model.Approvals, string) {
	t.Helper()
	for {
		if e := s.next(t); e.name == model.EvApprovals {
			return approvalsOf(t, e), e.data
		}
	}
}

func TestRule172(t *testing.T) {
	const (
		folder  = "/marker-folder"
		command = "marker-command"
		reason  = "marker-reason"
		session = "11111111-1111-4111-8111-111111111111"
	)
	r := newRig(t)
	one, two := r.addDevice("1"), r.addDevice("2")
	looks := r.addPhone("3", model.MayKeys, model.MaySessions)
	s := server(t, r.phone)
	streams := []*stream{openStream(t, s, one).ready(t), openStream(t, s, two).ready(t), openStream(t, s, looks).ready(t)}
	lists := func(of []*stream) (out []model.Approvals, data []string) {
		for _, st := range of {
			list, raw := nextList(t, st)
			out, data = append(out, list), append(data, raw)
		}
		return out, data
	}

	h := r.ruled(folder, command, reason, "make it")
	id := h.approval.ID
	got, _ := lists(streams)
	if len(got[0].Items) != 1 || got[0].Last != nil || got[0].Allowed != nil || len(got[2].Items) != 0 {
		t.Fatalf("while it waits: %+v", got)
	}
	// Who may answer is told, and nobody else.
	if w := r.became(one, id); w.Code != http.StatusOK || w.Body.String() != `{"state":"waits"}`+"\n" {
		t.Errorf("while it waits: %d %s", w.Code, w.Body)
	}
	for _, unknown := range []string{"nope", ""} {
		wantError(t, r.became(one, unknown), http.StatusNotFound, "notfound", "No such request")
	}
	wantError(t, r.became(looks, id), http.StatusForbidden, "forbidden", "")
	wantError(t, r.became(looks, "nope"), http.StatusForbidden, "forbidden", "")

	wantOK(t, r.post(one, "/api/approval", `{"rid":"1","id":"`+id+`","decision":"always","held":true,"suggestion":0}`))
	<-h.done
	got, data := lists(streams)
	rule := model.AllowedRule{Session: session, Label: "make it"}
	for i, by := range []string{"here", "phone"} {
		last := got[i].Last
		if last == nil || last.Title != "Run a command" || last.By != by || last.Choice != "approved" || last.At == 0 {
			t.Errorf("phone %d: last %+v", i+1, last)
		}
		if !slices.Equal(got[i].Allowed, []model.AllowedRule{rule}) {
			t.Errorf("phone %d: allowed %+v", i+1, got[i].Allowed)
		}
	}
	if strings.Contains(data[2], `"last"`) || strings.Contains(data[2], `"allowed"`) || strings.Contains(data[2], "make it") {
		t.Errorf("without the right: %s", data[2])
	}
	told := r.became(one, id).Body.String() + r.became(two, id).Body.String()
	if want := `{"state":"phone","choice":"always"}` + "\n" + `{"state":"other"}` + "\n"; told != want {
		t.Errorf("told %q, want %q", told, want)
	}
	for i := range 2 {
		last, err := json.Marshal(got[i].Last)
		if err != nil || strings.Contains(string(last), "marker") || strings.Contains(string(last), "Bash") {
			t.Errorf("the last one: %s %v", last, err)
		}
	}

	// A session that ends takes its rules, with no request to change the list.
	// The state is what wakes the stream, as the session table does it.
	r.send("SessionEnd", `{"session_id":"`+session+`","cwd":"/w","hook_event_name":"SessionEnd"}`)
	r.hub.Update(func(state *model.State) { state.Front = "x" })
	got, _ = lists(streams[:2])
	for i := range got {
		if got[i].Allowed != nil || got[i].Last == nil {
			t.Errorf("phone %d after the end: %+v", i+1, got[i])
		}
	}

	// A phone that stops a session has answered what it asked.
	h = r.ruled(folder, command, reason, "make it")
	wantOK(t, r.post(one, "/api/session", `{"rid":"2","sessionId":"`+session+`","op":"stop","held":true}`))
	<-h.done
	told = r.became(one, h.approval.ID).Body.String() + r.became(two, h.approval.ID).Body.String()
	if want := `{"state":"phone","choice":"stop"}` + "\n" + `{"state":"other"}` + "\n"; told != want {
		t.Errorf("after a stop: %q, want %q", told, want)
	}

	// A removed phone's answer is another phone's.
	if err := r.store.DeleteDevice(one.id); err != nil {
		t.Fatal(err)
	}
	if got := r.became(two, h.approval.ID).Body.String(); got != `{"state":"other"}`+"\n" {
		t.Errorf("of a removed phone: %s", got)
	}
	if last := r.broker.Last(two.id); last.By != "phone" {
		t.Errorf("of a removed phone, the last one: %+v", last)
	}
	wantError(t, r.became(one, h.approval.ID), http.StatusUnauthorized, "auth", "")

	// Nothing of what was asked is logged. The line of a hook names the session
	// and the tool, as it always has.
	for _, marker := range []string{folder, command, reason, "make it"} {
		if strings.Contains(r.log.String(), marker) {
			t.Errorf("the log holds %q", marker)
		}
	}
}

// The parts that are added leave the requests byte for byte, and an event with
// nothing to add as it was.
func TestWithMore(t *testing.T) {
	data := []byte(`{"rev":3,"items":[{"id":"a","body":"<x> & é"}]}`)
	if got, err := withMore(data, model.Approvals{}); err != nil || string(got) != string(data) {
		t.Errorf("nothing to add: %s %v", got, err)
	}
	// As the hub encodes it.
	items, err := json.Marshal(struct {
		Rev   int               `json:"rev"`
		Items []json.RawMessage `json:"items"`
	}{3, []json.RawMessage{json.RawMessage(`{"id":"a","body":"\u003cx\u003e"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := withMore(items, model.Approvals{
		Last:    &model.LastRequest{At: 1, Title: "Question", By: "computer", Choice: "handed"},
		Allowed: model.List[model.AllowedRule]{{Session: "s", Label: "ls"}},
	})
	want := `{"rev":3,"items":[{"id":"a","body":"\u003cx\u003e"}],` +
		`"last":{"at":1,"title":"Question","by":"computer","choice":"handed"},"allowed":[{"session":"s","label":"ls"}]}`
	if err != nil || string(got) != want {
		t.Errorf("got %s %v\nwant %s", got, err, want)
	}
}
