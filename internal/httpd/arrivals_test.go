package httpd

// The code that can be typed, and what the computer remembers of phones for the
// editor.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// typedSecret is the secret a phone has once its code is typed: 26 letters and
// digits without I, L, O and U, whose last 2 bits are over.
func typedSecret(t *testing.T, code string) []byte {
	t.Helper()
	const letters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	plain := strings.ReplaceAll(code, "-", "")
	if len(plain) != 26 {
		t.Fatalf("a code of %d characters", len(plain))
	}
	var secret []byte
	bits, have := 0, 0
	for _, c := range plain {
		v := strings.IndexRune(letters, c)
		if v < 0 {
			t.Fatal("a letter that is not of the alphabet")
		}
		bits, have = bits<<5|v, have+5
		if have >= 8 {
			have -= 8
			secret = append(secret, byte(bits>>have))
			bits &= 1<<have - 1
		}
	}
	return secret
}

// typedID is the offer's ID as a phone works it out from the secret.
func typedID(secret []byte) string {
	sum := sha256.Sum256(append([]byte("afterf12-pair-id-v1\n"), secret...))
	return "p_" + hex.EncodeToString(sum[:])[:20]
}

// Rule 142: a typed code is as strong as the picture: 128 random bits, one
// phone, one live code. It isn't given while a certificate is being set up.
func TestRule142(t *testing.T) {
	own := newOwn(t, lanIP)
	base := "http://" + phoneHost
	r := newRig(t, withOwn(own), func(d *Deps) {
		d.PhoneURL = func() (string, error) { return base, nil }
	})
	offer := func(body string) model.PairOffer {
		t.Helper()
		w := r.editor("POST", "/admin/pair", body)
		wantOK(t, w)
		return decode[model.PairOffer](t, w)
	}
	lives := func(o model.PairOffer, life time.Duration) {
		t.Helper()
		if until := time.Until(time.UnixMilli(o.ExpiresAt)); until < life-time.Minute || until > life {
			t.Errorf("expires in %v, want %v", until, life)
		}
	}
	pair := func(id string, secret []byte) string {
		t.Helper()
		status, data := r.pairWith(id, secret, pairBody(id, "Phone"))
		if status != http.StatusOK {
			t.Fatalf("pair: %d %s", status, data)
		}
		var made model.PairResponse
		if err := json.Unmarshal(data, &made); err != nil {
			t.Fatal(err)
		}
		return made.DeviceID
	}

	// Without typed there is nothing to type, for the 2 minutes of a picture.
	for _, body := range []string{`{"may":["keys"]}`, `{"may":["keys"],"typed":false}`} {
		plain := offer(body)
		if plain.Code != "" || plain.Address != "" {
			t.Errorf("%s: a code to type", body)
		}
		lives(plain, 2*time.Minute)
	}

	// What is typed is the secret of the picture, and names the same offer.
	typed := offer(`{"may":["keys"],"typed":true}`)
	lives(typed, 5*time.Minute)
	secret := typedSecret(t, typed.Code)
	_, pictured, _ := strings.Cut(typed.URL, "#p="+typed.PairID+".")
	if pictured != base64.RawURLEncoding.EncodeToString(secret) {
		t.Fatal("the code is not the secret of the picture")
	}
	if typed.PairID != typedID(secret) {
		t.Fatal("the offer's ID does not follow from the secret")
	}
	if typed.Address != phoneHost {
		t.Errorf("address = %q", typed.Address)
	}
	// The phone that types has the secret alone, and sends the same signed
	// request as after the picture.
	id := typedID(secret)
	phone := pair(id, secret)
	if got := r.store.May(phone); !slices.Equal(got, model.List[string]{"keys"}) {
		t.Errorf("may = %v", got)
	}
	if status, _ := r.pairWith(id, secret, pairBody(id, "Second")); status != http.StatusUnauthorized {
		t.Errorf("a second phone: status %d", status)
	}

	// An encrypted address keeps its scheme, which the phone has to know.
	base = "https://" + lanIP + ":47803"
	if got := offer(`{"may":[],"typed":true}`).Address; got != base {
		t.Errorf("encrypted address = %q", got)
	}
	base = "http://" + phoneHost

	// While a certificate is being set up, or its setup page is open, only the
	// picture works, and nothing changes for a code that is refused.
	const scan = "Scan the code while the certificate is being set up"
	last := offer(`{"may":[]}`)
	for _, view := range []model.OwnView{
		{State: "setup"}, {State: "setup", Setup: &model.OwnSetup{}}, {State: "on", Setup: &model.OwnSetup{}},
	} {
		own.view = view
		wantError(t, r.editor("POST", "/admin/pair", `{"may":[],"typed":true}`),
			http.StatusUnprocessableEntity, "invalid", scan)
		if status, _ := r.pairing.Status(last.PairID); status != "waiting" {
			t.Errorf("the earlier code is %s: a new one was made", status)
		}
		last = offer(`{"may":[]}`)
	}
	own.view = model.OwnView{State: "off"}
	offer(`{"may":[],"typed":true}`)

	// Without a body the phone can press nothing.
	bare := offer("")
	_, encoded, _ := strings.Cut(bare.URL, "#p="+bare.PairID+".")
	bareSecret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	bareID := pair(bare.PairID, bareSecret)
	if got := r.store.May(bareID); len(got) != 0 {
		t.Errorf("without a body the phone may %v", got)
	}
	key, ok := r.store.DeviceKey(bareID)
	if !ok {
		t.Fatal("no key")
	}
	wantError(t, r.post(device{bareID, key}, "/api/press", `{"rid":"r1","keyId":"k_app1","held":false}`),
		http.StatusForbidden, "forbidden", "")
	if calls := r.fake.Calls(); len(calls) != 0 {
		t.Errorf("calls = %v", calls)
	}

	// Neither the code nor the ID is logged.
	written := r.log.String()
	if !strings.Contains(written, "phone paired") {
		t.Fatal("the log is not in use")
	}
	forms := append(secretForms(secret), typed.Code, strings.ReplaceAll(typed.Code, "-", ""), typed.PairID, typed.URL)
	for i, form := range forms {
		if strings.Contains(written, form) {
			t.Errorf("the log holds the code or its ID, form %d", i)
		}
	}
}

// Rule 142: a code that was typed before a certificate is set up ends when the
// setup begins, as the phone could send it to a false setup page. A picture's
// code stays.
func TestRule142TypedEndsAtSetup(t *testing.T) {
	own := newOwn(t, lanIP)
	r := newRig(t, withOwn(own), func(d *Deps) {
		d.PhoneURL = func() (string, error) { return "http://" + phoneHost, nil }
	})
	offer := func(body string) model.PairOffer {
		t.Helper()
		w := r.editor("POST", "/admin/pair", body)
		wantOK(t, w)
		return decode[model.PairOffer](t, w)
	}
	// act does an action of the certificate, after which it is as view says.
	act := func(do string, view model.OwnView) {
		t.Helper()
		own.view = view
		wantOK(t, r.editor("POST", "/admin/own", `{"do":"`+do+`"}`))
	}
	pair := func(id string, secret []byte) *httptest.ResponseRecorder {
		req := phoneRequest("POST", "/api/pair", pairBody(id, "Phone"))
		req.Header.Set("X-Deck-Auth",
			signature(id, secret, "POST", "/api/pair", pairBody(id, "Phone"), time.Now()))
		return serve(r.phone, req)
	}
	told := func(w *httptest.ResponseRecorder) string { return fmt.Sprint(w.Code, w.Header(), w.Body.String()) }
	setup := model.OwnView{State: "setup", Setup: &model.OwnSetup{}}

	// What any code that has run out is told.
	old, oldSecret := r.offer()
	r.offer() // ends the one before
	expired := pair(old, oldSecret)
	wantError(t, expired, http.StatusUnauthorized, "auth", msgNotPaired)

	// An action after which no setup is open leaves the typed code.
	typed := offer(`{"may":[],"typed":true}`)
	act("dismiss", model.OwnView{State: "off"})
	if status, _ := r.pairing.Status(typed.PairID); status != "waiting" {
		t.Fatalf("without a setup the typed code is %s", status)
	}

	act("prepare", setup)
	got := pair(typed.PairID, typedSecret(t, typed.Code))
	if told(got) != told(expired) {
		t.Errorf("a typed code after the setup began: %s, an expired one: %s", told(got), told(expired))
	}
	if newest := r.arrivals()[0]; newest.What != "expired" || newest.Made == 0 {
		t.Errorf("arrival = %+v", newest)
	}

	// The picture opens the encrypted address itself, so its code still pairs.
	act("cancel", model.OwnView{State: "off"})
	pictured := offer(`{"may":[]}`)
	_, encoded, _ := strings.Cut(pictured.URL, "#p="+pictured.PairID+".")
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	act("prepare", setup)
	wantOK(t, pair(pictured.PairID, secret))
}

// Rule 142: a setup that begins while a code to type is being made ends that
// code too.
func TestRule142SetupBeginsWhileACodeIsMade(t *testing.T) {
	own := newOwn(t, lanIP)
	r := newRig(t, withOwn(own), func(d *Deps) {
		// The setup lands between the first look and the making of the code.
		d.PhoneURL = func() (string, error) {
			own.view = model.OwnView{State: "setup", Setup: &model.OwnSetup{}}
			return "http://" + phoneHost, nil
		}
	})

	w := r.editor("POST", "/admin/pair", `{"may":[],"typed":true}`)
	wantError(t, w, http.StatusUnprocessableEntity, "invalid", msgScanCode)
	if strings.Contains(w.Body.String(), `"code"`) {
		t.Error("the refusal holds a code")
	}
	// A refusal names no offer, so the newest is read from the Pairing itself.
	offers := reflect.ValueOf(r.pairing).Elem().FieldByName("offers")
	if offers.Len() != 1 {
		t.Fatalf("%d offers: the code was not refused after it was made", offers.Len())
	}
	newest := offers.Index(0).Elem().FieldByName("id").String()
	if status, _ := r.pairing.Status(newest); status == "waiting" {
		t.Error("the refused code can still be used")
	}

	// A picture's code is given all the same.
	own.view = model.OwnView{State: "off"}
	w = r.editor("POST", "/admin/pair", `{"may":[]}`)
	wantOK(t, w)
	pictured := decode[model.PairOffer](t, w)
	if pictured.QR == "" || pictured.Code != "" {
		t.Error("no picture's code alone")
	}
	if status, _ := r.pairing.Status(pictured.PairID); status != "waiting" {
		t.Errorf("the picture's code is %s", status)
	}
}

// arrivals is what the editor is told of the phones.
func (r *rig) arrivals() []recent.Arrival {
	r.t.Helper()
	w := r.editor("GET", "/admin/arrivals", "")
	wantOK(r.t, w)
	return decode[[]recent.Arrival](r.t, w)
}

// Rule 143: why a pairing was refused is shown on the computer only, and is kept
// without the network address, in memory.
func TestRule143(t *testing.T) {
	const (
		markedFrom  = "192.168.0.77:50123"
		markedName  = "marker-browser-name"
		markedCode  = "p_markercode000000000"
		markedPhone = "d_markerphone00000"
	)
	markedSecret := []byte("marked-secret-16")
	r := newRig(t)
	captureLog(t, r.log)
	// from sends req as a phone with a marked address and browser.
	from := func(req *http.Request) *httptest.ResponseRecorder {
		req.RemoteAddr = markedFrom
		req.Header.Set("User-Agent", markedName)
		return serve(r.phone, req)
	}
	sign := func(id string, key []byte, method, path, body string, at time.Time) *httptest.ResponseRecorder {
		req := phoneRequest(method, path, body)
		req.Header.Set("X-Deck-Auth", signature(id, key, method, path, body, at))
		return from(req)
	}
	pair := func(id string, secret []byte) *httptest.ResponseRecorder {
		return sign(id, secret, "POST", "/api/pair", pairBody(id, "Phone"), time.Now())
	}
	// newest checks what the latest arrival says. made says whether it names when
	// a code was made.
	count := 0
	newest := func(what, device string, made bool) {
		t.Helper()
		count++
		got := r.arrivals()
		if len(got) != count {
			t.Fatalf("after %q: %d arrivals, want %d: %+v", what, len(got), count, got)
		}
		a := got[0]
		if a.What != what || a.Device != device || (a.Made != 0) != made {
			t.Errorf("arrival = %+v, want %q of %q, made %v", a, what, device, made)
		}
		if since := time.Since(time.UnixMilli(a.At)); since < -time.Second || since > time.Minute {
			t.Errorf("%q: at %v ago", what, since)
		}
		if a.Made != 0 && (a.Made > a.At || a.At-a.Made > time.Minute.Milliseconds()) {
			t.Errorf("%q: made %d, at %d", what, a.Made, a.At)
		}
	}
	if got := r.arrivals(); len(got) != 0 {
		t.Fatalf("at the start: %+v", got)
	}

	// The page is noted; what the help guide asks itself is not.
	wantOK(t, from(phoneRequest("GET", "/", "")))
	newest("page", "", false)
	wantOK(t, from(phoneRequest("GET", "/ping", "")))
	wantOK(t, from(phoneRequest("GET", "/s/phone/app.js", "")))
	if got := r.arrivals(); len(got) != 1 {
		t.Errorf("after /ping and a file: %+v", got)
	}

	// A code that ran out, one that was used and one that is not known.
	expired, expiredSecret := r.offer()
	used, usedSecret := r.offer() // ends the one before
	answers := []*httptest.ResponseRecorder{pair(expired, expiredSecret)}
	newest("expired", "", true)
	wantOK(t, pair(used, usedSecret))
	phoneID := r.store.Devices()[0].ID
	newest("paired", phoneID, true)
	answers = append(answers, pair(used, usedSecret))
	newest("used", "", true)
	answers = append(answers, pair(markedCode, markedSecret))
	newest("unknown", "", false)
	// The phone gets the same answer for each, byte for byte.
	told := func(w *httptest.ResponseRecorder) string { return fmt.Sprint(w.Code, w.Header(), w.Body.String()) }
	wantError(t, answers[0], http.StatusUnauthorized, "auth", msgNotPaired)
	for i, w := range answers[1:] {
		if told(w) != told(answers[0]) {
			t.Errorf("answer %d differs: %s, the first: %s", i+1, told(w), told(answers[0]))
		}
	}

	// A wrong clock, of a paired phone and of one that pairs.
	d := r.addDevice("iPhone")
	old := time.Now().Add(-time.Hour)
	wantError(t, sign(d.id, d.key, "GET", "/api/events", "", old), http.StatusUnauthorized, "clock", "")
	newest("clock", d.id, false)
	live, liveSecret := r.offer()
	wantError(t, sign(live, liveSecret, "POST", "/api/pair", pairBody(live, "Late"), old),
		http.StatusUnauthorized, "clock", "")
	newest("clock", "", true)

	// A phone that was removed. Its ID is not known any more, so none is kept.
	wantError(t, sign(markedPhone, markedSecret, "GET", "/api/events", "", time.Now()),
		http.StatusUnauthorized, "auth", msgNotPaired)
	newest("removed", "", false)

	// Neither a wrong signature of a paired phone nor an unsigned request is one.
	wantError(t, sign(d.id, markedSecret, "GET", "/api/events", "", time.Now()), http.StatusUnauthorized, "auth", "")
	wantError(t, from(phoneRequest("POST", "/api/press", "{}")), http.StatusUnauthorized, "auth", "")
	if got := r.arrivals(); len(got) != count {
		t.Errorf("a wrong signature or none was noted: %+v", got[0])
	}

	// Turned away after too many failures.
	var last int
	for range 20 {
		if last = from(phoneRequest("POST", "/api/press", "{}")).Code; last == http.StatusTooManyRequests {
			break
		}
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("not blocked: %d", last)
	}
	newest("blocked", "", false)

	// None of the marks is kept, logged or written.
	listed, err := json.Marshal(r.arrivals())
	if err != nil {
		t.Fatal(err)
	}
	places := map[string]string{"the arrivals": string(listed), "the log": r.log.String()}
	err = filepath.WalkDir(r.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		places["the file "+filepath.Base(path)] = string(data)
		return err
	})
	if err != nil || len(places) < 3 {
		t.Fatalf("data folder: %d places, %v", len(places), err)
	}
	if !strings.Contains(places["the log"], "phone paired") {
		t.Fatal("the log is not in use")
	}
	marks := append(secretForms(markedSecret), "192.168.0.77", markedName, markedCode, markedPhone, "markercode", "markerphone")
	for where, text := range places {
		for i, mark := range marks {
			if strings.Contains(text, mark) {
				t.Errorf("%s holds mark %d", where, i)
			}
		}
	}
}
