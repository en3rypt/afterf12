package template

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// keyAt1 is a key of a file of format 1, which had 24 places.
func keyAt1(label string, slot, w, h int, action string) string {
	return fmt.Sprintf(`{"slot":%d,"w":%d,"h":%d,"label":"%s","icon":{"type":"auto"},"hold":false,"action":%s}`,
		slot, w, h, label, action)
}

func file1Pages(pages ...string) string {
	return `{"kind":"deck-template","format":1,"name":"T","note":"","pages":[` + strings.Join(pages, ",") + `]}`
}

func page1(id, name string, keys ...string) string {
	return `{"id":"` + id + `","name":"` + name + `","kind":"keys","keys":[` + strings.Join(keys, ",") + `]}`
}

// A file of format 1 is still read, and its pages are changed as the settings of
// version 11 are: no key lost, the keys that find no place on a page after it.
func TestReadFormat1(t *testing.T) {
	const lock = `{"type":"system","op":"lock"}`
	var full []string
	// Not listed in the order of their places.
	for slot := 23; slot >= 0; slot-- {
		full = append(full, keyAt1(fmt.Sprint(slot), slot, 1, 1, lock))
	}
	parts := mustRead(t, file1Pages(
		page1("start", "Start", keyAt1("to desk", 0, 1, 1, `{"type":"page","page":"desk"}`)),
		page1("desk", "Desk", full...),
		page1("large", "Large", keyAt1("a", 0, 2, 2, lock), keyAt1("b", 2, 2, 2, lock), keyAt1("c", 8, 2, 2, lock),
			keyAt1("d", 10, 2, 2, lock), keyAt1("e", 16, 2, 2, lock)),
		`{"id":"s","name":"Sessions","kind":"sessions"}`,
	))
	line := func(p model.Page) string {
		var keys []string
		for _, k := range p.Keys {
			keys = append(keys, fmt.Sprintf("%s@%d", k.Label, k.Slot))
		}
		return p.Name + ": " + strings.Join(keys, " ")
	}
	var got []string
	for _, p := range parts.Pages {
		got = append(got, line(p))
	}
	want := []string{
		"Start: to desk@2",
		"Desk: 13@17 12@16 11@15 10@14 9@13 8@12 7@11 6@10 5@9 4@8 3@5 2@4 1@3 0@2",
		"Desk 2: 14@2 15@3 16@4 17@5 18@8 19@9 20@10 21@11 22@12 23@13",
		"Large: a@2 b@4",
		"Large 2: c@2 d@4",
		"Large 3: e@2",
		"Sessions: ",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("pages:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	desk, large := parts.Pages[1], parts.Pages[3]
	for i, p := range parts.Pages {
		moved := ""
		switch i {
		case 2:
			moved = desk.ID
		case 4, 5:
			moved = large.ID
		}
		if p.Moved != moved || !model.ValidID(p.ID) {
			t.Errorf("page %d: ID %q, moved %q, want %q", i, p.ID, p.Moved, moved)
		}
	}
	if parts.Pages[2].ID != desk.ID+"_2" || parts.Pages[5].ID != large.ID+"_3" {
		t.Errorf("IDs %q and %q", parts.Pages[2].ID, parts.Pages[5].ID)
	}
	if to := parts.Pages[0].Keys[0].Action.Page; to != desk.ID {
		t.Errorf("the page key leads to %q, not to %q", to, desk.ID)
	}
	if err := store.Validate(added(parts, true, true)); err != nil {
		t.Fatal(err)
	}

	// Written again, it is of format 2 and says nothing of what moved.
	c := added(parts, true, true)
	ids := []string{}
	for _, p := range c.Profiles[1].Pages {
		ids = append(ids, p.ID)
	}
	f, err := Export(c, model.TemplateExport{Profile: c.Profiles[1].ID, Pages: ids, Name: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.Text, `"format": 2`) || strings.Contains(f.Text, `"moved"`) {
		t.Errorf("the file:\n%s", f.Text)
	}
}

// What is wrong in a file of format 1 is named where the file has it, although
// pages were put in between and keys moved.
func TestFormat1Places(t *testing.T) {
	const lock = `{"type":"system","op":"lock"}`
	var full []string
	for slot := range 24 {
		full = append(full, keyAt1("k", slot, 1, 1, lock))
	}
	first := page1("p1", "One", full...)
	bad := slices.Clone(full)
	bad[20] = keyAt1(strings.Repeat("x", 41), 20, 1, 1, lock) // moves to a second page
	for _, c := range []struct{ name, text, want string }{
		{"a label on a key that moves", file1Pages(first, page1("p2", "Two", bad...)), "pages[1].keys[20].label"},
		{"the name of a later page", file1Pages(first, page1("p2", "")), "pages[1].name"},
		{"a key of a later page", file1Pages(first, page1("p2", "Two", keyAt1("k", 0, 3, 1, lock))), "pages[1].keys[0].w"},
		// The page is left as it is and checked with the places of today, so the
		// first thing wrong is named, not the size.
		{"a size that is none on a full page", file1Pages(page1("p1", "One", append(slices.Clone(full[:23]), keyAt1("k", 23, 1, 0, lock))...)),
			"pages[0].keys[0].slot"},
	} {
		_, err := Read([]byte(c.text))
		if err == nil || err.Error() != "This template is damaged: "+c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
}

// A key's colour goes into a file and comes back.
func TestColourOutAndIn(t *testing.T) {
	k := key("k1", 0, "Lock", model.Action{Type: model.ActSystem, Op: model.OpLock})
	k.Colour = "pink"
	f := mustExport(t, config(t, nil, keysPage("p", k)), "p")
	if !strings.Contains(f.Text, `"colour": "pink"`) {
		t.Errorf("the file:\n%s", f.Text)
	}
	if got := mustRead(t, f.Text).Pages[0].Keys[0].Colour; got != "pink" {
		t.Errorf("colour %q", got)
	}
}
