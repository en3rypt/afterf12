package httpd

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// paired pairs a phone with a scanned or a typed code, as a phone does, and
// returns it with the key that the computer keeps for it.
func (r *rig) paired(typed bool) device {
	r.t.Helper()
	var id string
	var secret []byte
	if typed {
		w := r.editor("POST", "/admin/pair", `{"may":[],"typed":true}`)
		wantOK(r.t, w)
		offer := decode[model.PairOffer](r.t, w)
		id, secret = offer.PairID, typedSecret(r.t, offer.Code)
	} else {
		id, secret = r.offer()
	}
	status, body := r.pairWith(id, secret, pairBody(id, "Phone"))
	if status != http.StatusOK {
		r.t.Fatalf("pair: %d %s", status, body)
	}
	devices := r.store.Devices()
	made := devices[len(devices)-1]
	key, ok := r.store.DeviceKey(made.ID)
	if !ok {
		r.t.Fatal("no key")
	}
	return device{id: made.ID, key: key}
}

// open opens the stream of d and returns how to close it.
func (r *rig) open(d device) func() {
	ctx, cancel := context.WithCancel(context.Background())
	req := signed(d, "GET", "/api/events", "")
	local := req.Context().Value(http.LocalAddrContextKey)
	req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, local))
	w := &flushWriter{header: http.Header{}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.phone.ServeHTTP(w, req)
	}()
	synctest.Wait()
	if !strings.Contains(w.body.String(), "event: hello") {
		r.t.Fatalf("no stream: %s", w.body.String())
	}
	return func() {
		cancel()
		<-done
	}
}

// listed are the IDs of the paired phones.
func (r *rig) listed() []string {
	var ids []string
	for _, d := range r.store.Devices() {
		ids = append(ids, d.ID)
	}
	return ids
}

// abandoned are the notes of phones that were not taken up. Such a note holds
// nothing but what happened and when.
func (r *rig) abandoned() []recent.Arrival {
	r.t.Helper()
	var notes []recent.Arrival
	for _, a := range r.arrivals() {
		if a.What != recent.Abandoned {
			continue
		}
		if a.Device != "" || a.Made != 0 {
			r.t.Errorf("the note is %+v", a)
		}
		notes = append(notes, a)
	}
	return notes
}

// A pairing whose phone opens no stream within two minutes is undone, whether
// the code was scanned or typed: its answer may never have arrived.
func TestPairingNotTakenUp(t *testing.T) {
	for name, typed := range map[string]bool{"scanned": false, "typed": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				d := r.paired(typed)
				time.Sleep(2*time.Minute - time.Millisecond)
				synctest.Wait()
				if got := r.listed(); !slices.Equal(got, []string{d.id}) {
					t.Fatalf("before two minutes: %v", got)
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if got := r.listed(); len(got) != 0 {
					t.Fatalf("after two minutes: %v", got)
				}
				if got := r.abandoned(); len(got) != 1 {
					t.Errorf("noted: %v", got)
				}
				// The phone, had it the key, is a removed one now.
				wantError(t, r.post(d, "/api/outcome", `{"rid":"1","of":"2"}`), 401, "auth", msgNotPaired)
				if log := r.log.String(); !strings.Contains(log, "its pairing was not taken up") || strings.Contains(log, "name=") {
					t.Errorf("the log says %s", log)
				}
			})
		})
	}
}

// A phone that has opened its stream once stays, also after the stream is gone.
func TestPairingTakenUp(t *testing.T) {
	for name, typed := range map[string]bool{"scanned": false, "typed": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				d := r.paired(typed)
				time.Sleep(2*time.Minute - time.Second)
				r.open(d)()
				time.Sleep(time.Hour)
				synctest.Wait()
				if got := r.listed(); !slices.Equal(got, []string{d.id}) {
					t.Errorf("listed: %v", got)
				}
				if got := r.abandoned(); len(got) != 0 {
					t.Errorf("noted: %v", got)
				}
			})
		})
	}
}

// Each pairing waits for its own phone: a second one neither undoes the first
// nor gives it more time.
func TestPairingSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		first := r.paired(false)
		done := r.open(first)
		r.paired(true) // not taken up
		time.Sleep(time.Hour)
		synctest.Wait()
		done()
		if got := r.listed(); !slices.Equal(got, []string{first.id}) {
			t.Errorf("a taken up pairing and a second one: %v", got)
		}

		third := r.paired(false) // not taken up
		time.Sleep(time.Minute)
		fourth := r.paired(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.listed(); !slices.Equal(got, []string{first.id, fourth.id}) {
			t.Errorf("at two minutes of the third: %v (third %s)", got, third.id)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.listed(); !slices.Equal(got, []string{first.id}) {
			t.Errorf("at two minutes of the fourth: %v", got)
		}
	})
}

// A phone that was removed meanwhile, here by itself, is not noted again.
func TestPairingRemovedMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := r.paired(false)
		wantOK(t, r.post(d, "/api/unpair", `{"rid":"1"}`))
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := r.abandoned(); len(got) != 0 {
			t.Errorf("noted: %v", got)
		}
	})
}

// A phone that paired again ends its former pairing. If that one is gone
// already, the answer is that of any unknown phone, and the editor's help is not
// told of a removed phone that tried: it would say so beside the new pairing.
func TestFormerPairingGone(t *testing.T) {
	r := newRig(t)
	gone := r.addDevice("Former")
	wantOK(t, r.post(gone, "/api/unpair", `{"rid":"1"}`))
	removed := func() int {
		n := 0
		for _, a := range r.arrivals() {
			if a.What == recent.Removed {
				n++
			}
		}
		return n
	}
	wantError(t, r.post(gone, "/api/unpair", `{"rid":"2"}`), 401, "auth", msgNotPaired)
	if n := removed(); n != 0 {
		t.Errorf("%d notes of a removed phone after its unpair", n)
	}
	wantError(t, r.post(gone, "/api/press", `{"rid":"3","keyId":"k_app1","held":false}`), 401, "auth", msgNotPaired)
	if n := removed(); n != 1 {
		t.Errorf("%d notes of a removed phone after a press, want 1", n)
	}
}
