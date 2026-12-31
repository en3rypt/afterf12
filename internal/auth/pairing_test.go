package auth

import (
	"bytes"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// wantStatus fails the test when the status of an offer differs.
func wantStatus(t *testing.T, p *Pairing, id, status, device string) {
	t.Helper()
	gotStatus, gotDevice := p.Status(id)
	if gotStatus != status || gotDevice != device {
		t.Errorf("Status = %q, %q; want %q, %q", gotStatus, gotDevice, status, device)
	}
}

// wantDead fails the test when an offer can still be used.
func wantDead(t *testing.T, p *Pairing, id string) {
	t.Helper()
	if _, ok := p.Secret(id); ok {
		t.Error("Secret still returns the secret")
	}
	if key, may, err := p.Complete(id, "d_late"); key != nil || may != nil || !errors.Is(err, ErrGone) {
		t.Errorf("Complete: %v, want ErrGone and no key", err)
	}
}

func TestPairOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		id, secretB64, exp := p.New(model.FullControl(), PairLife)
		if !model.ValidID(id) || !strings.HasPrefix(id, "p_") || len(id) != len("p_")+20 {
			t.Errorf("pair ID %q has the wrong form", id)
		}
		if !exp.Equal(time.Now().Add(2 * time.Minute)) {
			t.Errorf("expiry is %v after now, want 2m", time.Until(exp))
		}
		secret, err := base64.RawURLEncoding.DecodeString(secretB64)
		if err != nil || len(secret) != 16 {
			t.Fatalf("the secret is not 16 bytes of base64url: %v", err)
		}
		wantStatus(t, p, id, "waiting", "")
		got, ok := p.Secret(id)
		if !ok || !bytes.Equal(got, secret) {
			t.Fatal("Secret does not return the offered secret")
		}

		key, _, err := p.Complete(id, testDevice)
		if err != nil || !bytes.Equal(key, DeviceKey(secret, testDevice)) {
			t.Fatalf("Complete does not return the device key: %v", err)
		}
		wantStatus(t, p, id, "paired", testDevice)
		wantDead(t, p, id)
		wantStatus(t, p, id, "paired", testDevice)

		wantDead(t, p, "p_unknown")
		wantStatus(t, p, "p_unknown", "expired", "")
	})
}

func TestPairExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		id, _, _ := p.New(model.FullControl(), PairLife)
		time.Sleep(2*time.Minute - time.Millisecond)
		if _, ok := p.Secret(id); !ok {
			t.Error("the offer died before 2 minutes")
		}
		wantStatus(t, p, id, "waiting", "")
		time.Sleep(time.Millisecond)
		wantStatus(t, p, id, "expired", "")
		wantDead(t, p, id)

		// A used offer stays paired after its life ends.
		used, _, _ := p.New(model.FullControl(), PairLife)
		if _, _, err := p.Complete(used, testDevice); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		wantStatus(t, p, used, "paired", testDevice)
	})
}

func TestNewOfferEndsOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		first, firstSecret, _ := p.New(model.FullControl(), PairLife)
		second, secondSecret, _ := p.New(model.FullControl(), PairLife)
		if first == second || firstSecret == secondSecret {
			t.Fatal("two offers share an ID or a secret")
		}
		wantStatus(t, p, first, "expired", "")
		wantDead(t, p, first)
		wantStatus(t, p, second, "waiting", "")

		// A new offer does not end a used one.
		if _, _, err := p.Complete(second, testDevice); err != nil {
			t.Fatal(err)
		}
		p.New(model.FullControl(), PairLife)
		wantStatus(t, p, second, "paired", testDevice)

		// The last 8 offers are remembered.
		for range 6 {
			p.New(model.FullControl(), PairLife)
		}
		wantStatus(t, p, second, "paired", testDevice)
		p.New(model.FullControl(), PairLife)
		wantStatus(t, p, second, "expired", "")
		if len(p.offers) != 8 {
			t.Errorf("%d offers are kept, want 8", len(p.offers))
		}
	})
}

func TestEndOffer(t *testing.T) {
	p := NewPairing(nil)
	id, _, _ := p.New(model.FullControl(), PairLife)
	p.End("p_unknown")
	p.End("")
	wantStatus(t, p, id, "waiting", "")
	if _, ok := p.Secret(id); !ok {
		t.Error("an unknown ID ended the offer")
	}

	p.End(id)
	wantStatus(t, p, id, "expired", "")
	wantDead(t, p, id)
	p.End(id)
	wantStatus(t, p, id, "expired", "")

	// A new offer still works, and ending it after use changes nothing.
	used, _, _ := p.New(model.FullControl(), PairLife)
	wantStatus(t, p, used, "waiting", "")
	if _, _, err := p.Complete(used, testDevice); err != nil {
		t.Fatal(err)
	}
	p.End(used)
	wantStatus(t, p, used, "paired", testDevice)
	wantDead(t, p, used)
}

// A code that was made to be typed can be ended on its own. A picture's code and
// a used one stay as they are.
func TestEndTyped(t *testing.T) {
	p := NewPairing(nil)
	wantWhy := func(id, what string) {
		t.Helper()
		if got, _ := p.Why(id); got != what {
			t.Errorf("Why = %q, want %q", got, what)
		}
	}

	typed, _, _ := p.New(model.FullControl(), TypedLife)
	p.EndTyped()
	wantStatus(t, p, typed, "expired", "")
	wantDead(t, p, typed)
	wantWhy(typed, "expired")

	pictured, _, _ := p.New(model.FullControl(), PairLife)
	p.EndTyped()
	wantStatus(t, p, pictured, "waiting", "")
	if _, _, err := p.Complete(pictured, testDevice); err != nil {
		t.Errorf("a picture's code: %v", err)
	}

	used, _, _ := p.New(model.FullControl(), TypedLife)
	if _, _, err := p.Complete(used, testDevice); err != nil {
		t.Fatal(err)
	}
	p.EndTyped()
	wantStatus(t, p, used, "paired", testDevice)
	wantWhy(used, "used")
}

// Why tells the editor what a phone was refused for: only an offer that is still
// kept is called expired or used.
func TestWhy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		wantWhy := func(id, what string, made time.Time) {
			t.Helper()
			if got, at := p.Why(id); got != what || !at.Equal(made) {
				t.Errorf("Why = %q, %v; want %q, %v", got, at, what, made)
			}
		}
		wantWhy("p_nothing", "unknown", time.Time{})

		made := time.Now()
		id, _, _ := p.New(model.FullControl(), PairLife)
		wantWhy(id, "unknown", made) // live: only its signature can have been wrong
		time.Sleep(PairLife)
		wantWhy(id, "expired", made)

		made = time.Now()
		id, _, _ = p.New(model.FullControl(), TypedLife)
		if _, _, err := p.Complete(id, testDevice); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		wantWhy(id, "used", made)

		made = time.Now()
		ended, _, _ := p.New(model.FullControl(), PairLife)
		p.New(model.FullControl(), PairLife) // a newer one ends it
		wantWhy(ended, "expired", made)
		for range pairsKept {
			p.New(model.FullControl(), PairLife)
		}
		wantWhy(ended, "unknown", time.Time{})
	})
}

func TestCompleteReturnsRights(t *testing.T) {
	p := NewPairing(nil)
	for _, rights := range []model.List[string]{model.FullControl(), {model.MayKeys}, {}, nil} {
		given := slices.Clone(rights)
		id, _, _ := p.New(given, PairLife)
		// The offer keeps its own copy.
		if len(given) > 0 {
			given[0] = model.MaySessions
		}
		key, may, err := p.Complete(id, testDevice)
		if err != nil || key == nil || !slices.Equal(may, rights) {
			t.Errorf("offer with %v: may %v, key %v, %v", rights, may, key != nil, err)
		}
	}
}
