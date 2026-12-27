package push

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func unbase(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// standIn is a phone of the test, with a key of its own.
type standIn struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newStandIn(t *testing.T) standIn {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return standIn{key, auth}
}

func (p standIn) sub(endpoint string) Subscription {
	enc := base64.RawURLEncoding
	return Subscription{endpoint, enc.EncodeToString(p.key.PublicKey().Bytes()), enc.EncodeToString(p.auth)}
}

// open decrypts a body as the phone's browser does, and returns the record with
// its delimiter and padding.
func (p standIn) open(t *testing.T, body []byte) []byte {
	t.Helper()
	if len(body) < 86 || binary.BigEndian.Uint32(body[16:20]) != 4096 || body[20] != 65 {
		t.Fatalf("not a message of one record: %d bytes", len(body))
	}
	salt, theirs, sealed := body[:16], body[21:86], body[86:]
	server, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := p.key.ECDH(server)
	if err != nil {
		t.Fatal(err)
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		out, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	ikm := derive(secret, p.auth, "WebPush: info\x00"+string(p.key.PublicKey().Bytes())+string(theirs), 32)
	block, err := aes.NewCipher(derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	record, err := gcm.Open(nil, derive(ikm, salt, "Content-Encoding: nonce\x00", 12), sealed, nil)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func newKey(t *testing.T) *Key {
	t.Helper()
	private, err := NewPrivate()
	if err != nil {
		t.Fatal(err)
	}
	k, err := NewKey(private, "https://subject.invalid/")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRule95(t *testing.T) {
	t.Run("the example of RFC 8291", func(t *testing.T) {
		// Public test values of section 5 and appendix A.
		key, err := ecdh.P256().NewPrivateKey(unbase(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
		if err != nil {
			t.Fatal(err)
		}
		sub := Subscription{
			Endpoint: "https://push.example.net/push/JzLQ3raZJfFBR0aqvOMsLrt54w4rJUsV",
			P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcx" +
				"aOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
			Auth: "BTBZMqHH6r4Tts7J_aSIgg",
		}
		got, err := Encrypt(sub, []byte("When I grow up, I want to be a watermelon"), key,
			unbase(t, "DGv6ra1nlYgDCS1FRnbzlw"))
		if err != nil {
			t.Fatal(err)
		}
		want := unbase(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml"+
			"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT"+
			"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
		if !bytes.Equal(got, want) {
			t.Errorf("body\n got %x\nwant %x", got, want)
		}
		// The receiver of this test reads the example too.
		phone, err := ecdh.P256().NewPrivateKey(unbase(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
		if err != nil {
			t.Fatal(err)
		}
		record := standIn{phone, unbase(t, sub.Auth)}.open(t, want)
		if string(record) != "When I grow up, I want to be a watermelon\x02" {
			t.Errorf("record %q", record)
		}
	})

	t.Run("only kind and number, all of one length", func(t *testing.T) {
		type request struct {
			header http.Header
			body   []byte
		}
		got := make(chan request, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			got <- request{r.Header.Clone(), body}
			w.WriteHeader(201)
		}))
		defer srv.Close()
		key := newKey(t)
		s := local(key, srv)
		phone := newStandIn(t)

		seen := map[string]bool{}
		for _, c := range []struct {
			m            Message
			ttl, urgency string
		}{
			{Message{KindNeed, 1}, "600", "high"},
			{Message{KindNeed, 1}, "600", "high"}, // the same again: other bytes
			{Message{KindNeed, 2}, "600", "high"},
			{Message{KindFailed, 1}, "3600", "normal"},
			{Message{KindFailed, 99}, "3600", "normal"},
			{Message{KindDone, 1}, "3600", "normal"},
			{Message{KindDone, 1234567}, "3600", "normal"},
			{Message{KindTest, 1}, "600", "high"},
		} {
			if r := s.Send(t.Context(), phone.sub(srv.URL+"/send/abc"), c.m); r.Outcome != Sent {
				t.Fatalf("%v: %+v", c.m, r)
			}
			req := <-got
			if len(req.body) != 358 {
				t.Errorf("%v: body of %d bytes", c.m, len(req.body))
			}
			if seen[string(req.body[:86])] {
				t.Errorf("%v: salt and key used again", c.m)
			}
			seen[string(req.body[:86])] = true

			record := phone.open(t, req.body)
			if len(record) != 256 {
				t.Fatalf("%v: record of %d bytes", c.m, len(record))
			}
			content, padding, found := bytes.Cut(record, []byte{2})
			if !found || !bytes.Equal(padding, make([]byte, len(padding))) {
				t.Fatalf("%v: record %q", c.m, record)
			}
			var members map[string]any
			if err := json.Unmarshal(content, &members); err != nil {
				t.Fatal(err)
			}
			if names := slices.Sorted(maps.Keys(members)); !slices.Equal(names, []string{"kind", "n"}) {
				t.Errorf("%v: members %v", c.m, names)
			}
			if members["kind"] != c.m.Kind || members["n"] != float64(c.m.N) {
				t.Errorf("%v: %s", c.m, content)
			}
			if c.m == (Message{KindNeed, 2}) && string(content) != `{"kind":"need","n":2}` {
				t.Errorf("content %s", content)
			}

			h := req.header
			for name, want := range map[string]string{
				"Ttl": c.ttl, "Urgency": c.urgency, "Topic": "deck", "Content-Encoding": "aes128gcm",
			} {
				if h.Get(name) != want {
					t.Errorf("%v: %s is %q, want %q", c.m, name, h.Get(name), want)
				}
			}
			allowed := []string{"Accept-Encoding", "Authorization", "Content-Encoding", "Content-Length",
				"Topic", "Ttl", "Urgency", "User-Agent"}
			for name := range h {
				if !slices.Contains(allowed, name) {
					t.Errorf("%v: a header %s", c.m, name)
				}
			}
			checkAuthorization(t, h.Get("Authorization"), key, srv.URL)
		}
	})

	t.Run("what Encrypt refuses", func(t *testing.T) {
		phone := newStandIn(t)
		key := newStandIn(t).key
		salt := make([]byte, 16)
		good := phone.sub("https://push.example.net/x")
		if _, err := Encrypt(good, make([]byte, 3993), key, salt); err != nil {
			t.Errorf("3993 bytes: %v", err)
		}
		if _, err := Encrypt(good, make([]byte, 3994), key, salt); err == nil {
			t.Error("3994 bytes accepted")
		}
		if _, err := Encrypt(good, nil, key, salt[:15]); err == nil {
			t.Error("a short salt accepted")
		}
	})
}
