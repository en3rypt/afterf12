package auth

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The signing vectors of the specification, section 3.4.
func TestVectors(t *testing.T) {
	const (
		ts     = "1798200000000"
		nonce  = "AAECAwQFBgcICQoL"
		device = "d_0123456789abcdef"
	)
	secret := make([]byte, 16)
	for i := range secret {
		secret[i] = byte(i)
	}
	if base64.RawURLEncoding.EncodeToString(secret) != "AAECAwQFBgcICQoLDA0ODw" {
		t.Fatal("the secret differs from the vector")
	}
	key := DeviceKey(secret, device)
	if base64.RawURLEncoding.EncodeToString(key) != "-SXLJCEqeJMY_BXeRC3ztbmFhlFuBl4v0dD_A8TfAFQ" {
		t.Fatal("the device key differs from the vector")
	}

	clock := func() time.Time { return time.UnixMilli(1798200000000) }
	for _, c := range []struct {
		name, id, path, body, sig string
		key                       []byte
	}{
		{
			"press", device, "/api/press", `{"rid":"r1","keyId":"k1","held":false}`,
			"d024657e7a90d07dcc4713d4b77c814233ea01f31a45723f2533ec971cfbfc42", key,
		},
		{
			// A pairing request names the pairing ID and is signed with the secret.
			"pair", "p_1", "/api/pair", `{"pairId":"p_1","name":"iPhone"}`,
			"99df613747c36b904e2de144895cb55f2199e72f3d18e8ac84ef8eb4508167dd", secret,
		},
	} {
		v := NewVerifier(func(id string) ([]byte, bool) { return c.key, id == c.id }, clock)
		r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.body))
		r.Header.Set("X-Deck-Auth", strings.Join([]string{"v1", c.id, ts, nonce, c.sig}, " "))
		got, err := v.Verify(r, []byte(c.body))
		if err != nil || got != c.id {
			t.Errorf("%s: Verify = %q, %v; want %q", c.name, got, err, c.id)
		}
	}
}
