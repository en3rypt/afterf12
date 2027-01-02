package template

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// The keys that are left out are named, each with why. Every key here is made by
// the test.
func TestMissingNamed(t *testing.T) {
	key := func(slot int, label, extra, action string) string {
		return fmt.Sprintf(`{"slot":%d,"w":1,"h":1,"label":%q,"icon":{"type":"auto"},"hold":false,%s"action":%s}`,
			slot, label, extra, action)
	}
	keys := []string{
		key(free(0), "Kept", "", `{"type":"url","url":"https://example.com"}`),
		key(free(1), "Timer", "", `{"type":"timer.start"}`),
		key(free(2), "Volume", "", `{"type":"system","op":"volume.half"}`),
		key(free(3), "New field", `"shape":"round",`, `{"type":"url","url":"https://example.com"}`),
		key(free(4), "New setting", "", `{"type":"url","url":"https://example.com","how":"fast"}`),
		key(free(5), "Newer macro", "", `{"type":"macro","macro":"macro1"}`),
		key(free(6), "No macro", "", `{"type":"macro","macro":"none"}`),
		key(free(7), "No prompt", "", `{"type":"claude.prompt","prompt":"none"}`),
		key(free(8), "No page", "", `{"type":"page","page":"none"}`),
		key(free(9), "No project", "", `{"type":"claude.new","project":"none","prompt":"x","mode":"background"}`),
		key(free(10), "No app", "", `{"type":"app","app":"com.example.none"}`),
		key(free(11), "A profile", "", `{"type":"profile","profile":"main"}`),
		key(free(12), "Hid\u202eden", "", `{"type":"timer.start"}`),
	}
	text := `{"kind":"deck-template","format":2,"name":"Some","note":"",
"apps":{},"projects":[],"prompts":[],
"macros":[{"id":"macro1","name":"Newer","icon":{"type":"auto"},"steps":[{"type":"teleport"}]}],
"pages":[{"id":"page1","name":"Desk","kind":"keys","keys":[` + strings.Join(keys, ",") + `]}]}`
	parts, err := Read([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	missing := func(label, why string) model.MissingKey {
		return model.MissingKey{Page: "Desk", Label: label, Why: why}
	}
	want := model.List[model.MissingKey]{
		missing("Timer", "kind"), missing("Volume", "kind"), missing("New field", "field"),
		missing("New setting", "field"), missing("Newer macro", "macro"), missing("No macro", "macro"),
		missing("No prompt", "target"), missing("No page", "target"), missing("No project", "target"),
		missing("No app", "target"), missing("A profile", "target"), missing("", "kind"),
	}
	if !slices.Equal(parts.Missing, want) {
		t.Errorf("missing = %+v", parts.Missing)
	}
	if len(parts.Pages[0].Keys) != 1 || !slices.Equal(parts.LeftOut, model.List[string]{"12 keys need a newer version and are left out."}) {
		t.Errorf("parts = %+v %q", parts.Pages, parts.LeftOut)
	}

	// Nothing left out is an empty list.
	parts, err = Read([]byte(file1("", "", "")))
	if err != nil || parts.Missing == nil || len(parts.Missing) != 0 {
		t.Errorf("%v %#v", err, parts.Missing)
	}
}

// A refused file comes with what was found right, in the order it is looked at:
// it can be read, it is a template, it is not newer, not damaged, and it holds
// no hidden characters.
func TestReadChecks(t *testing.T) {
	const head = `"kind":"deck-template","format":2,"name":"N","note":""`
	for name, c := range map[string]struct {
		text   string
		passed int
	}{
		"too large":          {strings.Repeat(" ", maxBytes+1), 0},
		"not text":           {"\xff\xfe", 0},
		"not JSON":           {"{", 0},
		"not an object":      {"[1]", 1},
		"another kind":       {`{"kind":"other"}`, 1},
		"no kind":            {`{}`, 1},
		"newer":              {`{"kind":"deck-template","format":3}`, 2},
		"no format":          {`{"kind":"deck-template"}`, 3},
		"a name twice":       {`{` + head + `,"name":"M"}`, 3},
		"an unknown field":   {`{` + head + `,"extra":1}`, 3},
		"no list":            {`{` + head + `,"macros":5}`, 3},
		"no name":            {`{"kind":"deck-template","format":2}`, 3},
		"a wrong ID":         {`{` + head + `,"pages":[{"id":"Not an ID","name":"P","kind":"keys","keys":[]}]}`, 3},
		"a rule of the deck": {`{` + head + `,"pages":[{"id":"page1","name":"","kind":"keys","keys":[]}]}`, 3},
		"hidden characters": {`{` + head + `,"prompts":[{"id":"prompt1","name":"P","text":"a\u202eb"}],` +
			`"pages":[{"id":"page1","name":"P","kind":"keys","keys":[]}]}`, 4},
		// Damage is looked for in the whole file first: "not damaged" is not said
		// before the deck's rules were looked at.
		"hidden characters and a rule of the deck": {`{` + head + `,"prompts":[{"id":"prompt1","name":"P","text":"a\u202eb"}],` +
			`"pages":[{"id":"page1","name":"","kind":"keys","keys":[]}]}`, 3},
	} {
		_, err := Read([]byte(c.text))
		if err == nil {
			t.Errorf("%s: not refused", name)
			continue
		}
		want := make([]bool, c.passed+1)
		for i := range c.passed {
			want[i] = true
		}
		if got := Checks(err); !slices.Equal(got, want) {
			t.Errorf("%s: %v (%v), want %v", name, got, err, want)
		}
	}
	if got := Checks(nil); got != nil {
		t.Errorf("no error: %v", got)
	}
}
