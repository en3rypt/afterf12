package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// "All four rows are the same" can be chosen only after each row was ticked, and
// the ticks are never stored: they are held in memory, changed by their row
// alone, and sent nowhere.
func TestRule145(t *testing.T) {
	src := readFile(t, "admin/own.js")
	if !strings.Contains(src, "ticks: [false, false, false, false],") {
		t.Fatal("own.js does not begin with four rows that are not ticked")
	}
	// The button does nothing until every row is ticked, and says so.
	_, rest, found := strings.Cut(src, "const same = button(")
	body, _, closed := strings.Cut(rest, "}, { class:")
	if !found || !closed || !strings.HasPrefix(body, "another ? 'All four rows are the same, show a code' : 'All four rows are the same'") {
		t.Fatal("own.js: the button of the comparison is not found")
	}
	guard := "if (!progress.ticks.every(Boolean) || missing()) return;"
	first := strings.TrimSpace(strings.SplitN(body, "\n", 2)[1])
	if !strings.HasPrefix(first, guard) {
		t.Errorf("the button acts before it has seen that every row is ticked")
	}
	if !strings.Contains(src, "same.setAttribute('aria-disabled', String(why.textContent !== ''));") {
		t.Errorf("the button is not marked as switched off while a row is not ticked")
	}
	// What the comparison leads to is written nowhere else.
	for _, once := range []string{"compared: true", "finish(true)"} {
		if strings.Count(src, once) != 1 || !strings.Contains(body, once) {
			t.Errorf("own.js has %q outside the button of the comparison", once)
		}
	}
	// A row alone ticks a row.
	writes := regexp.MustCompile(`\bticks(\[[^\]]*\])?\s*=[^=]`).FindAllString(src, -1)
	if len(writes) != 1 || !strings.Contains(src, "progress.ticks[i] = !progress.ticks[i];") {
		t.Errorf("own.js writes the ticks in %d places, want in the row's click alone", len(writes))
	}
	for _, store := range []string{"localStorage", "sessionStorage", "indexedDB", "document.cookie", "caches."} {
		if strings.Contains(src, store) {
			t.Errorf("own.js has %q", store)
		}
	}
	sent := regexp.MustCompile(`api\.(post|patch|put)\([^;]*;`).FindAllString(src, -1)
	if len(sent) != 1 || sent[0] != "api.post('/admin/own', { do: what });" {
		t.Errorf("own.js sends %v, want the action alone", sent)
	}
}

// What the program says of a switch that could not be saved is told apart by its
// two sentences, which the editor has word for word.
func TestSwitchSentences(t *testing.T) {
	program, err := os.ReadFile("../cmd/deck/own.go")
	if err != nil {
		t.Fatal(err)
	}
	editor := strings.ReplaceAll(readFile(t, "admin/own.js"), `\'`, "'")
	for _, name := range []string{"msgNotSaved", "msgPhonesLost"} {
		m := regexp.MustCompile(name + `\s*=\s*"([^"]+)"`).FindSubmatch(program)
		if m == nil {
			t.Fatalf("%s not found", name)
		}
		if !strings.Contains(editor, "'"+string(m[1])+"';") {
			t.Errorf("own.js does not have the sentence of %s", name)
		}
	}
}
