package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// With -claim the mock lists what the program would list: a phone for each pairing, gone again if it opens no stream,
// and gone once it disconnects.
func TestClaim(t *testing.T) {
	const wait = 300 * time.Millisecond
	m, phone, _ := phonesMock(t, "ok", "missing", "none", func(m *mock) {
		if err := withClaim(wait)(m); err != nil {
			t.Fatal(err)
		}
	})
	listed := func() []string {
		m.mu.Lock()
		defer m.mu.Unlock()
		var ids []string
		for _, d := range m.devices {
			ids = append(ids, d.ID)
		}
		return ids
	}
	send := func(ctx context.Context, method, path, id, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, phone.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Deck-Auth", "v1 "+id+" 0 n s")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	pair := func() string {
		t.Helper()
		resp := send(context.Background(), "POST", "/api/pair", "p_mock", `{"pairId":"p_mock","name":"Phone"}`)
		var got model.PairResponse
		if err := model.DecodeStrict(resp.Body, &got); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("pair: %d %v", resp.StatusCode, err)
		}
		return got.DeviceID
	}
	before := len(listed())

	taken := pair()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	send(ctx, "GET", "/api/events", taken, "")
	left := pair()
	if n := len(listed()); n != before+2 || taken == left {
		t.Fatalf("%d phones listed, want %d", n, before+2)
	}
	time.Sleep(3 * wait)
	if got := listed(); len(got) != before+1 || got[len(got)-1] != taken {
		t.Errorf("after the wait: %v, want %s and not %s", got, taken, left)
	}
	send(context.Background(), "POST", "/api/unpair", taken, `{"rid":"r"}`)
	if n := len(listed()); n != before {
		t.Errorf("after Disconnect: %d phones, want %d", n, before)
	}
}
