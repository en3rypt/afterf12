package auth

import (
	"bytes"
	"encoding/base64"
	"errors"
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
	if key, err := p.Complete(id, "d_late"); key != nil || !errors.Is(err, ErrGone) {
		t.Errorf("Complete: %v, want ErrGone and no key", err)
	}
}

func TestPairOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		id, secretB64, exp := p.New()
		if !model.ValidID(id) || !strings.HasPrefix(id, "p_") || len(id) != len("p_")+16 {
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

		key, err := p.Complete(id, testDevice)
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
		id, _, _ := p.New()
		time.Sleep(2*time.Minute - time.Millisecond)
		if _, ok := p.Secret(id); !ok {
			t.Error("the offer died before 2 minutes")
		}
		wantStatus(t, p, id, "waiting", "")
		time.Sleep(time.Millisecond)
		wantStatus(t, p, id, "expired", "")
		wantDead(t, p, id)

		// A used offer stays paired after its life ends.
		used, _, _ := p.New()
		if _, err := p.Complete(used, testDevice); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		wantStatus(t, p, used, "paired", testDevice)
	})
}

func TestNewOfferEndsOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := NewPairing(nil)
		first, firstSecret, _ := p.New()
		second, secondSecret, _ := p.New()
		if first == second || firstSecret == secondSecret {
			t.Fatal("two offers share an ID or a secret")
		}
		wantStatus(t, p, first, "expired", "")
		wantDead(t, p, first)
		wantStatus(t, p, second, "waiting", "")

		// A new offer does not end a used one.
		if _, err := p.Complete(second, testDevice); err != nil {
			t.Fatal(err)
		}
		p.New()
		wantStatus(t, p, second, "paired", testDevice)

		// The last 8 offers are remembered.
		for range 6 {
			p.New()
		}
		wantStatus(t, p, second, "paired", testDevice)
		p.New()
		wantStatus(t, p, second, "expired", "")
		if len(p.offers) != 8 {
			t.Errorf("%d offers are kept, want 8", len(p.offers))
		}
	})
}
