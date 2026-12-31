package auth

import (
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// login makes a code and exchanges it.
func login(t *testing.T, a *Admin) string {
	t.Helper()
	token, ok := a.Login(a.NewCode())
	if !ok {
		t.Fatal("Login refused a new code")
	}
	return token
}

func TestAdminCodeOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAdmin(nil)
		code := a.NewCode()
		if len(code) != 22 {
			t.Errorf("the code has %d characters, want 22", len(code))
		}
		if _, ok := a.Login(""); ok {
			t.Error("Login took an empty code")
		}
		if _, ok := a.Login("wrong"); ok {
			t.Error("Login took a wrong code")
		}
		token, ok := a.Login(code)
		if !ok || len(token) != 43 {
			t.Fatalf("Login: ok %v, %d characters; want true and 43", ok, len(token))
		}
		if again, ok := a.Login(code); ok || again != "" {
			t.Error("Login took a code twice")
		}
		if !a.Check(token) {
			t.Error("Check refused the token")
		}
		if a.Check("") || a.Check("wrong") || a.Check(code) {
			t.Error("Check took something that is not a token")
		}

		// At most 5 codes are live, and the oldest goes first.
		var codes []string
		for range 6 {
			codes = append(codes, a.NewCode())
		}
		if _, ok := a.Login(codes[0]); ok {
			t.Error("the oldest of 6 codes still works")
		}
		for i, c := range codes[1:] {
			if _, ok := a.Login(c); !ok {
				t.Errorf("code %d of the last 5 was refused", i)
			}
		}
	})
}

func TestAdminExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewAdmin(nil)
		early, late := a.NewCode(), a.NewCode()
		time.Sleep(60*time.Second - time.Millisecond)
		token, ok := a.Login(early)
		if !ok {
			t.Fatal("the code died before 60 s")
		}
		time.Sleep(time.Millisecond)
		if _, ok := a.Login(late); ok {
			t.Error("the code lived for 60 s")
		}

		// The token was made 1 ms ago.
		time.Sleep(12*time.Hour - 2*time.Millisecond)
		if !a.Check(token) {
			t.Error("the token died before 12 h")
		}
		time.Sleep(time.Millisecond)
		if a.Check(token) {
			t.Error("the token lived for 12 h")
		}

		// At most 10 tokens are live, and the oldest goes first.
		var tokens []string
		for range 11 {
			tokens = append(tokens, login(t, a))
		}
		if a.Check(tokens[0]) {
			t.Error("the oldest of 11 tokens still works")
		}
		for i, tok := range tokens[1:] {
			if !a.Check(tok) {
				t.Errorf("token %d of the last 10 was refused", i)
			}
		}
	})
}

func TestAdminStart(t *testing.T) {
	a := NewAdmin(nil)
	if !model.ValidID(a.Start()) || a.Start() != a.Start() {
		t.Errorf("start %q", a.Start())
	}
	if b := NewAdmin(nil); b.Start() == a.Start() {
		t.Error("two starts have the same name")
	}
}
