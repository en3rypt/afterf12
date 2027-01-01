package httpd

// Rule 79 (spec 65.8): no text that a phone sends reaches an agent.

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// rule79Mark is the text the phone sends. It is short enough for a request ID,
// and no payload, stored text or answer of the program holds it.
const rule79Mark = "MARK-from-the-phone"

// rule79Fields are the text fields of a request.
type rule79Fields struct {
	texts  []string // one text each
	maps   []string // texts by texts
	hidden []string // set on the Mac only; a phone that names one is refused
}

// rule79Read reads the text fields off a request's type, so that a new one is
// filled too.
func rule79Read(t *testing.T, request any) (f rule79Fields) {
	t.Helper()
	text := reflect.TypeOf("")
	for _, field := range reflect.VisibleFields(reflect.TypeOf(request)) {
		if field.Anonymous {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		kind := field.Type
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		switch {
		case name == "-":
			f.hidden = append(f.hidden, strings.ToLower(field.Name), field.Name)
		case kind.Kind() == reflect.String:
			f.texts = append(f.texts, name)
		case kind.Kind() == reflect.Map && kind.Key() == text && kind.Elem() == text:
			f.maps = append(f.maps, name)
		case kind.Kind() != reflect.Bool && kind.Kind() != reflect.Int:
			t.Fatalf("%T: whether the field %s can carry a text must be looked at", request, field.Name)
		}
	}
	return f
}

// rule79Held is a request that is waiting while the phone sends.
type rule79Held struct {
	name, address, body, session string
	question, label              string // of a question
	answers                      []map[string]any
	// after are hooks sent afterwards: what a phone's request leaves behind in
	// the program would reach the agent with one of them.
	after [][2]string // address and body
}

// rule79Situations are one request of each kind, with every answer it takes.
func rule79Situations(p *program) []rule79Held {
	allow := map[string]any{"decision": "allow", "held": true}
	always := map[string]any{"decision": "always", "held": true, "suggestion": 0}
	deny := map[string]any{"decision": "deny"}
	stop := map[string]any{"decision": "deny", "interrupt": true}
	release := map[string]any{"decision": "release"}
	answer := func(question, label string) map[string]any {
		return map[string]any{"decision": "answer", "answers": map[string]string{question: label}}
	}

	claudeAfter := [][2]string{
		{"/hook/v1/PreToolUse", p.payload(boundaryHooks, "pre-tool-bash", nil)},
		{"/hook/v1/PostToolUse", p.payload(boundaryHooks, "post-tool-bash", nil)},
		{"/hook/v1/Stop", p.payload(boundaryHooks, "stop", nil)},
	}
	claude := func(name, body string, answers ...map[string]any) rule79Held {
		return rule79Held{name: name, address: "/hook/v1/PermissionRequest", body: body,
			session: boundarySession, answers: answers, after: claudeAfter}
	}

	question := claude("a question", p.payload(boundaryHooks, "permission-question", nil),
		answer("Which framework?", "React"), deny, stop, release)
	question.question, question.label = "Which framework?", "React"

	several := claude("a question with several choices", p.payload(boundaryHooks, "permission-question",
		map[string]any{"tool_input": map[string]any{"questions": []any{map[string]any{
			"question": "Which checks?", "header": "Checks", "multiSelect": true,
			"options": []any{map[string]any{"label": "Lint"}, map[string]any{"label": "Tests"}},
		}}}}), answer("Which checks?", "Lint, Tests"), deny, stop, release)
	several.question, several.label = "Which checks?", "Lint"

	return []rule79Held{
		claude("a tool", p.payload(boundaryHooks, "permission-bash", nil), allow, always, deny, stop, release),
		claude("a plan", p.payload(boundaryHooks, "permission-plan", nil), allow, deny, stop, release),
		question,
		several,
		{name: "a Codex tool", address: "/hook/v1/codex/PermissionRequest",
			body: p.codexHook("permission-bash", nil), session: codexID,
			answers: []map[string]any{allow, deny, release},
			after: [][2]string{
				{"/hook/v1/codex/PostToolUse", p.codexHook("post-tool-bash", nil)},
				{"/hook/v1/codex/Stop", p.codexHook("stop", nil)},
			}},
	}
}

// TestRule79 fills every text field of every request a phone can send with a
// marked text, one at a time, while a request is held. The mark is in no reply
// to a hook.
func TestRule79(t *testing.T) {
	p := newProgram(t)
	// The phone that lets requests be held. Its stream is read, so that it never
	// falls behind.
	stream := p.phoneStream(p.addDevice("Phone"))
	go func() {
		for range stream.events {
		}
	}()

	// The waiting hook of the session, whose answer is plain text. Only a
	// session of Claude's has one.
	var waiting *boundaryCall
	sent := 0 // the stored prompts that reached it
	// hold sends the request of s and waits until it is held, and the waiting
	// hook of its session with it.
	hold := func(s rule79Held) (*boundaryCall, string) {
		t.Helper()
		c := p.ask(s.address, s.body, 1)
		waiting = nil
		if !strings.Contains(s.session, "/") {
			waiting = p.listen(s.session)
		}
		return c, p.pendingItems()[0].ID
	}
	// told fails if a reply to a hook holds the mark.
	told := func(what string, c *boundaryCall) string {
		t.Helper()
		code, reply := p.reply(c)
		if code != http.StatusOK {
			t.Fatalf("%s: the hook got %d %q", what, code, reply)
		}
		if strings.Contains(reply, rule79Mark) {
			t.Errorf("%s: the hook was told %s", what, reply)
		}
		return reply
	}
	// finish gives back what is still held and sends the hooks that follow.
	finish := func(what string, s rule79Held, c *boundaryCall) string {
		t.Helper()
		p.broker.ReleaseAll()
		reply := told(what, c)
		for _, hook := range s.after {
			told(what+", then "+hook[0], p.start(http.MethodPost, hook[0], hook[1], nil))
		}
		// One of the hooks above has ended the wait, if the phone didn't.
		if waiting != nil && strings.Contains(told(what+", the waiting hook", waiting), "Run the test suite") {
			sent++
		}
		return reply
	}
	// send sends body as a phone of its own, so that the request ID and the rate
	// limit of one request say nothing about the next.
	send := func(path string, body map[string]any) (int, model.ErrorResponse) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := p.post(p.addDevice("Sender"), path, string(data))
		if w.Code == http.StatusOK {
			return w.Code, model.ErrorResponse{}
		}
		return w.Code, decode[model.ErrorResponse](t, w)
	}

	// Every request with a body but pairing, which is signed otherwise.
	requests := []struct {
		path    string
		request any
		valid   func(s rule79Held, id string) []map[string]any // bodies without "rid"
	}{
		{"/api/press", model.PressRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{"keyId": "k_app1", "held": false}}
		}},
		{"/api/slide", model.SlideRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{"keyId": "k_slider", "value": 40}}
		}},
		{"/api/approval", model.ApprovalRequest{}, func(s rule79Held, id string) []map[string]any {
			var out []map[string]any
			for _, answer := range s.answers {
				body := maps.Clone(answer)
				body["id"] = id
				out = append(out, body)
			}
			return out
		}},
		{"/api/session", model.SessionRequest{}, func(s rule79Held, _ string) []map[string]any {
			return []map[string]any{
				{"sessionId": s.session, "op": "stop", "held": true},
				{"sessionId": s.session, "op": "jump", "held": false},
				{"sessionId": s.session, "op": "prompt", "promptId": "pr_test", "held": true},
				{"sessionId": s.session, "op": "ack", "held": false},
				{"sessionId": s.session, "op": "pr", "held": false},
				{"sessionId": s.session, "op": "follow", "promptId": "pr_test", "held": true},
			}
		}},
		{"/api/run/cancel", model.CancelRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{"runId": "x"}}
		}},
		{"/api/unpair", model.UnpairRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{}}
		}},
		{"/api/outcome", model.OutcomeRequest{}, func(_ rule79Held, id string) []map[string]any {
			return []map[string]any{{"of": id}}
		}},
		{"/api/push", model.PushRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{"endpoint": "https://fcm.googleapis.com/fcm/send/x",
				"p256dh": "x", "auth": "x", "done": false}}
		}},
		{"/api/push/off", model.UnpairRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{}}
		}},
		{"/api/push/test", model.UnpairRequest{}, func(rule79Held, string) []map[string]any {
			return []map[string]any{{}}
		}},
	}
	reads := []string{"/api/run", "/api/repo", "/api/talk"} // with a text in the query

	// A route added to the phone API must be added here.
	covered := append([]string{"/api/events", "/api/pair"}, reads...)
	for _, r := range requests {
		covered = append(covered, r.path)
	}
	for _, route := range phoneAPI {
		if path, _, _ := strings.Cut(route.path, "?"); !slices.Contains(covered, path) {
			t.Errorf("%s is not covered", path)
		}
	}

	situations := rule79Situations(p)
	for _, s := range situations {
		for _, r := range requests {
			fields := rule79Read(t, r.request)
			// try sends one marked body while the request of s is held. want is
			// the status it must get, or 0 for any.
			try := func(what string, at int, change func(map[string]any), want int, code, message string) {
				t.Helper()
				c, id := hold(s)
				body := maps.Clone(r.valid(s, id)[at])
				body["rid"] = "r"
				change(body)
				what = s.name + ", " + r.path + ", " + what
				status, refused := send(r.path, body)
				if want != 0 && (status != want || refused.Error != code || message != "" && refused.Message != message) {
					t.Errorf("%s: %d %+v, want %d %q %q", what, status, refused, want, code, message)
				}
				held := len(p.pendingItems())
				reply := finish(what, s, c)
				if want >= http.StatusBadRequest && (held != 1 || reply != "") {
					t.Errorf("%s: refused, but %d requests stayed held and the hook got %q", what, held, reply)
				}
			}
			for at, valid := range r.valid(s, "") {
				for _, name := range fields.texts {
					want := 0
					// The request ID is the one text that changes nothing: the
					// answer must go through, or this test would show little.
					if name == "rid" && r.path == "/api/approval" {
						want = http.StatusOK
					}
					try(name, at, func(body map[string]any) { body[name] = rule79Mark }, want, "", "")
				}
				for _, name := range fields.hidden {
					try(name, at, func(body map[string]any) { body[name] = rule79Mark },
						http.StatusBadRequest, model.ErrInvalid, msgBadRequest)
				}
				for _, name := range fields.maps {
					question, label := s.question, s.label
					if question == "" {
						question, label = "Which framework?", "React"
					}
					want, code := 0, ""
					if valid["decision"] == "answer" {
						want, code = http.StatusBadRequest, model.ErrInvalid
					}
					for _, marked := range []map[string]string{
						{question: rule79Mark},
						{rule79Mark: label},
						{question: label, rule79Mark: rule79Mark},
						{question: label + ", " + rule79Mark},
					} {
						try(name, at, func(body map[string]any) { body[name] = marked }, want, code, "")
					}
				}
			}
		}
		for _, path := range reads {
			c, _ := hold(s)
			target := path + "?id=" + rule79Mark
			serve(p.phone, signed(p.addDevice("Reader"), http.MethodGet, target, ""))
			finish(s.name+", "+target, s, c)
		}
	}

	// Pairing: the name of the new phone, and the ID of the code.
	tool := situations[0]
	fields := rule79Read(t, model.PairRequest{})
	for _, name := range fields.texts {
		c, _ := hold(tool)
		id, secret := p.offer()
		body := map[string]string{"pairId": id, "name": "x"}
		body[name] = rule79Mark
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		p.pairWith(id, secret, string(data))
		finish("pairing, "+name, tool, c)
	}

	// A follow-up did reach the waiting hooks, so their answers were checked.
	if sent == 0 {
		t.Error("no stored prompt reached a waiting hook")
	}

	// Nor is it typed: the keys that type send what is stored, and no more.
	t.Run("typing", rule79Typing)

	// The mark would be seen: a text of the Mac's own does reach the hook.
	c, id := hold(tool)
	if err := p.broker.Decide(id, model.Decision{Choice: "deny", Message: rule79Mark}); err != nil {
		t.Fatal(err)
	}
	if _, reply := p.reply(c); !strings.Contains(reply, rule79Mark) {
		t.Errorf("the mark isn't seen in %s", reply)
	}
}

// rule79Typing presses the shortcut and the text key with every text field of the
// request marked, and with fields that the request doesn't have.
func rule79Typing(t *testing.T) {
	r := newInputRig(t, true)
	stored := map[string][]any{"k_in_keys": {"cmd+p", ""}, "k_in_text": {"x", false, model.AnyApp}}
	fields := rule79Read(t, model.PressRequest{})
	send := func(body map[string]any) int {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		d := r.addPhone("Sender", model.MayType)
		return serve(r.phone, r.request(d, http.MethodPost, "/api/press", string(data))).Code
	}
	for key, args := range stored {
		valid := func() map[string]any { return map[string]any{"rid": "r", "keyId": key, "held": true} }
		for _, name := range fields.texts {
			body := valid()
			body[name] = rule79Mark
			r.fake.Reset()
			status := send(body)
			// The request ID changes nothing, and another key is none.
			want := []any(nil)
			if name == "rid" {
				want = args
			}
			calls := r.fake.Calls()
			if want == nil && (len(calls) != 0 || status == http.StatusOK) {
				t.Errorf("%s, %s marked: %d, calls %v", key, name, status, calls)
			}
			if want != nil && (len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, want)) {
				t.Errorf("%s, %s marked: %d, calls %v, want %v", key, name, status, calls, want)
			}
		}
		for _, name := range []string{"text", "keys", "app", "enter", "op"} {
			body := valid()
			body[name] = rule79Mark
			r.fake.Reset()
			if status := send(body); status != http.StatusBadRequest || len(r.fake.Calls()) != 0 {
				t.Errorf("%s with the field %s: %d, calls %v", key, name, status, r.fake.Calls())
			}
		}
	}
}
