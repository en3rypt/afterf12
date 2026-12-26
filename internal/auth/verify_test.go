package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testDevice = "d_0123456789abcdef"
	testTarget = "/api/run?id=r_1"
	testBody   = `{"rid":"r1"}`
)

var testKey = []byte("a test key, not used anywhere else")

func testVerifier() *Verifier {
	return NewVerifier(func(id string) ([]byte, bool) {
		if id == testDevice || id == "d_other" {
			return testKey, true
		}
		return nil, false
	}, nil)
}

// nonceAt returns the nonce with number n.
func nonceAt(n int) string {
	var b [12]byte
	binary.BigEndian.PutUint64(b[4:], uint64(n))
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// message is what a request signs, written apart from the code under test.
type message struct {
	key                           []byte
	id, method, target, ts, nonce string
	body                          string
}

// now returns a good message, sent off from the present by d.
func now(n int, d time.Duration) message {
	return message{
		key: testKey, id: testDevice, method: http.MethodPost, target: testTarget,
		ts: strconv.FormatInt(time.Now().Add(d).UnixMilli(), 10), nonce: nonceAt(n), body: testBody,
	}
}

func (m message) header() string {
	sum := sha256.Sum256([]byte(m.body))
	h := hmac.New(sha256.New, m.key)
	h.Write([]byte("v1\n" + m.method + "\n" + m.target + "\n" + m.ts + "\n" + m.nonce + "\n" + hex.EncodeToString(sum[:])))
	return "v1 " + m.id + " " + m.ts + " " + m.nonce + " " + hex.EncodeToString(h.Sum(nil))
}

// send verifies a request with the given parts and header.
func send(v *Verifier, method, target, body, header string) (string, error) {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if header != "" {
		r.Header.Set("X-Deck-Auth", header)
	}
	return v.Verify(r, []byte(body))
}

// deliver verifies m as it was signed.
func deliver(v *Verifier, m message) error {
	_, err := send(v, m.method, m.target, m.body, m.header())
	return err
}

func TestVerifyRejects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := testVerifier()
		good := now(1, 0)
		header := good.header()
		parts := strings.Split(header, " ")

		// with returns the good header with one part replaced.
		with := func(i int, s string) string {
			p := strings.Split(header, " ")
			p[i] = s
			return strings.Join(p, " ")
		}
		// signed returns a correctly signed header for a changed message, so
		// that only the check of the changed part can refuse it.
		signed := func(change func(*message)) string {
			m := good
			change(&m)
			return m.header()
		}
		flipped := "0" + parts[4][1:]
		if parts[4][0] == '0' {
			flipped = "1" + parts[4][1:]
		}

		headers := map[string]string{
			"no header":           "",
			"four parts":          strings.Join(parts[:4], " "),
			"six parts":           header + " x",
			"two spaces":          strings.Replace(header, " ", "  ", 1),
			"trailing space":      header + " ",
			"tabs":                strings.ReplaceAll(header, " ", "\t"),
			"version":             with(0, "v2"),
			"unknown device":      signed(func(m *message) { m.id = "d_unknown" }),
			"empty device":        signed(func(m *message) { m.id = "" }),
			"changed device":      with(1, "d_unknown"),
			"time not a number":   signed(func(m *message) { m.ts = "soon" }),
			"time with fraction":  signed(func(m *message) { m.ts += ".5" }),
			"changed time":        with(2, parts[2]+"0"),
			"nonce 11 bytes":      signed(func(m *message) { m.nonce = base64.RawURLEncoding.EncodeToString(make([]byte, 11)) }),
			"nonce 13 bytes":      signed(func(m *message) { m.nonce = base64.RawURLEncoding.EncodeToString(make([]byte, 13)) }),
			"nonce padded":        signed(func(m *message) { m.nonce += "=" }),
			"nonce not base64url": signed(func(m *message) { m.nonce = "++++++++++++++++" }),
			"changed nonce":       with(3, nonceAt(2)),
			"signature short":     with(4, parts[4][:62]),
			"signature long":      with(4, parts[4]+"00"),
			"signature not hex":   with(4, strings.Repeat("g", 64)),
			"signature upper":     with(4, strings.ToUpper(parts[4])),
			"signature wrong":     with(4, flipped),
			"wrong key":           signed(func(m *message) { m.key = []byte("another key") }),
		}
		for name, h := range headers {
			id, err := send(v, good.method, good.target, good.body, h)
			if id != "" || !errors.Is(err, ErrAuth) {
				t.Errorf("%s: Verify = %q, %v; want ErrAuth", name, id, err)
			}
		}

		for name, c := range map[string]struct{ method, target, body string }{
			"changed body":   {good.method, good.target, `{"rid":"r2"}`},
			"no body":        {good.method, good.target, ""},
			"changed path":   {good.method, "/api/press?id=r_1", good.body},
			"changed method": {http.MethodPut, good.target, good.body},
			"changed query":  {good.method, "/api/run?id=r_2", good.body},
			"no query":       {good.method, "/api/run", good.body},
		} {
			id, err := send(v, c.method, c.target, c.body, header)
			if id != "" || !errors.Is(err, ErrAuth) {
				t.Errorf("%s: Verify = %q, %v; want ErrAuth", name, id, err)
			}
		}

		// None of the refusals used up the nonce.
		if id, err := send(v, good.method, good.target, good.body, header); err != nil || id != testDevice {
			t.Errorf("good request: Verify = %q, %v", id, err)
		}
	})
}

func TestReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := testVerifier()
		m := now(1, 0)
		if err := deliver(v, m); err != nil {
			t.Fatalf("first use: %v", err)
		}
		if err := deliver(v, m); !errors.Is(err, ErrAuth) {
			t.Errorf("replay: %v, want ErrAuth", err)
		}
		changed := m
		changed.body = `{"rid":"r2"}`
		if err := deliver(v, changed); !errors.Is(err, ErrAuth) {
			t.Errorf("same nonce, other body: %v, want ErrAuth", err)
		}
		other := m
		other.id = "d_other"
		if err := deliver(v, other); err != nil {
			t.Errorf("same nonce, other device: %v", err)
		}

		// A request from a fast clock stays acceptable for up to 120 s.
		early := now(2, 60*time.Second)
		if err := deliver(v, early); err != nil {
			t.Fatalf("early request: %v", err)
		}
		time.Sleep(120 * time.Second)
		if err := deliver(v, early); !errors.Is(err, ErrAuth) {
			t.Errorf("replay at the end of the window: %v, want ErrAuth", err)
		}

		// Expired nonces are forgotten.
		time.Sleep(2 * time.Second)
		if err := deliver(v, now(3, 0)); err != nil {
			t.Fatalf("later request: %v", err)
		}
		if len(v.nonces) != 1 || len(v.nonces[testDevice]) != 1 {
			t.Errorf("%d devices and %d nonces are kept, want 1 and 1", len(v.nonces), len(v.nonces[testDevice]))
		}
	})
}

func TestNonceLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := testVerifier()
		for i := range maxNonces {
			if err := deliver(v, now(i, 0)); err != nil {
				t.Fatalf("request %d: %v", i, err)
			}
		}
		if err := deliver(v, now(maxNonces, 0)); !errors.Is(err, ErrAuth) {
			t.Errorf("request over the limit: %v, want ErrAuth", err)
		}
		other := now(maxNonces, 0)
		other.id = "d_other"
		if err := deliver(v, other); err != nil {
			t.Errorf("other device: %v", err)
		}
		time.Sleep(62 * time.Second)
		if err := deliver(v, now(maxNonces+1, 0)); err != nil {
			t.Errorf("after expiry: %v", err)
		}
	})
}

func TestClockWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := testVerifier()
		for i, c := range []struct {
			off  time.Duration
			want error
		}{
			{-59 * time.Second, nil},
			{59 * time.Second, nil},
			{-60 * time.Second, nil},
			{60 * time.Second, nil},
			{-61 * time.Second, ErrClock},
			{61 * time.Second, ErrClock},
			{-60*time.Second - time.Millisecond, ErrClock},
			{60*time.Second + time.Millisecond, ErrClock},
		} {
			if err := deliver(v, now(i, c.off)); !errors.Is(err, c.want) {
				t.Errorf("off by %v: %v, want %v", c.off, err, c.want)
			}
		}

		bad := now(100, 61*time.Second)
		bad.key = []byte("another key")
		if err := deliver(v, bad); !errors.Is(err, ErrAuth) {
			t.Errorf("bad signature with bad time: %v, want ErrAuth", err)
		}
		unknown := now(101, 61*time.Second)
		unknown.id = "d_unknown"
		if err := deliver(v, unknown); !errors.Is(err, ErrAuth) {
			t.Errorf("unknown device with bad time: %v, want ErrAuth", err)
		}

		// The time is checked before the nonce.
		m := now(102, 0)
		if err := deliver(v, m); err != nil {
			t.Fatalf("first use: %v", err)
		}
		time.Sleep(61 * time.Second)
		if err := deliver(v, m); !errors.Is(err, ErrClock) {
			t.Errorf("replay after the window: %v, want ErrClock", err)
		}
	})
}

func TestConcurrentReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := testVerifier()
		m := now(1, 0)
		header := m.header()

		var wg sync.WaitGroup
		results := make(chan error, 50)
		for range cap(results) {
			wg.Go(func() {
				_, err := send(v, m.method, m.target, m.body, header)
				results <- err
			})
		}
		wg.Wait()
		close(results)

		accepted := 0
		for err := range results {
			switch {
			case err == nil:
				accepted++
			case !errors.Is(err, ErrAuth):
				t.Errorf("Verify: %v, want ErrAuth", err)
			}
		}
		if accepted != 1 {
			t.Errorf("%d requests were accepted, want 1", accepted)
		}
	})
}
