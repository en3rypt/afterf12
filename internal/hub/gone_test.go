package hub

import (
	"slices"
	"testing"
)

// A device is told once its last stream has closed, however it closed, and not
// while it has another.
func TestOnGone(t *testing.T) {
	h := New()
	var gone []string
	h.OnGone(func(id string) {
		h.Online(id) // the hub may be used from here
		gone = append(gone, id)
	})
	open := func(device string) *Sub {
		t.Helper()
		s, err := h.Subscribe(device)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	told := func(what string, want ...string) {
		t.Helper()
		if !slices.Equal(gone, want) {
			t.Errorf("%s: told %v, want %v", what, gone, want)
		}
		gone = nil
	}

	first, second := open("d_a"), open("d_a")
	first.Close()
	told("one of two")
	second.Close()
	told("the last", "d_a")
	second.Close()
	told("again")

	// A fourth stream closes the oldest, and the device stays.
	for range 4 {
		open("d_a")
	}
	told("a fourth stream")

	open("d_b")
	h.Kick("d_a")
	told("kicked, with three streams", "d_a")
	open("d_c")
	h.Close()
	slices.Sort(gone)
	told("closing", "d_b", "d_c")
}
