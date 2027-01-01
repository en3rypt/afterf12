package web

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A newer version of the deck is shown where the person is: Style is not built
// anew, which would lose the place in its choices. Its look, its styles and its
// clock are then those of the newer deck, and the steps back, which led to the
// older one, are gone.
func TestStyleTakesANewerDeck(t *testing.T) {
	update := bodyOf(t, "admin/look.js", "update(next) {")
	for _, want := range []string{"config = next;", "past.length = 0;", "future.length = 0;", "showAll();"} {
		if !strings.Contains(update, want) {
			t.Errorf("look.js: update has no %q", want)
		}
	}
	// What is shown is read from the configuration at each drawing.
	all := bodyOf(t, "admin/look.js", "function showAll() {")
	for _, want := range []string{"config.settings.clock", "paintPanel();", "paintBar();", "showPreview();"} {
		if !strings.Contains(all, want) {
			t.Errorf("look.js: showAll has no %q", want)
		}
	}
	if regexp.MustCompile(`(?m)^ {2}(const|let) look = config\.settings\.look`).MatchString(readFile(t, "admin/look.js")) {
		t.Error("look.js keeps the look it was built with")
	}
}

// A style has twelve settings, each has a control, and a slider goes as far as
// the program takes.
func TestTwelve(t *testing.T) {
	maker := readFile(t, "admin/maker.js")
	var settings []string
	for _, m := range regexp.MustCompile(`(?m)^    \['(\w+)', '[A-Z]`).FindAllStringSubmatch(maker, -1) {
		settings = append(settings, m[1])
	}
	want := []string{"light", "hue", "tint", "contrast", "pools", "hue2", "surface", "corners", "gap", "weight", "mark", "hold"}
	if !slices.Equal(settings, want) {
		t.Errorf("maker.js has the settings %v, want %v", settings, want)
	}

	model, err := os.ReadFile("../internal/model/config.go")
	if err != nil {
		t.Fatal(err)
	}
	number := func(name string) int {
		t.Helper()
		m := regexp.MustCompile(`\b` + name + `\s*=\s*(\d+)`).FindSubmatch(model)
		if m == nil {
			t.Fatalf("config.go has no %s", name)
		}
		n, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	bounds := map[string][2]int{
		"hue": {0, number("MaxHue")}, "tint": {0, number("MaxTint")}, "hue2": {0, number("MaxHue")},
		"corners": {0, number("MaxCorners")}, "gap": {number("MinGap"), number("MaxGap")},
	}
	_, block, found := strings.Cut(maker, "const BOUNDS = {")
	block, _, closed := strings.Cut(block, "};")
	if !found || !closed {
		t.Fatal("BOUNDS not found")
	}
	got := map[string][2]int{}
	for _, m := range regexp.MustCompile(`(\w+): \[(\d+), (\d+)\]`).FindAllStringSubmatch(block, -1) {
		low, _ := strconv.Atoi(m[2])
		high, _ := strconv.Atoi(m[3])
		got[m[1]] = [2]int{low, high}
	}
	if len(got) != len(bounds) {
		t.Errorf("BOUNDS holds %v, want %v", got, bounds)
	}
	for name, want := range bounds {
		if got[name] != want {
			t.Errorf("the slider %s goes %v, want %v", name, got[name], want)
		}
	}
	if longest := number("MaxStyleName"); !strings.Contains(readFile(t, "admin/look.js"), "const LONGEST = "+strconv.Itoa(longest)+";") {
		t.Errorf("look.js does not take names of %d letters", longest)
	}
	// The words of the design that a person reads. A ring needs a plate.
	for _, want := range []string{"'Needs pools'", "'A ring needs a plate.'", "next.hold = 'line'", "'Bottom line'", "'On a plate'"} {
		if !strings.Contains(maker, want) {
			t.Errorf("maker.js does not have %s", want)
		}
	}
}

// Rule 155: what is read from a file is added to the styles and looked at; it is
// never worn in the same step.
func TestRule155(t *testing.T) {
	add := bodyOf(t, "admin/look.js", "async function addFile(chosen) {")
	for _, want := range []string{"api.post('/admin/style/read'", "config.styles.push(style);", "looking = style.id;"} {
		if !strings.Contains(add, want) {
			t.Errorf("addFile does not have %s", want)
		}
	}
	for _, never := range []string{"wearStyle", "wearLook", "chooseStyle", "chooseLook", "settings.look"} {
		if strings.Contains(add, never) {
			t.Errorf("addFile has %s: what is read is not worn", never)
		}
	}
	// A larger file is not sent.
	if !strings.Contains(readFile(t, "admin/look.js"), "const MAX_FILE = 16 * 1024;") {
		t.Error("look.js does not stop at 16 KiB")
	}
}

// A slider saves when it is let go, and only the preview changes before.
func TestStyleSaves(t *testing.T) {
	maker := readFile(t, "admin/maker.js")
	input := bodyOf(t, "admin/maker.js", "input.addEventListener('input', () => {")
	if !strings.Contains(input, "onInput(") || strings.Contains(input, "onChange(") {
		t.Error("maker.js: a moving slider does more than show")
	}
	if n := strings.Count(maker, "addEventListener('change'"); n != 1 {
		t.Errorf("maker.js hears %d times that a slider was let go, want once", n)
	}
	look := readFile(t, "admin/look.js")
	_, onInput, found := strings.Cut(look, "onInput: (settings, key) => {")
	onInput, _, closed := strings.Cut(onInput, "onChange:")
	if !found || !closed {
		t.Fatal("onInput of the maker not found")
	}
	for _, never := range []string{"save(", "change(", "set("} {
		if strings.Contains(onInput, never) {
			t.Errorf("look.js: a moving slider calls %s", never)
		}
	}
	// One question at a time, and the newest waits.
	for _, want := range []string{"wanted = { settings, key, epoch };", "if (!drawing) draw();"} {
		if !strings.Contains(look, want) {
			t.Errorf("look.js does not have %s", want)
		}
	}
}

// Rule 118 for the sample deck: it is a picture, and nothing in it can be pressed.
func TestSampleCannotBePressed(t *testing.T) {
	look := readFile(t, "admin/look.js")
	for _, want := range []string{
		"phone.node.setAttribute('role', 'img');", "phone.node.firstElementChild.inert = true;", "name: 'A sample deck in the chosen look'",
		"'A sample deck, not yours.'",
	} {
		if !strings.Contains(look, want) {
			t.Errorf("look.js does not have %s", want)
		}
	}
	sample := readFile(t, "admin/sample.js")
	// Drawn with the phone's own parts, and asked of nobody.
	for _, want := range []string{"makeCard(", "paintKey(", "mountLive(", "deaf: () => true"} {
		if !strings.Contains(sample, want) {
			t.Errorf("sample.js does not have %s", want)
		}
	}
	if strings.Contains(sample, "/admin/") {
		t.Error("sample.js asks the program")
	}
}
