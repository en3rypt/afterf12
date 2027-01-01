package web

import (
	"strings"
	"testing"
)

// The phone tells the computer what is on its screen, for the editor's help: the
// profile and whether it is pinned. It tells at most once in 2 s and what is true
// by then, only while the page is visible, and anew over each connection, as the
// computer forgets with each. Nothing comes of a failure.
func TestPhoneShown(t *testing.T) {
	deck, app := readFile(t, "phone/deck.js"), readFile(t, "phone/app.js")
	_, rest, found := strings.Cut(deck, "\n  function tell() {\n")
	tell, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatal("tell not found")
	}
	// Not while another word must wait, in a hidden page, after the phone was
	// removed, without a connection or before there is something to tell.
	inOrder(t, "tell", tell,
		"if (wait || document.hidden || root.hidden || data.link !== 'on' || !profile) return;",
		"const pin = store.get('deck.pin');",
		"const pinned = pin === profile.id;",
		"if (!pinned && data.layout.profiles.some((p) => p.id === pin)) return;",
		"const say = `${profile.id} ${pinned}`;",
		"if (say === told && data.stream === over) return;",
		"told = say;", "over = data.stream;",
		"wait = setTimeout(", "wait = 0;", "tell();", "}, 2000);",
		"shown({ profile: profile.id, pinned }).catch(() => {});")

	// Every change on the screen passes update, which ends with telling it.
	_, rest, found = strings.Cut(deck, "\n  function update(next) {\n")
	update, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatal("update not found")
	}
	inOrder(t, "update", update, "rebuild();", "paintStatus();", "tell();")

	// A connection counts from its layout on: the program sends its hello again
	// while the connection lasts.
	inOrder(t, "onEvent", jsBody(t, app, "function start(device) {"),
		"if (name === 'layout') {", "data.stream = net.stream();", "refresh();",
		"shown: (what) => net.act('/api/shown', what),")
	if !strings.Contains(readFile(t, "phone/net.js"), "stream: () => stream,") {
		t.Error("net.js does not name its connection")
	}

	// One place sends it, signed and numbered as every other request.
	n := 0
	for _, name := range files(t, "phone", "extra", "shared") {
		if strings.HasSuffix(name, ".js") {
			n += strings.Count(readFile(t, name), "/api/shown")
		}
	}
	if n != 1 {
		t.Errorf("/api/shown is named %d times, want once", n)
	}
}
