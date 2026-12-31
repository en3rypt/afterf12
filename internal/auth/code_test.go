package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
)

// The code as it is typed: 26 letters and digits in groups of five, none of them
// I, L, O or U.
var spelled = regexp.MustCompile(`^([0-9ABCDEFGHJKMNPQRSTVWXYZ]{5}-){5}[0-9ABCDEFGHJKMNPQRSTVWXYZ]$`)

// readCode reads a spelled code back, as a phone does.
func readCode(t *testing.T, code string) []byte {
	t.Helper()
	const letters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var secret []byte
	bits, have := 0, 0
	for _, c := range strings.ReplaceAll(code, "-", "") {
		v := strings.IndexRune(letters, c)
		if v < 0 {
			t.Fatalf("a letter that is not of the alphabet in a code of %d characters", len(code))
		}
		bits, have = bits<<5|v, have+5
		if have >= 8 {
			have -= 8
			secret = append(secret, byte(bits>>have))
			bits &= 1<<have - 1
		}
	}
	if have != 2 || bits != 0 {
		t.Fatalf("%d bits are over, holding %d; want 2 that are zero", have, bits)
	}
	return secret
}

// followingID is the ID that follows from a secret, as a phone works it out.
func followingID(secret []byte) string {
	sum := sha256.Sum256(append([]byte("afterf12-pair-id-v1\n"), secret...))
	return "p_" + hex.EncodeToString(sum[:])[:20]
}

// Rule 142: a typed code is as strong as the picture: 128 random bits, one
// phone, one live code.
func TestRule142(t *testing.T) {
	secret := make([]byte, 16)
	for range 10000 {
		rand.Read(secret)
		code := Spell(secret)
		if !spelled.MatchString(code) {
			t.Fatalf("a code of %d characters has the wrong form", len(code))
		}
		if !slices.Equal(readCode(t, code), secret) {
			t.Fatal("a code does not read back as its secret")
		}
		id := pairID(secret)
		if id != followingID(secret) || !model.ValidID(id) {
			t.Fatal("the ID does not follow from the secret")
		}
	}

	for _, life := range []time.Duration{2 * time.Minute, 5 * time.Minute} {
		synctest.Test(t, func(t *testing.T) {
			p := NewPairing(nil)
			first, _, _ := p.New(model.FullControl(), life)
			id, encoded, exp := p.New(model.FullControl(), life)
			made, err := base64.RawURLEncoding.DecodeString(encoded)
			if err != nil || len(made) != 16 || id != followingID(made) {
				t.Fatal("the offer's ID does not follow from its secret")
			}
			if !exp.Equal(time.Now().Add(life)) {
				t.Errorf("expires in %v, want %v", time.Until(exp), life)
			}
			wantStatus(t, p, first, "expired", "") // one live code
			time.Sleep(life - time.Second)
			if _, _, err := p.Complete(id, testDevice); err != nil {
				t.Fatalf("a second before the end of %v: %v", life, err)
			}
			wantDead(t, p, id) // used once

			id, _, _ = p.New(model.FullControl(), life)
			time.Sleep(life)
			wantDead(t, p, id)
		})
	}
	if PairLife != 2*time.Minute || TypedLife != 5*time.Minute {
		t.Errorf("the lives are %v and %v", PairLife, TypedLife)
	}
}
