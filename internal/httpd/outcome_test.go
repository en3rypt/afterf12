package httpd

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

func pressOf(rid, key string) string {
	return `{"rid":"` + rid + `","keyId":"` + key + `","held":false}`
}

func askOf(rid, of string) string { return `{"rid":"` + rid + `","of":"` + of + `"}` }

func (r *rig) outcome(d device, rid, of string) model.OutcomeResponse {
	r.t.Helper()
	w := r.post(d, "/api/outcome", askOf(rid, of))
	wantOK(r.t, w)
	return decode[model.OutcomeResponse](r.t, w)
}

// Rule 167: what became of a request whose answer was lost can be asked, and one
// that has not arrived is closed, so that it does nothing if it arrives late.
func TestRule167(t *testing.T) {
	const ok = `{"status":"ok"}`

	t.Run("known", func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("iPhone")
		r.post(d, "/api/press", pressOf("p1", "k_app1")) // its answer is thrown away
		got := r.outcome(d, "o1", "p1")
		if !got.Known || !got.OK || got.Lost || string(got.Answer) != ok {
			t.Errorf("outcome %+v %s", got, got.Answer)
		}
		// A failure is told as one, with its body.
		wantError(t, r.post(d, "/api/press", pressOf("p2", "nope")), 404, "notfound", "")
		got = r.outcome(d, "o2", "p2")
		if !got.Known || got.OK || !strings.Contains(string(got.Answer), `"error":"notfound"`) {
			t.Errorf("outcome of a failure %+v %s", got, got.Answer)
		}
		if n := len(r.fake.CallsTo("OpenApp")); n != 1 {
			t.Errorf("%d calls", n)
		}
	})

	t.Run("closed", func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("iPhone")
		if got := r.outcome(d, "o1", "late"); got.Known || got.Lost || got.OK || got.Answer != nil {
			t.Errorf("outcome %+v", got)
		}
		// Asking again says the same.
		if got := r.outcome(d, "o2", "late"); got.Known || got.Lost || got.Answer != nil {
			t.Errorf("asked again %+v", got)
		}
		wantError(t, r.post(d, "/api/press", pressOf("late", "k_app1")), 410, "gone", "This came too late")
		if n := len(r.fake.CallsTo("OpenApp")); n != 0 {
			t.Errorf("%d calls", n)
		}
	})

	t.Run("only its own", func(t *testing.T) {
		r := newRig(t)
		one, two := r.addDevice("1"), r.addDevice("2")
		wantOK(t, r.post(one, "/api/press", pressOf("mine", "k_app1")))
		if got := r.outcome(two, "o1", "mine"); got.Known {
			t.Errorf("another phone was told %+v", got)
		}
		if got := r.outcome(two, "o2", "coming"); got.Known {
			t.Errorf("outcome %+v", got)
		}
		wantOK(t, r.post(one, "/api/press", pressOf("coming", "k_app1")))
		if n := len(r.fake.CallsTo("OpenApp")); n != 2 {
			t.Errorf("%d calls", n)
		}
	})

	t.Run("running", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			slow := slowApps{started: make(chan struct{}, 4), release: make(chan struct{})}
			r := newRig(t, func(d *Deps) {
				slow.Platform = d.Platform
				d.Platform = slow
			})
			d := r.addDevice("1")
			go r.post(d, "/api/press", pressOf("x", "k_app1"))
			<-slow.started

			// One that gives up is not answered with an outcome.
			req := signed(d, http.MethodPost, "/api/outcome", askOf("o1", "x"))
			ctx, cancel := context.WithCancel(req.Context())
			gaveUp := make(chan int, 1)
			go func() { gaveUp <- serve(r.phone, req.WithContext(ctx)).Code }()
			synctest.Wait()
			if len(gaveUp) != 0 {
				t.Fatal("answered while the press was running")
			}
			cancel()
			if code := <-gaveUp; code != http.StatusInternalServerError {
				t.Errorf("given up: status %d", code)
			}

			answers := make(chan string, 1)
			go func() { answers <- r.post(d, "/api/outcome", askOf("o2", "x")).Body.String() }()
			synctest.Wait()
			if len(answers) != 0 {
				t.Fatal("answered while the press was running")
			}
			close(slow.release)
			if got, want := <-answers, `{"known":true,"ok":true,"answer":`+ok+"}\n"; got != want {
				t.Errorf("answer %q, want %q", got, want)
			}
		})
	})

	t.Run("forgotten early", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			d := r.addDevice("iPhone")
			wantOK(t, r.post(d, "/api/press", pressOf("first", "k_app1")))
			for i := range 300 {
				r.phone.rate.times = nil // more requests than one phone may send in a second
				wantOK(t, r.post(d, "/api/slide", `{"rid":"s`+strconv.Itoa(i)+`","keyId":"k_slider","value":40}`))
			}
			r.phone.rate.times = nil
			if got := r.outcome(d, "o1", "first"); got.Known || !got.Lost {
				t.Errorf("a forgotten press %+v", got)
			}
			// Nothing was closed: the ID is still run.
			if got := r.outcome(d, "o2", "unseen"); got.Known || !got.Lost {
				t.Errorf("an unknown ID %+v", got)
			}
			wantOK(t, r.post(d, "/api/press", pressOf("unseen", "k_app1")))
			// Two minutes after the last was forgotten, it is certain again.
			time.Sleep(2 * time.Minute)
			if got := r.outcome(d, "o3", "never"); got.Known || got.Lost {
				t.Errorf("later %+v", got)
			}
			wantError(t, r.post(d, "/api/press", pressOf("never", "k_app1")), 410, "gone", "")
		})
	})

	t.Run("no ID", func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("iPhone")
		for i, of := range []string{"", strings.Repeat("a", 41), "o3"} {
			rid := "o" + strconv.Itoa(i+1)
			wantError(t, r.post(d, "/api/outcome", askOf(rid, of)), 400, "invalid", "The request isn't valid")
		}
		r.outcome(d, "o9", strings.Repeat("é", 40))
	})
}

// A phone is told when the program started: since then it remembers answers.
func TestHelloStart(t *testing.T) {
	started := time.UnixMilli(1_798_000_000_000)
	r := newRig(t, func(d *Deps) { d.Started = started })
	if got := r.phone.hello(model.Device{}, true).Start; got != started.UnixMilli() {
		t.Errorf("start = %d, want %d", got, started.UnixMilli())
	}
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		made := time.Now()
		time.Sleep(time.Hour)
		if got := r.phone.hello(model.Device{}, true).Start; got != made.UnixMilli() {
			t.Errorf("without one, start = %d, want %d", got, made.UnixMilli())
		}
	})
}
