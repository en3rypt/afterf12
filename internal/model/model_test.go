package model

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixtures(t *testing.T, dir string, want int) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != want {
		t.Fatalf("testdata/%s has %d files, want %d", dir, len(files), want)
	}
	return files
}

func roundTrip(t *testing.T, file string, v any) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := DecodeStrict(bytes.NewReader(data), v); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	var want, got any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s does not survive a round trip:\n%s", file, encoded)
	}
}

func TestEventFixtures(t *testing.T) {
	types := map[string]func() any{
		EvHello:     func() any { return new(Hello) },
		EvLayout:    func() any { return new(Layout) },
		EvState:     func() any { return new(State) },
		EvApprovals: func() any { return new(Approvals) },
		EvWidgets:   func() any { return new(Widgets) },
	}
	for _, file := range fixtures(t, "events", len(types)) {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if types[name] == nil {
			t.Errorf("unknown event fixture %s", file)
			continue
		}
		roundTrip(t, file, types[name]())
	}
}

func TestApprovalFixtures(t *testing.T) {
	for _, file := range fixtures(t, "approvals", 9) {
		var a Approval
		roundTrip(t, file, &a)
		if want := "a_" + strings.TrimSuffix(filepath.Base(file), ".json"); a.ID != want {
			t.Errorf("%s: id = %q, want %q", file, a.ID, want)
		}
	}
}

func TestConfigFixtures(t *testing.T) {
	for _, file := range fixtures(t, "config", 2) {
		var c Config
		roundTrip(t, file, &c)
		seen := map[string]bool{}
		for _, profile := range c.Profiles {
			for _, page := range profile.Pages {
				for _, key := range page.Keys {
					if !ValidID(key.ID) || seen[key.ID] {
						t.Errorf("%s: key ID %q is invalid or repeated", file, key.ID)
					}
					seen[key.ID] = true
				}
			}
		}
	}
}

func TestHookFixtures(t *testing.T) {
	for _, file := range fixtures(t, "hooks", 18) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var in HookInput
		if err := json.Unmarshal(data, &in); err != nil {
			t.Errorf("%s: %v", file, err)
		}
		if in.SessionID == "" || in.HookEventName == "" {
			t.Errorf("%s: missing session_id or hook_event_name", file)
		}
	}
}

func TestDecodeStrict(t *testing.T) {
	for in, ok := range map[string]bool{
		`{"rid":"r1"}`:             true,
		"{\"rid\":\"r1\"}\n":       true,
		`{"rid":"r1","extra":1}`:   false,
		`{"rid":"r1"} {}`:          false,
		`{"rid":"r1"} x`:           false,
		`{"rid":"r1"}]`:            false,
		``:                         false,
		`{"rid":"r1","held":true}`: false,
	} {
		var req UnpairRequest
		if err := DecodeStrict(strings.NewReader(in), &req); (err == nil) != ok {
			t.Errorf("DecodeStrict(%q) = %v", in, err)
		}
	}
}

func TestApprovalRequestIsFlat(t *testing.T) {
	var req ApprovalRequest
	in := `{"rid":"r1","id":"a1","decision":"allow","held":true}`
	if err := DecodeStrict(strings.NewReader(in), &req); err != nil {
		t.Fatal(err)
	}
	if req.Choice != "allow" || !req.Held || req.ID != "a1" {
		t.Errorf("decoded %+v", req)
	}
}

func TestNilListEncodesAsArray(t *testing.T) {
	var list List[string]
	got, err := json.Marshal(struct {
		L List[string] `json:"l"`
	}{list})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"l":[]}` {
		t.Errorf("got %s", got)
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"a":                     true,
		"k_app0":                true,
		"pr-1":                  true,
		strings.Repeat("a", 32): true,
		"":                      false,
		strings.Repeat("a", 33): false,
		"A":                     false,
		"a b":                   false,
		"a.b":                   false,
		"a\n":                   false,
		"é":                     false,
	} {
		if got := ValidID(id); got != want {
			t.Errorf("ValidID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestNewID(t *testing.T) {
	a, b := NewID("d"), NewID("d")
	if a == b || len(a) != len("d_")+16 || !ValidID(a) {
		t.Errorf("NewID gave %q and %q", a, b)
	}
	if got := len(NewToken(16)); got != 22 {
		t.Errorf("NewToken(16) has %d characters, want 22", got)
	}
}

// The signing vectors of the specification, section 3.4.
func TestSigningVectors(t *testing.T) {
	const (
		ts    = "1798200000000"
		nonce = "AAECAwQFBgcICQoL"
	)
	mac := func(key []byte, message string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(message))
		return h.Sum(nil)
	}
	sign := func(key []byte, method, path, body string) string {
		sum := sha256.Sum256([]byte(body))
		return hex.EncodeToString(mac(key, "v1\n"+method+"\n"+path+"\n"+ts+"\n"+nonce+"\n"+hex.EncodeToString(sum[:])))
	}

	secret := make([]byte, 16)
	for i := range secret {
		secret[i] = byte(i)
	}
	if got := base64.RawURLEncoding.EncodeToString(secret); got != "AAECAwQFBgcICQoLDA0ODw" {
		t.Errorf("secret = %s", got)
	}
	key := mac(secret, "deck-device-v1\nd_0123456789abcdef")
	if got := base64.RawURLEncoding.EncodeToString(key); got != "-SXLJCEqeJMY_BXeRC3ztbmFhlFuBl4v0dD_A8TfAFQ" {
		t.Errorf("device key = %s", got)
	}
	got := sign(key, "POST", "/api/press", `{"rid":"r1","keyId":"k1","held":false}`)
	if want := "d024657e7a90d07dcc4713d4b77c814233ea01f31a45723f2533ec971cfbfc42"; got != want {
		t.Errorf("press signature = %s", got)
	}
	got = sign(secret, "POST", "/api/pair", `{"pairId":"p_1","name":"iPhone"}`)
	if want := "99df613747c36b904e2de144895cb55f2199e72f3d18e8ac84ef8eb4508167dd"; got != want {
		t.Errorf("pair signature = %s", got)
	}
}
