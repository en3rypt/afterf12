package auth

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func fail(l *Limiter, ip string, n int) {
	for range n {
		l.Fail(ip)
	}
}

func TestLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ip, other = "192.168.0.2", "192.168.0.3"
		l := NewLimiter(nil)
		wantBlocked := func(ip string, want bool, when string) {
			t.Helper()
			if l.Blocked(ip) != want {
				t.Errorf("%s: Blocked = %v, want %v", when, !want, want)
			}
		}

		wantBlocked(ip, false, "no failures")
		fail(l, ip, 9)
		wantBlocked(ip, false, "9 failures")
		l.Fail(ip)
		wantBlocked(ip, true, "10 failures")
		wantBlocked(other, false, "another address")

		// The block ends 60 s after the tenth failure; later ones do not extend it.
		time.Sleep(30 * time.Second)
		fail(l, ip, 20)
		time.Sleep(30*time.Second - time.Millisecond)
		wantBlocked(ip, true, "just before 60 s")
		time.Sleep(time.Millisecond)
		wantBlocked(ip, false, "after 60 s")
		fail(l, ip, 9)
		wantBlocked(ip, false, "9 failures after a block")
		l.Fail(ip)
		wantBlocked(ip, true, "10 failures after a block")

		// Only failures of the last 60 s count.
		fail(l, other, 5)
		time.Sleep(61 * time.Second)
		fail(l, other, 9)
		wantBlocked(other, false, "failures spread out")
		l.Fail(other)
		wantBlocked(other, true, "10 failures within 60 s")

		// The window slides.
		const slow = "192.168.0.4"
		for range 30 {
			l.Fail(slow)
			time.Sleep(7 * time.Second)
		}
		wantBlocked(slow, false, "one failure every 7 s")
	})
}

func TestLimiterKeepsNewestAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := NewLimiter(nil)
		fail(l, "first", 10)
		fail(l, "second", 10)
		for i := range maxIPs - 2 {
			l.Fail(strconv.Itoa(i))
		}
		if !l.Blocked("first") || !l.Blocked("second") {
			t.Fatal("an address was dropped before the limit")
		}
		l.Fail("one more")
		if l.Blocked("first") {
			t.Error("the oldest address was kept")
		}
		if !l.Blocked("second") {
			t.Error("the second oldest address was dropped")
		}
		if len(l.ips) != maxIPs || len(l.order) != maxIPs {
			t.Errorf("%d addresses and %d in order, want %d", len(l.ips), len(l.order), maxIPs)
		}
	})
}
