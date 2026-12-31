package web

import (
	"strings"
	"testing"
)

// A newer version of the deck is shown where the person is: Style is not built
// anew, which would lose the place in its choices. The choices, the preview and
// what is saved are then those of the newer deck.
func TestStyleTakesANewerDeck(t *testing.T) {
	update := bodyOf(t, "admin/look.js", "update(next) {")
	for _, want := range []string{"config = next;", "look = next.settings.look;", "input.checked =", "show();"} {
		if !strings.Contains(update, want) {
			t.Errorf("look.js: update has no %q", want)
		}
	}
	if strings.Contains(readFile(t, "admin/look.js"), "const look = ") {
		t.Error("look.js keeps the look it was built with")
	}
}
