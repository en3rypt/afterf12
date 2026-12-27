package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// local is a Sender that may contact only the receiver srv of the test.
func local(key *Key, srv *httptest.Server) *Sender {
	host := strings.TrimPrefix(srv.URL, "http://")
	return NewSender(SenderOptions{
		Key:     func() *Key { return key },
		Allowed: func(u *url.URL) bool { return u.Scheme == "http" && u.User == nil && u.Host == host },
		Client:  srv.Client(),
	})
}

// wire stands for the network: it keeps the requests and lets none out.
type wire struct {
	mu       sync.Mutex
	requests []*http.Request
	status   int // of each answer, 0: 201
	header   http.Header
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, r)
	status := w.status
	if status == 0 {
		status = 201
	}
	return &http.Response{
		StatusCode: status, Header: w.header.Clone(), Request: r,
		Body: io.NopCloser(strings.NewReader("")),
	}, nil
}

func (w *wire) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.requests)
}

// checkAuthorization checks the token's signature with the public key, and what
// it says.
func checkAuthorization(t *testing.T, header string, key *Key, origin string) {
	t.Helper()
	rest, ok := strings.CutPrefix(header, "vapid t=")
	signed, public, found := strings.Cut(rest, ", k=")
	if !ok || !found || public != key.Public() {
		t.Fatal("not the vapid scheme with the public key")
	}
	claims := checkToken(t, signed, public)
	if claims.Aud != origin || claims.Sub != "https://subject.invalid/" {
		t.Errorf("claims %+v, want the origin %s", claims, origin)
	}
	if left := claims.Exp - time.Now().Unix(); left <= 3600 || left > 12*3600 {
		t.Errorf("expires in %d s", left)
	}
}

type claimSet struct {
	Aud string `json:"aud"`
	Exp int64  `json:"exp"`
	Sub string `json:"sub"`
}

func checkToken(t *testing.T, signed, public string) claimSet {
	t.Helper()
	parts := strings.Split(signed, ".")
	if len(parts) != 3 {
		t.Fatalf("%d parts", len(parts))
	}
	if head := string(unbase(t, parts[0])); head != `{"typ":"JWT","alg":"ES256"}` {
		t.Errorf("header %s", head)
	}
	point, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), unbase(t, public))
	if err != nil {
		t.Fatal(err)
	}
	signature := unbase(t, parts[2])
	if len(signature) != 64 {
		t.Fatalf("signature of %d bytes", len(signature))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])
	if !ecdsa.Verify(point, digest[:], r, s) {
		t.Error("the signature does not fit")
	}
	var claims claimSet
	if err := json.Unmarshal(unbase(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func TestToken(t *testing.T) {
	key := newKey(t)
	now := time.Unix(1_800_000_000, 0)
	const apple, google = "https://web.push.apple.com", "https://fcm.googleapis.com"

	first := key.Token(apple, now)
	claims := checkToken(t, first, key.Public())
	want := claimSet{apple, now.Unix() + 12*3600, "https://subject.invalid/"}
	if claims != want {
		t.Errorf("claims %+v, want %+v", claims, want)
	}
	if key.Token(apple, now.Add(11*time.Hour-time.Second)) != first {
		t.Error("made anew within 11 hours")
	}
	other := key.Token(google, now)
	if other == first || checkToken(t, other, key.Public()).Aud != google {
		t.Error("not one for each push service")
	}
	later := key.Token(apple, now.Add(11*time.Hour))
	if later == first {
		t.Error("kept with an hour left")
	}
	if checkToken(t, later, key.Public()).Exp != now.Unix()+23*3600 {
		t.Error("expiry of the new token")
	}
	back := key.Token(apple, now.Add(-24*time.Hour))
	if checkToken(t, back, key.Public()).Exp != now.Unix()-12*3600 {
		t.Error("after the clock was set back, the token stays too far ahead")
	}
	// Both numbers have 32 bytes also when one is short.
	for i := range 600 {
		checkToken(t, key.Token(apple+strings.Repeat("a", i), now), key.Public())
	}
}

func TestStoredKey(t *testing.T) {
	private, err := NewPrivate()
	if err != nil {
		t.Fatal(err)
	}
	a, errA := NewKey(private, "https://subject.invalid/")
	b, errB := NewKey(private, "https://subject.invalid/")
	if errA != nil || errB != nil || a.Public() != b.Public() {
		t.Fatal("a stored key is not the same key")
	}
	if point := unbase(t, a.Public()); len(point) != 65 || point[0] != 4 {
		t.Error("the public key is not an uncompressed point")
	}
	if _, err := NewKey(private[1:], "https://subject.invalid/"); err == nil {
		t.Error("a short key accepted")
	}
}

func TestRule94(t *testing.T) {
	phone := newStandIn(t)
	key := newKey(t)
	network := &wire{}
	s := NewSender(SenderOptions{Key: func() *Key { return key }, Client: &http.Client{Transport: network}})

	refused := []string{
		"", "fcm.googleapis.com/x", "//fcm.googleapis.com/x", "https:fcm.googleapis.com/x",
		"http://fcm.googleapis.com/x", "http://web.push.apple.com/x", "http://updates.push.services.mozilla.com/x",
		"ws://fcm.googleapis.com/x", "wss://fcm.googleapis.com/x", "ftp://fcm.googleapis.com/x",
		"file:///etc/hosts",
		"https://user@fcm.googleapis.com/x", "https://user:word@web.push.apple.com/x", "https://@fcm.googleapis.com/x",
		"https://fcm.googleapis.com@evil.example/x", "https://evil.example@fcm.googleapis.com/x",
		"https://fcm.googleapis.com:8443/x", "https://fcm.googleapis.com:80/x", "https://fcm.googleapis.com:4430/x",
		"https://web.push.apple.com:444/x", "https://fcm.googleapis.com:/x",
		"https://evil-fcm.googleapis.com/x", "https://a.fcm.googleapis.com/x", "https://googleapis.com/x",
		"https://fcm.googleapis.co/x", "https://fcm.googleapis.com.evil.example/x", "https://fcm.googleapis.com./x",
		"https://xjmt17.google.com/x", "https://google.com/x", "https://push.services.mozilla.com/x",
		"https://evil.updates.push.services.mozilla.com/x",
		"https://push.apple.com/x", "https://.push.apple.com/x", "https://a..push.apple.com/x",
		"https://evilpush.apple.com/x", "https://web.push.apple.com.evil.example/x",
		"https://web.push.apple.com.cn/x", "https://web_.push.apple.com/x",
		"https://127.0.0.1/x", "https://[::1]/x", "https://10.0.0.1/x", "https://169.254.169.254/latest",
		"https://142.250.74.10/x", "https://2130706433/x", "https://localhost/x", "https://localhost:443/x",
		"https://evil.example/https://fcm.googleapis.com", "https://evil.example/?h=fcm.googleapis.com",
		"https://evil.example#@fcm.googleapis.com", `https://fcm.googleapis.com\@evil.example/x`,
		"https://fcm.googleapis.com%2f.evil.example/x", "https://fcm%2egoogleapis.com/x",
		"https://ƒcm.googleapis.com/x", "https://fcm.googleapis.com\u3002evil.example/x",
		" https://fcm.googleapis.com/x", "https://fcm.googleapis.com /x",
		"https://fcm.googleapis.com/" + strings.Repeat("x", 1024-len("https://fcm.googleapis.com/")+1),
	}
	if len(refused) < 30 {
		t.Fatal("too few addresses")
	}
	for _, address := range refused {
		sub := phone.sub(address)
		if s.Check(sub) == nil {
			t.Errorf("%q can sign up", address)
		}
		if r := s.Send(t.Context(), sub, Message{KindNeed, 1}); r.Outcome != Refused || r.Status != 0 {
			t.Errorf("%q: %+v", address, r)
		}
	}
	if n := network.count(); n != 0 {
		t.Fatalf("%d requests to refused addresses", n)
	}

	allowed := []string{
		"https://fcm.googleapis.com/fcm/send/abc:def", "https://jmt17.google.com/fcm/send/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc", "https://web.push.apple.com/abc",
		"https://api.sandbox.push.apple.com/abc", "https://fcm.googleapis.com:443/x", "https://FCM.GoogleAPIs.com/x",
		"https://fcm.googleapis.com/" + strings.Repeat("x", 1024-len("https://fcm.googleapis.com/")),
	}
	for i, address := range allowed {
		sub := phone.sub(address)
		if err := s.Check(sub); err != nil {
			t.Errorf("%q: %v", address, err)
		}
		if r := s.Send(t.Context(), sub, Message{KindNeed, 1}); r.Outcome != Sent {
			t.Errorf("%q: %+v", address, r)
		}
		if network.count() != i+1 {
			t.Fatalf("%q: %d requests", address, network.count())
		}
	}
	checkAuthorization(t, network.requests[5].Header.Get("Authorization"), key, "https://fcm.googleapis.com")
	checkAuthorization(t, network.requests[6].Header.Get("Authorization"), key, "https://fcm.googleapis.com")

	// A key that is no point, or a secret of another length.
	good := phone.sub(allowed[0])
	enc := base64.RawURLEncoding
	off := make([]byte, 65)
	off[0], off[1], off[33] = 4, 1, 1
	compressed := append([]byte{2}, unbase(t, good.P256dh)[1:33]...)
	for name, change := range map[string]func(*Subscription){
		"no key":       func(s *Subscription) { s.P256dh = "" },
		"off curve":    func(s *Subscription) { s.P256dh = enc.EncodeToString(off) },
		"compressed":   func(s *Subscription) { s.P256dh = enc.EncodeToString(compressed) },
		"not base64":   func(s *Subscription) { s.P256dh = "!" },
		"auth of 15":   func(s *Subscription) { s.Auth = enc.EncodeToString(make([]byte, 15)) },
		"auth of 17":   func(s *Subscription) { s.Auth = enc.EncodeToString(make([]byte, 17)) },
		"no auth":      func(s *Subscription) { s.Auth = "" },
		"auth no text": func(s *Subscription) { s.Auth = "!" },
	} {
		sub := good
		change(&sub)
		if s.Check(sub) == nil {
			t.Errorf("%s: can sign up", name)
		}
		if r := s.Send(t.Context(), sub, Message{KindNeed, 1}); r.Outcome != Refused {
			t.Errorf("%s: %+v", name, r)
		}
	}
	padded := good
	padded.Auth += "=="
	if err := s.Check(padded); err != nil {
		t.Errorf("base64url with padding: %v", err)
	}
	if network.count() != len(allowed) {
		t.Fatal("something was sent for a bad registration")
	}

	// While notifications are off there is no key, and nothing goes.
	closed := NewSender(SenderOptions{Key: func() *Key { return nil }, Client: &http.Client{Transport: network}})
	if r := closed.Send(t.Context(), good, Message{KindNeed, 1}); r.Outcome != Refused || network.count() != len(allowed) {
		t.Errorf("switched off: %+v", r)
	}

	t.Run("no redirect is followed", func(t *testing.T) {
		for _, status := range []int{301, 302, 303, 307, 308} {
			network := &wire{status: status, header: http.Header{"Location": {"https://web.push.apple.com/other"}}}
			s := NewSender(SenderOptions{Key: func() *Key { return key }, Client: &http.Client{Transport: network}})
			r := s.Send(t.Context(), good, Message{KindNeed, 1})
			if r.Outcome != Refused || r.Status != status || network.count() != 1 {
				t.Errorf("%d: %+v after %d requests", status, r, network.count())
			}
		}
		var mu sync.Mutex
		reached := 0
		other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			reached++
		}))
		defer other.Close()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}))
		defer srv.Close()
		if r := local(key, srv).Send(t.Context(), phone.sub(srv.URL), Message{KindNeed, 1}); r.Status != 307 {
			t.Errorf("%+v", r)
		}
		mu.Lock()
		defer mu.Unlock()
		if reached != 0 {
			t.Error("the redirect was followed")
		}
	})

	t.Run("nothing before a phone has signed up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			network := &wire{}
			s := NewSender(SenderOptions{Key: func() *Key { return key }, Client: &http.Client{Transport: network}})
			var mu sync.Mutex
			var phones []Phone
			w := New(Options{
				Phones: func() []Phone { mu.Lock(); defer mu.Unlock(); return phones },
				Send:   s.Send,
			})
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() { defer close(done); w.Run(ctx) }()
			defer func() { cancel(); <-done }()

			states := func(status string) {
				w.State([]model.Session{{ID: "a", Status: status}})
				time.Sleep(5 * time.Minute)
				synctest.Wait()
			}
			states(model.StIdle)
			for range 3 {
				states(model.StApproval)
				states(model.StBusy)
				states(model.StDone)
				states(model.StBusy)
				states(model.StFailed)
			}
			w.Test("nobody", 0)
			time.Sleep(time.Hour)
			synctest.Wait()
			if n := network.count(); n != 0 {
				t.Errorf("%d requests with no phone", n)
			}
			// The same with a phone does send, so the silence above meant something.
			mu.Lock()
			phones = []Phone{{Device: "p", Subscription: good}}
			mu.Unlock()
			states(model.StIdle)
			states(model.StApproval)
			if network.count() != 1 {
				t.Errorf("%d requests with a phone", network.count())
			}
		})
	})
}

func TestAnswers(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var status int
	var retry, body string
	hang := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		status, retry, body, hang := status, retry, body, hang
		mu.Unlock()
		if hang {
			<-release
			return
		}
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	s := local(newKey(t), srv)
	sub := newStandIn(t).sub(srv.URL + "/x")
	send := func() Reply { return s.Send(t.Context(), sub, Message{KindNeed, 1}) }

	if s.limit != 10*time.Second {
		t.Errorf("waits %v for an answer", s.limit)
	}
	for _, c := range []struct {
		status      int
		retry, body string
		want        Outcome
		after       time.Duration
		text        string
	}{
		{status: 200, want: Sent},
		{status: 201, want: Sent},
		{status: 202, want: Sent},
		{status: 404, want: Gone, text: "Refused (404)"},
		{status: 410, body: `{"reason":"Unregistered"}`, want: Gone, text: "Refused (410, Unregistered)"},
		{status: 429, retry: "120", want: Later, after: 2 * time.Minute, text: "Refused (429)"},
		{status: 429, retry: "99999999999", want: Later, after: 24 * time.Hour, text: "Refused (429)"},
		{status: 429, retry: "soon", want: Later, text: "Refused (429)"},
		{status: 500, want: Later, text: "Refused (500)"},
		{status: 503, retry: "Mon, 02 Jan 2006 15:04:05 GMT", want: Later, text: "Refused (503)"},
		{status: 204, want: Refused, text: "Refused (204)"},
		{status: 400, body: "<html>bad</html>", want: Refused, text: "Refused (400)"},
		{status: 401, body: `{"reason":"two words"}`, want: Refused, text: "Refused (401)"},
		{status: 403, body: `{"reason":"BadJwtToken"}`, want: Refused, text: "Refused (403, BadJwtToken)"},
		{status: 403, body: `{"reason":"` + strings.Repeat("a", 65) + `"}`, want: Refused, text: "Refused (403)"},
		{status: 413, body: strings.Repeat("x", 1<<20), want: Refused, text: "Refused (413)"},
	} {
		mu.Lock()
		status, retry, body = c.status, c.retry, c.body
		mu.Unlock()
		r := send()
		if r.Outcome != c.want || r.Status != c.status || r.After != c.after || r.Text() != c.text {
			t.Errorf("%d %q: %+v %q", c.status, c.retry, r, r.Text())
		}
	}
	mu.Lock()
	status, retry, body = 429, time.Now().Add(time.Hour).UTC().Format(http.TimeFormat), ""
	mu.Unlock()
	if r := send(); r.After < 30*time.Minute || r.After > time.Hour {
		t.Errorf("a date in an hour: %v", r.After)
	}

	// No answer: the limit is what is tested, and the receiver waits far longer.
	mu.Lock()
	hang = true
	mu.Unlock()
	s.limit = 200 * time.Millisecond
	if r := send(); r.Outcome != Later || r.Status != 0 || r.Text() != "No answer" {
		t.Errorf("no answer: %+v %q", r, r.Text())
	}

	// Nobody listens.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	l.Close()
	none := NewSender(SenderOptions{Key: s.key, Allowed: func(u *url.URL) bool { return u.Host == address }})
	gone := sub
	gone.Endpoint = "http://" + address + "/x"
	if r := none.Send(t.Context(), gone, Message{KindNeed, 1}); r.Outcome != Later || r.Status != 0 {
		t.Errorf("nobody listens: %+v", r)
	}
}
