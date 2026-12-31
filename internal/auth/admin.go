package auth

import (
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
)

const (
	codeLife  = 60 * time.Second
	tokenLife = 12 * time.Hour
	maxCodes  = 5
	maxTokens = 10
)

// grant is a code or a token. Only its SHA-256 is kept.
type grant struct {
	sum [sha256.Size]byte
	exp time.Time
}

// grants lists the grants of one kind, oldest first.
type grants []grant

// add appends value and drops the expired grants, then the oldest above limit.
func (g grants) add(value string, now time.Time, life time.Duration, limit int) grants {
	g = slices.DeleteFunc(g, func(x grant) bool { return !now.Before(x.exp) })
	g = append(g, grant{sum: sha256.Sum256([]byte(value)), exp: now.Add(life)})
	if len(g) > limit {
		g = slices.Delete(g, 0, len(g)-limit)
	}
	return g
}

// find returns the index of the live grant for value, or -1.
func (g grants) find(value string, now time.Time) int {
	sum := sha256.Sum256([]byte(value))
	return slices.IndexFunc(g, func(x grant) bool { return x.sum == sum && now.Before(x.exp) })
}

// Admin holds the login codes and session tokens of the editor.
type Admin struct {
	clock func() time.Time
	start string // tells this start of the program from any other

	mu     sync.Mutex
	codes  grants
	tokens grants
}

// NewAdmin returns an Admin with no codes or tokens. A nil clock means time.Now.
func NewAdmin(clock func() time.Time) *Admin {
	return &Admin{clock: clockOrNow(clock), start: model.NewID("s")}
}

// Start returns a random name of this start of the program. It says nothing but
// that: a page that sees another one knows that its token is gone with the
// program that gave it.
func (a *Admin) Start() string { return a.start }

// NewCode returns a login code that works once within 60 s.
func (a *Admin) NewCode() string {
	code := model.NewToken(16)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.codes = a.codes.add(code, a.clock(), codeLife, maxCodes)
	return code
}

// Login exchanges a live code for a token that lasts 12 h.
func (a *Admin) Login(code string) (token string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock()
	i := a.codes.find(code, now)
	if i < 0 {
		return "", false
	}
	a.codes = slices.Delete(a.codes, i, i+1)
	token = model.NewToken(32)
	a.tokens = a.tokens.add(token, now, tokenLife, maxTokens)
	return token, true
}

// Check reports whether token is a live session token.
func (a *Admin) Check(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tokens.find(token, a.clock()) >= 0
}
