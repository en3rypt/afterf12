package auth

import (
	"slices"
	"sync"
	"time"
)

const (
	failLimit  = 10
	failWindow = 60 * time.Second
	blockTime  = 60 * time.Second
	maxIPs     = 1024
)

type ipState struct {
	fails []time.Time // within failWindow
	until time.Time   // blocked before this time
}

// Limiter blocks an address after too many failures.
type Limiter struct {
	clock func() time.Time

	mu    sync.Mutex
	ips   map[string]*ipState
	order []string // the keys of ips, oldest first
}

// NewLimiter returns a Limiter with no failures. A nil clock means time.Now.
func NewLimiter(clock func() time.Time) *Limiter {
	return &Limiter{clock: clockOrNow(clock), ips: make(map[string]*ipState)}
}

// Fail counts a failure of ip. The tenth within 60 s blocks ip for 60 s.
// Failures during a block are not counted and do not extend it.
func (l *Limiter) Fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.ips[ip]
	if s == nil {
		if len(l.order) >= maxIPs {
			delete(l.ips, l.order[0])
			l.order = l.order[1:]
		}
		s = &ipState{}
		l.ips[ip] = s
		l.order = append(l.order, ip)
	}
	if now.Before(s.until) {
		return
	}
	s.fails = slices.DeleteFunc(s.fails, func(t time.Time) bool { return now.Sub(t) > failWindow })
	s.fails = append(s.fails, now)
	if len(s.fails) >= failLimit {
		s.until = now.Add(blockTime)
		s.fails = nil
	}
}

// Blocked reports whether ip is blocked now.
func (l *Limiter) Blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.ips[ip]
	return s != nil && l.clock().Before(s.until)
}
