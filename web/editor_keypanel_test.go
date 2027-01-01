package web

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// What a key needs is true, false or not known (null). Not known is never said
// to be missing, and the panel shows it as such.
func TestNeedsHonest(t *testing.T) {
	needs := readFile(t, "admin/needs.js")
	for _, want := range []string{
		"facts.input ? facts.input.allowed : null",
		"facts.claude ? facts.claude.follow : null",
		"if (!devices) return [row(null, all)];",
		"known ? false : null",
		"row(facts.encrypted,",
	} {
		if !strings.Contains(needs, want) {
			t.Errorf("needs.js does not have %q", want)
		}
	}
	for _, other := range []string{"!!", "Boolean(", "?? false", "|| false"} {
		if strings.Contains(needs, other) {
			t.Errorf("needs.js has %q, which makes not known into no", other)
		}
	}
	panel := readFile(t, "admin/keypanel.js")
	if !strings.Contains(panel, "null: ['help', 'unknown', '']") {
		t.Error("keypanel.js does not show what is not known with its own picture")
	}
}

// A shortcut of modifiers alone is the one unfinished key that is not saved: the
// panel says so under the field, in place of the program's short refusal.
func TestShortcutUnsavedSaid(t *testing.T) {
	panel := readFile(t, "admin/keypanel.js")
	for _, want := range []string{
		`const UNSAVED = " It isn't saved until then.";`,
		"if (text && name === 'keys' && action.keys) text += UNSAVED;",
	} {
		if !strings.Contains(panel, want) {
			t.Errorf("keypanel.js does not have %q", want)
		}
	}
	said := bodyOf(t, "admin/layout.js", "function sayRefused(")
	if !strings.Contains(said, "if (invalid.field === 'action.keys' && lacks(selectedKey())) return;") {
		t.Error("layout.js says the refusal of such a shortcut as well")
	}
}

// The picture of a shortcut's key is the one the phone gets: the signs while
// they are not too wide for a key, and else the keyboard. The program and the
// editor draw the line at the same place.
func TestShortcutPictureAsOnThePhone(t *testing.T) {
	data, err := os.ReadFile("../internal/actions/layout.go")
	if err != nil {
		t.Fatal(err)
	}
	number := func(name string) string {
		t.Helper()
		m := regexp.MustCompile(`\b` + name + `\s*=\s*(\d+)`).FindSubmatch(data)
		if m == nil {
			t.Fatalf("layout.go has no %s", name)
		}
		return string(m[1])
	}
	want := "parseKeys(keys).mods.length <= " + number("maxModifiers") +
		" && Array.from(signs).length <= " + number("maxSigns") + " ? signs : ''"
	if !strings.Contains(readFile(t, "admin/typing.js"), want) {
		t.Errorf("typing.js does not have %s", want)
	}
	inOrder(t, "the art of a shortcut", bodyOf(t, "admin/keypanel.js", "export function artOf("),
		"const signs = shortcutPicture(action.keys);",
		"if (signs) return { text: signs };",
		"return { symbol: TYPES[action.type]?.[1] };")
}

// Every kind of key has a sentence on what it does, or is named as one without.
func TestKeySentences(t *testing.T) {
	block := func(file, open, end string) string {
		_, rest, found := strings.Cut(readFile(t, file), open)
		body, _, closed := strings.Cut(rest, end)
		if !found || !closed {
			t.Fatalf("%s has no %q", file, open)
		}
		return body
	}
	name := regexp.MustCompile(`(?m)^  '?([a-z]+(?:\.[a-z]+)?)'?:`)
	has := map[string]bool{}
	for _, m := range name.FindAllStringSubmatch(block("admin/keypanel.js", "const DOES = {", "\n};"), -1) {
		has[m[1]] = true
	}
	without := block("admin/keypanel.js", "const NO_SENTENCE = [", "];")
	types := name.FindAllStringSubmatch(block("admin/kinds.js", "export const TYPES = {", "\n};"), -1)
	if len(types) == 0 {
		t.Fatal("no types in kinds.js")
	}
	for _, m := range types {
		if !has[m[1]] && !strings.Contains(without, "'"+m[1]+"'") {
			t.Errorf("keypanel.js says nothing about what %s does", m[1])
		}
	}
}

// The panel of a key offers the program's six colours and "Automatic", each with
// its name, as one choice. "Automatic" is saved as no field.
func TestKeyColours(t *testing.T) {
	panel, colours := readFile(t, "admin/keypanel.js"), readFile(t, "admin/colours.js")
	list := regexp.MustCompile(`(?s)const COLOURS = \[(.*?)\n\];`).FindStringSubmatch(colours)
	if list == nil {
		t.Fatal("colours.js has no COLOURS")
	}
	var words, names []string
	for _, m := range regexp.MustCompile(`\['([a-z]*)', '([A-Z][a-z]+)'\]`).FindAllStringSubmatch(list[1], -1) {
		words, names = append(words, m[1]), append(names, m[2])
	}
	if want := append([]string{""}, model.Colours...); !slices.Equal(words, want) {
		t.Errorf("colours.js offers the colours %q, want %q", words, want)
	}
	if want := []string{"Automatic", "Blue", "Sky", "Violet", "Teal", "Pink", "Grey"}; !slices.Equal(names, want) {
		t.Errorf("colours.js calls the colours %q, want %q", names, want)
	}
	choose := bodyOf(t, "admin/keypanel.js", "function chooseColour(")
	for _, want := range []string{"if (word) key.colour = word;", "else delete key.colour;"} {
		if !strings.Contains(choose, want) {
			t.Errorf("keypanel.js: chooseColour does not have %q", want)
		}
	}
	for _, want := range []string{
		"role: 'radiogroup'", "'aria-label': 'Colour'", "role: 'radio'", "`${name} (${",
	} {
		if !strings.Contains(colours, want) {
			t.Errorf("colours.js does not have %s", want)
		}
	}
	if !strings.Contains(panel, `"An app's own picture keeps its colours."`) {
		t.Error("keypanel.js does not say why a picture has no colours")
	}
	if !strings.Contains(panel, "!widget && markField(key)") {
		t.Error("keypanel.js offers a mark or a colour to a tile or the slider")
	}
}

// "Colour" for several chosen keys sets or removes it on each that can have one,
// as one step of undo, and says how many it changed and how many can't have one.
// A key has one only where "Icon" stands, and not on an app's own picture.
func TestSeveralColours(t *testing.T) {
	inOrder(t, "the panel of several keys", bodyOf(t, "admin/pages.js", "function keysPanel("),
		"severalColours(ed, keys, { marked: (k) => !isWidget(k.action.type), picture: (k) => ownPicture(ed, k) }),",
		"pressing(keys)")
	src := readFile(t, "admin/colours.js")
	body := bodyOf(t, "admin/colours.js", "export function severalColours(")
	inOrder(t, "the keys that can", body,
		"const icons = keys.filter(marked);",
		"const some = icons.filter((key) => !picture(key));",
		"const others = keys.length - some.length;")
	inOrder(t, "a choice", bodyOf(t, "admin/colours.js", "function choose(word)"),
		"ed.change(() => {",
		"if (word) key.colour = word;",
		"else delete key.colour;",
		"Changed the colour of ${changed.length}",
		"ed.undoLast")
	if n := strings.Count(src, "ed.change("); n != 1 {
		t.Errorf("colours.js changes the deck in %d places, want one", n)
	}
	if !strings.Contains(src, "`${others} can't have a colour.`") && !strings.Contains(src, "` ${others} can't have a colour.`") {
		t.Error("colours.js does not say how many keys can't have a colour")
	}
}

// The mark of a key is a button, and its picture is drawn anew while a field is
// left: a press must not be the picture's, or the first click after typing is
// lost.
func TestMarkTakesTheFirstClick(t *testing.T) {
	held := slices.ContainsFunc(cssFile(t, "admin/keypanel.css"), func(rule cssRule) bool {
		return rule.at == "" && rule.selector == ".k-mark > *" &&
			slices.Contains(rule.decls, [2]string{"pointer-events", "none"})
	})
	if !held {
		t.Error("keypanel.css: the picture in .k-mark takes the press")
	}
}

// Rule 150: the editor draws a key with the phone's own drawing, and shows no
// reading that it doesn't have. Only face.js, preview.js and sample.js hand
// anything to that drawing, and face.js has nothing to hand but the
// configuration.
func TestRule150(t *testing.T) {
	comments := regexp.MustCompile(`(?m)(^\s*|\s)//( .*)?$`)
	code := func(name string) string { return comments.ReplaceAllString(readFile(t, name), "") }
	// resting as tiles.js gives it: called, as a member or taken apart. A word of its own elsewhere is none.
	draws := regexp.MustCompile(`\bpaintKey\b|\bresting\s*\(|\.resting\b|\(\{\s*resting\b`)
	drawing := []string{"admin/face.js", "admin/preview.js", "admin/sample.js"}
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" || slices.Contains(drawing, name) {
			continue
		}
		if found := draws.FindString(code(name)); found != "" {
			t.Errorf("%s names %s", name, found)
		}
	}
	face := code("admin/face.js")
	for _, m := range regexp.MustCompile(`\bed\.(\w+)`).FindAllStringSubmatch(face, -1) {
		if m[1] != "config" && m[1] != "apps" {
			t.Errorf("face.js reads ed.%s", m[1])
		}
	}
	for _, other := range []string{"fetch(", "api.", "/admin/", "EventSource", "localStorage", "facts"} {
		if strings.Contains(face, other) {
			t.Errorf("face.js has %q", other)
		}
	}
}
