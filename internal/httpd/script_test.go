package httpd

// The script keys, spec 68.3: a tap. No script runs here; the runner is a
// stand-in.

import (
	"net/http"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// busyKeys stands in for a runner: known keys, and those of them that run.
type busyKeys struct{ known, running map[string]bool }

func (b busyKeys) Press(id string) (started, known bool) {
	return b.known[id] && !b.running[id], b.known[id]
}

// A tap on a script key: it needs macros, then "Hold to run" as for any key, and
// is answered with "started" or "busy".
func TestScriptPress(t *testing.T) {
	r := newRig(t)
	keys := busyKeys{known: map[string]bool{"k_script": true, "k_script_hold": true}, running: map[string]bool{}}
	r.scripts.next = keys
	d := r.addDevice("iPhone")
	keysOnly := r.addPhone("Keys", model.MayKeys, model.MayApprove, model.MaySessions, model.MayRead)

	rid := 0
	press := func(by device, key string, held bool) (int, model.ActionResponse, string) {
		t.Helper()
		rid++
		w := r.post(by, "/api/press",
			`{"rid":"`+strconv.Itoa(rid)+`","keyId":"`+key+`","held":`+strconv.FormatBool(held)+`}`)
		if w.Code != http.StatusOK {
			return w.Code, model.ActionResponse{}, decode[model.ErrorResponse](t, w).Message
		}
		return w.Code, decode[model.ActionResponse](t, w), ""
	}
	want := func(by device, key string, held bool, code int, status, message string) {
		t.Helper()
		gotCode, got, gotMessage := press(by, key, held)
		if gotCode != code || got.Status != status || gotMessage != message || got.RunID != "" || got.Message != "" {
			t.Errorf("%s held %v: %d %+v %q, want %d %q %q", key, held, gotCode, got, gotMessage, code, status, message)
		}
	}

	// The right comes first.
	for _, held := range []bool{false, true} {
		want(keysOnly, "k_script", held, http.StatusForbidden, "", msgForbidden)
		want(keysOnly, "k_script_hold", held, http.StatusForbidden, "", msgForbidden)
	}
	want(d, "k_script_hold", false, http.StatusConflict, "", "Hold to run")
	if n := r.scripts.count(); n != 0 {
		t.Fatalf("%d taps reached the runner", n)
	}
	want(d, "k_script_hold", true, http.StatusOK, "started", "")
	want(d, "k_script", false, http.StatusOK, "started", "")
	keys.running["k_script"] = true
	want(d, "k_script", false, http.StatusOK, "busy", "")
	// A key that the runner does not have, because it was just removed.
	want(d, "k_script_big", false, http.StatusNotFound, "", "This key no longer exists")

	// The phone names a key and nothing else: a command of its own is refused.
	before := r.scripts.count()
	for _, field := range []string{`"script":"date"`, `"project":"web"`, `"text":"date"`} {
		w := r.post(d, "/api/press", `{"rid":"x`+field[1:2]+`","keyId":"k_script","held":true,`+field+`}`)
		wantError(t, w, http.StatusBadRequest, "invalid", "The request isn't valid")
	}
	if n := r.scripts.count(); n != before {
		t.Errorf("a request with more than a key reached the runner")
	}
}

// The limit of actions a second counts taps on script keys, also those that are
// answered with "busy".
func TestScriptTapsAreCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.scripts.next = busyKeys{known: map[string]bool{"k_script": true}, running: map[string]bool{"k_script": true}}
		d := r.addDevice("iPhone")
		rid := 0
		tap := func() (int, string) {
			rid++
			w := r.post(d, "/api/press", `{"rid":"`+strconv.Itoa(rid)+`","keyId":"k_script","held":false}`)
			return w.Code, w.Body.String()
		}
		for range actionsPerSecond {
			if code, body := tap(); code != http.StatusOK {
				t.Fatalf("tap %d: %d %s", rid, code, body)
			}
		}
		if code, body := tap(); code != http.StatusTooManyRequests {
			t.Errorf("one tap more: %d %s", code, body)
		}
		if n := r.scripts.count(); n != actionsPerSecond {
			t.Errorf("%d taps reached the runner", n)
		}
		time.Sleep(time.Second)
		if code, body := tap(); code != http.StatusOK {
			t.Errorf("a second later: %d %s", code, body)
		}
	})
}
