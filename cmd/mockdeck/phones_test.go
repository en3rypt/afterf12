package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
	"deck/internal/recent"
)

// phonesMock is a mock with -pair, -cause and -arrivals, and both its servers.
func phonesMock(t *testing.T, pair, cause, arrivals string, start ...func(*mock)) (m *mock, phone, admin *httptest.Server) {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m = newMock(fx, webDir)
	if err := withPhones(pair, cause, arrivals)(m); err != nil {
		t.Fatal(err)
	}
	for _, set := range start {
		set(m)
	}
	m.reset()
	phone = httptest.NewServer(m.phoneHandler())
	t.Cleanup(phone.Close)
	admin = httptest.NewServer(m.adminHandler())
	t.Cleanup(admin.Close)
	return m, phone, admin
}

// phonesPair is a phone's pairing request with the ID, and the status.
func phonesPair(t *testing.T, url, id string) int {
	t.Helper()
	return adminRequest(t, "POST", url+"/api/pair", `{"pairId":"`+id+`","name":"Typed"}`, nil)
}

func TestTypedCodes(t *testing.T) {
	m, _, admin := phonesMock(t, "ok", "missing", "none")
	// The mock's phone port wants a signature header, which the test's requests
	// for the editor do not carry.
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Deck-Auth", "v1 d_0123456789abcdef 0 n s")
		m.phoneHandler().ServeHTTP(w, r)
	}))
	t.Cleanup(phone.Close)
	offer := func(body string, life time.Duration) model.PairOffer {
		t.Helper()
		var o model.PairOffer
		if status := adminRequest(t, "POST", admin.URL+"/admin/pair", body, &o); status != http.StatusOK {
			t.Fatalf("POST %s: %d", body, status)
		}
		if until := time.Until(time.UnixMilli(o.ExpiresAt)); until <= life-time.Minute || until > life {
			t.Errorf("POST %s: expires in %v", body, until)
		}
		return o
	}
	status := func(id string) string {
		t.Helper()
		var s model.PairStatus
		adminRequest(t, "GET", admin.URL+"/admin/pair?id="+id, "", &s)
		return s.Status
	}
	age := func(id string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.offers[id].created = time.Now().Add(-3 * time.Minute)
	}

	plain := offer(`{"may":[]}`, 2*time.Minute)
	if plain.Code != "" || plain.Address != "" {
		t.Errorf("without typed: %q at %q", plain.Code, plain.Address)
	}
	age(plain.PairID)
	if got := status(plain.PairID); got != "expired" {
		t.Errorf("a picture after 3 minutes: %s", got)
	}

	typed := offer(`{"may":["keys"],"typed":true}`, 5*time.Minute)
	if !regexp.MustCompile(`^([0-9A-HJKMNP-TV-Z]{5}-){5}[0-9A-HJKMNP-TV-Z]$`).MatchString(typed.Code) {
		t.Errorf("a code of %d characters", len(typed.Code))
	}
	if typed.Address != "192.168.0.10:47800" {
		t.Errorf("address = %q", typed.Address)
	}
	// The ID is the one the phone works out from the secret.
	_, encoded, _ := strings.Cut(typed.URL, "#p="+typed.PairID+".")
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append([]byte("afterf12-pair-id-v1\n"), secret...))
	if typed.PairID != "p_"+hex.EncodeToString(sum[:])[:20] {
		t.Error("the ID does not follow from the secret")
	}
	if got := phonesPair(t, phone.URL, typed.PairID); got != http.StatusOK {
		t.Errorf("the phone that typed: %d", got)
	}
	if got := phonesPair(t, phone.URL, "p_nothing"); got != http.StatusUnauthorized {
		t.Errorf("an unknown ID: %d", got)
	}
	age(typed.PairID)
	if got := status(typed.PairID); got != "paired" {
		t.Errorf("a typed code after 3 minutes: %s", got)
	}
}

func TestPairFlag(t *testing.T) {
	for pair, want := range map[string]model.ErrorResponse{
		"nonetwork": {Error: model.ErrInvalid, Message: "Connect this computer to Wi-Fi first", Cause: "network"},
		"port":      {Error: model.ErrInvalid, Message: "Port 47800 is in use", Cause: "port"},
	} {
		_, _, admin := phonesMock(t, pair, "missing", "none")
		var got model.ErrorResponse
		status := adminRequest(t, "POST", admin.URL+"/admin/pair", `{"may":[]}`, &got)
		if status != http.StatusUnprocessableEntity || got.Message != want.Message || got.Cause != want.Cause ||
			got.Error != want.Error {
			t.Errorf("-pair %s: %d %+v", pair, status, got)
		}
	}

	_, _, admin := phonesMock(t, "expired", "missing", "none")
	var offer model.PairOffer
	if status := adminRequest(t, "POST", admin.URL+"/admin/pair", `{"may":[]}`, &offer); status != http.StatusOK {
		t.Fatalf("-pair expired: %d", status)
	}
	var status model.PairStatus
	adminRequest(t, "GET", admin.URL+"/admin/pair?id="+offer.PairID, "", &status)
	if status.Status != "expired" {
		t.Errorf("-pair expired: %+v", status)
	}

	// While a certificate is being set up only the picture works.
	_, _, admin = phonesMock(t, "ok", "missing", "none", func(m *mock) { m.ownStart = "setup" })
	var refused model.ErrorResponse
	code := adminRequest(t, "POST", admin.URL+"/admin/pair", `{"may":[],"typed":true}`, &refused)
	if code != http.StatusUnprocessableEntity || refused.Message != "Scan the code while the certificate is being set up" {
		t.Errorf("typed during a setup: %d %+v", code, refused)
	}
	if code := adminRequest(t, "POST", admin.URL+"/admin/pair", `{"may":[]}`, &offer); code != http.StatusOK {
		t.Errorf("the picture during a setup: %d", code)
	}
}

func TestCauseFlag(t *testing.T) {
	for _, cause := range []string{"missing", "stopped", "nohttps", "renamed", "rule", "other"} {
		for private, want := range map[string]string{"broken": cause, "on": "", "ready": ""} {
			_, _, admin := phonesMock(t, "ok", cause, "none", func(m *mock) { m.privateStart = private })
			var view model.PrivateView
			adminRequest(t, "GET", admin.URL+"/admin/private", "", &view)
			if view.Cause != want || (view.Name != "") != (want == "renamed") {
				t.Errorf("-private %s -cause %s: cause %q, name %q", private, cause, view.Cause, view.Name)
			}
		}
	}
}

func TestArrivalsFlag(t *testing.T) {
	for flag, want := range map[string][]string{
		"none": {}, "page": {"page"}, "expired": {"expired"}, "used": {"used"}, "removed": {"removed"},
	} {
		_, _, admin := phonesMock(t, "ok", "missing", flag)
		var got []recent.Arrival
		if status := adminRequest(t, "GET", admin.URL+"/admin/arrivals", "", &got); status != http.StatusOK {
			t.Fatalf("-arrivals %s: %d", flag, status)
		}
		what := []string{}
		for _, a := range got {
			what = append(what, a.What)
			made := a.What == "expired" || a.What == "used"
			if a.At == 0 || (a.Made != 0) != made || a.Made > a.At {
				t.Errorf("-arrivals %s: %+v", flag, a)
			}
		}
		if got == nil || !slices.Equal(what, want) {
			t.Errorf("-arrivals %s: %v", flag, what)
		}
	}
	for _, bad := range [][3]string{{"no", "missing", "none"}, {"ok", "no", "none"}, {"ok", "missing", "no"}} {
		if withPhones(bad[0], bad[1], bad[2])(&mock{}) == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}
