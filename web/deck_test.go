package web

import (
	"fmt"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

const (
	deckSheet = "shared/deck.css"
	appSheet  = "phone/app.css"
	// Until the sheets have the new look, their file has colours of its own.
	oldSheet = "extra/sheets.css"
)

// notPhone reads the Makefile's list of the files that no phone loads, as names
// of FS.
func notPhone(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^NOT_PHONE\s*:=(.*)$`).FindSubmatch(src)
	if m == nil {
		t.Fatal("the Makefile has no NOT_PHONE")
	}
	var names []string
	for _, name := range strings.Fields(string(m[1])) {
		names = append(names, strings.TrimPrefix(name, "web/"))
	}
	return names
}

// A phone never loads a file that is only for the editor's preview.
func TestRule160(t *testing.T) {
	kept := notPhone(t)
	for _, name := range kept {
		readFile(t, name)
	}
	for _, name := range files(t, "phone", "shared", "extra") {
		if slices.Contains(kept, name) {
			continue
		}
		src := readFile(t, name)
		if path.Ext(name) == ".css" {
			src = cssComments.ReplaceAllString(src, "") // a comment loads nothing
		}
		for _, other := range kept {
			if strings.Contains(src, path.Base(other)) {
				t.Errorf("%s names %s", name, other)
			}
		}
	}
}

// phoneSheets are the stylesheets that a phone can load.
func phoneSheets(t *testing.T) []string {
	t.Helper()
	kept := notPhone(t)
	return slices.DeleteFunc(files(t, "phone", "shared", "extra", "setup"), func(name string) bool {
		return path.Ext(name) != ".css" || slices.Contains(kept, name)
	})
}

// sheetRules parses a stylesheet of a phone. @property holds no rules, so it is
// left out.
func sheetRules(t *testing.T, name string) []cssRule {
	t.Helper()
	src := cssComments.ReplaceAllString(readFile(t, name), "")
	return parseCSS(t, regexp.MustCompile(`@property[^{]*\{[^}]*\}`).ReplaceAllString(src, ""), "")
}

var tokenSelector = regexp.MustCompile(`^(\.dk([^\w-]|$)|\[data-c="[a-z]+"\]$)`)

// tokenBlock reports whether a rule of deck.css only sets tokens.
func tokenBlock(rule cssRule) bool {
	for _, selector := range selectors(rule.selector) {
		if !tokenSelector.MatchString(selector) {
			return false
		}
	}
	return onlyTokens(rule)
}

// onlyTokens reports whether a rule sets nothing but custom properties.
func onlyTokens(rule cssRule) bool {
	return !slices.ContainsFunc(rule.decls, func(decl [2]string) bool { return !strings.HasPrefix(decl[0], "--") })
}

// On a phone, colours, gradients and coloured shadows are written only in the
// token blocks of deck.css and of the old sheets, and in mono.css. There is no
// blur and no address.
func TestRule161(t *testing.T) {
	readFile(t, deckSheet)
	colours := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}([^a-z0-9_-]|$)|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)\(` +
		`|gradient\(|(^|[\s,(])(white|black|red|orange|yellow|green|blue|gr[ae]y)([\s,)!]|$)`)
	// A thin white with the strength of its place is no colour of its own.
	thin := regexp.MustCompile(`rgb\(var\(--w\) / [\d.]+\)`)
	banned := regexp.MustCompile(`(?i)blur\(|backdrop-filter|url\(|@import`)
	for _, name := range phoneSheets(t) {
		if found := banned.FindString(cssComments.ReplaceAllString(readFile(t, name), "")); found != "" {
			t.Errorf("%s has %q", name, found)
		}
		if name == "extra/mono.css" {
			continue
		}
		for _, rule := range sheetRules(t, name) {
			if name == deckSheet && tokenBlock(rule) || name == oldSheet && rule.selector == ":where(.layer) > .old" && onlyTokens(rule) {
				continue
			}
			for _, decl := range rule.decls {
				if found := colours.FindString(thin.ReplaceAllString(decl[1], "")); found != "" {
					t.Errorf("%s: %s writes %s: %s", name, rule.selector, decl[0], decl[1])
				}
			}
		}
	}
}

// Every selector of deck.css but those of the six colours starts at .key, .grid
// or .dk, so that the file can lie in the editor's page.
func TestKeySelectors(t *testing.T) {
	own := regexp.MustCompile(`^\.(key|grid|dk)([^\w-]|$)`)
	rules := sheetRules(t, deckSheet)
	if len(rules) == 0 {
		t.Fatal("deck.css has no rules")
	}
	for _, rule := range rules {
		if tokenBlock(rule) {
			continue
		}
		for _, selector := range selectors(rule.selector) {
			if !own.MatchString(selector) {
				t.Errorf("deck.css: %q starts at neither .key, .grid nor .dk", selector)
			}
		}
	}
}

func TestColourWords(t *testing.T) {
	m := regexp.MustCompile(`export const COLOURS = \[([^\]]*)\];`).FindStringSubmatch(readFile(t, "shared/key.js"))
	if m == nil {
		t.Fatal("key.js has no COLOURS")
	}
	var words []string
	for _, word := range regexp.MustCompile(`'([^']*)'`).FindAllStringSubmatch(m[1], -1) {
		words = append(words, word[1])
	}
	if !slices.Equal(words, model.Colours) {
		t.Errorf("key.js has %v, model.Colours is %v", words, model.Colours)
	}
	for _, word := range words {
		deckTokens(t, `[data-c="`+word+`"]`)
	}
}

// deckTokens are the tokens of the rules of deck.css with one of the selectors,
// outside every at-rule, later ones winning. Each selector must have a rule.
func deckTokens(t *testing.T, wanted ...string) map[string]string {
	t.Helper()
	vars := map[string]string{}
	rules := sheetRules(t, deckSheet)
	for _, selector := range wanted {
		found := false
		for _, rule := range rules {
			if rule.at != "" || rule.selector != selector {
				continue
			}
			found = true
			for _, decl := range rule.decls {
				if strings.HasPrefix(decl[0], "--") {
					vars[decl[0]] = strings.Join(strings.Fields(decl[1]), " ")
				}
			}
		}
		if !found {
			t.Fatalf("deck.css has no rule %s", selector)
		}
	}
	return vars
}

// A made style sets these and no others (plan B), so each stands in the first
// block and is written nowhere else by hand.
func TestStyleTokens(t *testing.T) {
	vars := deckTokens(t, ".dk")
	colours := []string{
		"--ground", "--wall", "--solid", "--ink", "--ink-2", "--ink-3", "--raised-bg", "--raised-sh",
		"--sunk-bg", "--sunk-sh", "--down-bg", "--down-sh", "--off-bg", "--off-sh", "--fill-bg", "--fill",
		"--lit", "--lit-sh", "--ok", "--busy", "--bad", "--need-ink", "--busy-ink", "--bad-ink",
	}
	// A shape has a plain number as its value: only where it shows is it looked for.
	shapes := map[string]struct {
		property *regexp.Regexp
		value    string
	}{
		"--corner": {regexp.MustCompile(`^border.*radius$`), "14px"},
		"--space":  {regexp.MustCompile(`gap$`), "8px"},
		"--w-name": {regexp.MustCompile(`^--t-m$`), "600"},
	}
	for _, name := range append(slices.Clone(colours), "--w", "--corner", "--space", "--w-name") {
		if vars[name] == "" {
			t.Errorf("the block .dk does not declare %s", name)
		}
	}
	for name, want := range map[string]string{
		"--w": "255 255 255", "--corner": "14px", "--space": "8px", "--w-name": "600",
		"--gap": "var(--space)", "--r": "var(--corner)", "--r-in": "calc(var(--corner) * 5 / 7)",
	} {
		if vars[name] != want {
			t.Errorf("%s is %q, want %q", name, vars[name], want)
		}
	}
	if !strings.Contains(vars["--t-m"], "var(--w-name)") {
		t.Errorf("--t-m is %q, without --w-name", vars["--t-m"])
	}
	for _, sheet := range []string{deckSheet, appSheet} {
		for _, rule := range sheetRules(t, sheet) {
			token := tokenBlock(rule)
			for _, decl := range rule.decls {
				value := strings.Join(strings.Fields(decl[1]), " ")
				for name, shape := range shapes {
					if shape.property.MatchString(decl[0]) && rule.selector != ".dk" && strings.Contains(" "+value+" ", " "+shape.value+" ") {
						t.Errorf("%s: %s writes %s: %s, the value of %s", sheet, rule.selector, decl[0], value, name)
					}
				}
				if token {
					continue
				}
				for _, name := range colours {
					if want := vars[name]; want != "" && strings.Contains(value, want) {
						t.Errorf("%s: %s writes the value of %s by hand: %s", sheet, rule.selector, name, value)
					}
				}
				// A word in orange is --need-ink. --need is the card's ground, and the
				// colour of a mark: a ring or a line.
				if decl[0] == "color" && strings.Contains(value, "var(--need)") {
					t.Errorf("%s: %s sets %s: %s, want --need-ink", sheet, rule.selector, decl[0], value)
				}
			}
		}
	}
}

var colourLiteral = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\([^()]*\)`)

// cssColour reads #rgb, #rrggbb, rgb(r g b / a) and rgba(r, g, b, a).
func cssColour(t *testing.T, s string) colour {
	t.Helper()
	if len(s) == 4 && s[0] == '#' {
		s = string([]byte{'#', s[1], s[1], s[2], s[2], s[3], s[3]})
	}
	if c, ok := hexColour(s); ok {
		return c
	}
	_, args, _ := strings.Cut(s, "(")
	parts := strings.FieldsFunc(strings.TrimSuffix(args, ")"), func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	numbers := []float64{0, 0, 0, 1}
	if len(parts) < 3 || len(parts) > 4 {
		t.Fatalf("%q is not a colour", s)
	}
	for i, part := range parts {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatalf("%q is not a colour", s)
		}
		numbers[i] = n
	}
	return colour{numbers[0], numbers[1], numbers[2], numbers[3]}
}

// Every look keeps all text at 4.5:1 and every mark at 3:1 against the
// brightest point behind it: each pool of the wall at its own strength over the
// ground, and each stop of a gradient over that. The colours are those of
// deck.css.
func TestRule168(t *testing.T) {
	const text, mark = 4.5, 3.0
	looks := map[string][]string{
		"tide":     {".dk"},
		"graphite": {".dk", `.dk[data-look="graphite"]`},
		"solid":    {".dk", ".dk[data-solid]"},
	}
	for look, blocks := range looks {
		vars := deckTokens(t, blocks...)
		var value func(s string, depth int) string
		ref := regexp.MustCompile(`var\((--[\w-]+)\)`)
		value = func(s string, depth int) string {
			t.Helper()
			if depth > 8 {
				t.Fatalf("%s: %q refers to itself", look, s)
			}
			return ref.ReplaceAllStringFunc(s, func(m string) string {
				name := ref.FindStringSubmatch(m)[1]
				if vars[name] == "" {
					t.Fatalf("%s: %s is not set", look, name)
				}
				return value(vars[name], depth+1)
			})
		}
		// The colours of each layer of a background, the top one first.
		layers := func(name string) [][]colour {
			t.Helper()
			var out [][]colour
			for _, layer := range selectors(value(vars[name], 0)) {
				var stops []colour
				for _, found := range colourLiteral.FindAllString(layer, -1) {
					stops = append(stops, cssColour(t, found))
				}
				if len(stops) == 0 {
					t.Fatalf("%s: a layer of %s has no colour: %s", look, name, layer)
				}
				out = append(out, stops)
			}
			return out
		}
		// over lays the layers of a background on each of below, bottom first.
		over := func(name string, below []colour) []colour {
			t.Helper()
			all := layers(name)
			for i := len(all) - 1; i >= 0; i-- {
				var next []colour
				for _, b := range below {
					for _, c := range all[i] {
						next = append(next, c.over(b))
					}
				}
				below = next
			}
			return below
		}
		// The wall's pools lie side by side, each over the ground.
		wall := layers("--wall")
		ground := wall[len(wall)-1][0]
		walls := []colour{ground}
		for _, pool := range wall[:len(wall)-1] {
			for _, c := range pool {
				walls = append(walls, c.over(ground))
			}
		}
		one := func(name string) colour {
			t.Helper()
			return cssColour(t, value(vars[name], 0))
		}
		lowest := map[float64]float64{text: 99, mark: 99}
		var where [2]string
		check := func(need float64, what string, fore colour, behind []colour) {
			t.Helper()
			worst := 99.0
			for _, b := range behind {
				worst = min(worst, contrast(fore.over(b), b))
			}
			if worst < need {
				t.Errorf("%s: %s is %.2f, under %.1f", look, what, worst, need)
			}
			if worst < lowest[need] {
				lowest[need] = worst
				where[int(math.Floor(need/4))] = what
			}
		}
		raised, sunk := over("--raised-bg", walls), over("--sunk-bg", walls)
		grounds := []struct {
			name        string
			behind      []colour
			text, marks []string
		}{
			// On a raised key an accent is a mark, or a word in its own token; --ok
			// serves as both.
			{"the raised ground", raised, []string{"--ink", "--ink-2", "--ink-3", "--lit", "--ok", "--need-ink", "--busy-ink", "--bad-ink"},
				[]string{"--busy", "--bad", "--need"}},
			// What is sunk shows: there the accents are words.
			{"the sunk ground", sunk, []string{"--ink", "--ink-2", "--ink-3", "--lit", "--ok", "--need-ink", "--busy-ink", "--bad-ink"}, nil},
			// No orange word stands on the bare ground: the line of status has --bad-ink.
			{"the ground", walls, []string{"--ink", "--ink-2", "--ink-3", "--bad-ink"}, []string{"--need"}},
		}
		for _, g := range grounds {
			for _, name := range g.text {
				check(text, name+" on "+g.name, one(name), g.behind)
			}
			for _, name := range g.marks {
				check(mark, name+" on "+g.name, one(name), g.behind)
			}
		}
		// What stands on a slider's level is --ink, and some of it is small text.
		check(text, "--ink on --fill-bg", one("--ink"), over("--fill-bg", raised))
		need := layers("--need-bg")
		linear := need[len(need)-1]
		ends := []colour{linear[0], linear[len(linear)-1]}
		check(text, "--on-need on --need-bg", one("--on-need"), ends)
		check(text, "--on-need-2 on --need-bg", one("--on-need-2"), ends)
		t.Logf("%s: lowest text %.2f (%s), lowest mark %.2f (%s)", look, lowest[text], where[1], lowest[mark], where[0])
	}
	plates(t, mark, text)
}

// plates measures what stands on the plate of a key in each colour: a drawing
// on the plate itself, letters on the darker one.
func plates(t *testing.T, mark, text float64) {
	t.Helper()
	const darker = "linear-gradient(170deg, color-mix(in srgb, var(--c1) 50%, var(--c2)), var(--c2))"
	set := ""
	for _, rule := range sheetRules(t, deckSheet) {
		if !strings.HasPrefix(rule.at, "@supports") {
			continue
		}
		for _, decl := range rule.decls {
			if decl[0] == "--letters-bg" {
				set = decl[1]
			}
		}
	}
	if set != darker {
		t.Fatalf("--letters-bg is %q, and this test measures %q", set, darker)
	}
	white := cssColour(t, deckTokens(t, ".dk")["--on-chip"])
	mix := func(a, b colour, part float64) colour {
		return colour{a.r + (b.r-a.r)*part, a.g + (b.g-a.g)*part, a.b + (b.b-a.b)*part, 1}
	}
	lowest := []float64{99, 99}
	var where []string = []string{"", ""}
	check := func(i int, need float64, what string, back colour) {
		t.Helper()
		ratio := contrast(white, back)
		if ratio < need {
			t.Errorf("%s is %.2f, under %.1f", what, ratio, need)
		}
		if ratio < lowest[i] {
			lowest[i], where[i] = ratio, what
		}
	}
	for _, word := range model.Colours {
		vars := deckTokens(t, `[data-c="`+word+`"]`)
		c1, c2 := cssColour(t, vars["--c1"]), cssColour(t, vars["--c2"])
		check(0, mark, fmt.Sprintf("a drawing on the top of the %s plate", word), c1)
		check(0, mark, fmt.Sprintf("a drawing on the foot of the %s plate", word), c2)
		// A capital of the 14 px letters starts no higher than 22% down the
		// smallest plate, of 18 px.
		check(1, text, fmt.Sprintf("letters on the %s plate", word), mix(mix(c1, c2, 0.5), c2, 0.22))
		check(1, text, fmt.Sprintf("letters on the plain %s plate", word), c2)
	}
	t.Logf("plates: lowest drawing %.2f (%s), lowest letters %.2f (%s)", lowest[0], where[0], lowest[1], where[1])
}

// The card is the first key of every page, and the phone places nothing: where a
// key stands is the computer's word.
func TestRule162(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	_, rest, found := strings.Cut(deck, "\n  function draw(count) {\n")
	draw, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatal("draw not found")
	}
	inOrder(t, "draw", draw, "const grid = el(", "grid.append(card.node);", "sessionsPage(grid,", "keysPage(grid,")
	if first, _, _ := strings.Cut(draw, "grid.append(card.node);"); strings.Contains(first, "append(") {
		t.Error("something stands in a grid before its card")
	}
	if found := regexp.MustCompile(`\.(slot|up)\s*([-+]?=[^=]|\+\+|--)`).FindString(deck); found != "" {
		t.Errorf("deck.js writes a key's place: %q", found)
	}
}

// For a moment after what lies under a finger was changed by something else,
// keys, sessions, the card and the rail take no touch.
func TestRule163(t *testing.T) {
	deck, card := readFile(t, "phone/deck.js"), readFile(t, "phone/card.js")
	for _, want := range []string{
		"const DEAF = 400;",
		"const deafNow = () => performance.now() < deaf;",
		"const hush = () => { deaf = performance.now() + DEAF; };",
		// What asks: a key, a session's tile, the card and the rail.
		"return !deafNow() && !outcome?.busy && ",
		"const enabled = () => data.link === 'on' && !deafNow();",
		"deaf: deafNow, on: () => data.link === 'on',",
		"enabled: () => !deafNow(),",
		"{ onTap: () => openPanel('profiles'), enabled: () => !!data.layout && !deafNow() }",
	} {
		if !strings.Contains(deck, want) {
			t.Errorf("deck.js does not have %q", want)
		}
	}
	inOrder(t, "the card's press", card, "const enabled = () => !tools.deaf() && ", "attachPress(target, { onTap, enabled });")
	// A press that is added must be named above.
	if n := strings.Count(deck, "attachPress(") + strings.Count(card, "attachPress("); n != 5 {
		t.Errorf("the deck attaches %d presses, want 5", n)
	}

	var calls []string
	for _, name := range files(t, "phone", "extra") {
		if path.Ext(name) != ".js" {
			continue
		}
		for _, line := range strings.Split(readFile(t, name), "\n") {
			if line = strings.TrimSpace(line); strings.Contains(line, "hush()") && !strings.HasPrefix(line, "const hush") &&
				!strings.HasPrefix(line, "const deafNow") && (name == "phone/app.js" || name == "phone/deck.js") {
				calls = append(calls, name+": "+line)
			}
		}
	}
	want := []string{
		"phone/app.js: deck.hush();",
		"phone/deck.js: if (!first) hush();",
		"phone/deck.js: if (another) hush();",
		"phone/deck.js: hush();",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("the keys are made deaf by\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	// A layer that closes, pages drawn anew, another card and the link that is back.
	inOrder(t, "a layer closing", readFile(t, "phone/app.js"), "addEventListener('popstate', () => {", "deck.hush();")
	inOrder(t, "rebuild", deck, "function rebuild() {", "draw(count);", "if (!first) hush();")
	inOrder(t, "the card", deck, "function paintCards() {", "if (another) hush();")
	inOrder(t, "update", deck, "function update(next) {", "if (back) {", "hush();")
}

// The card shows a command only if a tap may answer it and it is one line. Else
// it says how much there is to read, and never anything of it.
func TestRule165(t *testing.T) {
	card := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(readFile(t, "phone/card.js"), "")
	const shown = "if (item.kind === 'tool' && item.bodyKind === 'command' && item.tier === 'tap' && lines.length === 1) return { code: lines[0] };"
	inOrder(t, "card.js", card, "const lines = item.body.", shown)
	if n := len(regexp.MustCompile(`\.body\b`).FindAllString(card, -1)); n != 1 {
		t.Errorf("card.js reads the content %d times, want once", n)
	}
	// Else only the count of its lines leaves.
	for _, use := range regexp.MustCompile(`\blines\b(\.\w+|\[| =)?`).FindAllString(strings.Replace(card, shown, "", 1), -1) {
		if use != "lines =" && use != "lines.length" {
			t.Errorf("card.js uses %q", use)
		}
	}
	for _, name := range []string{"phone/card.js", "phone/deck.js"} {
		if found := regexp.MustCompile(`\.(reason|cwd|always)\b`).FindString(readFile(t, name)); found != "" {
			t.Errorf("%s reads %s of a request", name, found)
		}
	}
}

// A press, or anything else that changes something, is sent once. One that got no
// answer may have run: only a question is asked a second time.
func TestPostOnce(t *testing.T) {
	_, rest, found := strings.Cut(readFile(t, "phone/net.js"), "\n  async function request(method, path, body) {\n")
	request, _, closed := strings.Cut(rest, "\n  }\n")
	if !found || !closed {
		t.Fatal("request not found")
	}
	inOrder(t, "request", request, "} catch {", "if (method === 'POST') throw unsure(sent);",
		"if (retried || signal.aborted) throw offline();", "retried = true;")
	// The other way back: a request that the computer refused for its clock.
	if n := strings.Count(request, "continue;"); n != 2 {
		t.Errorf("request goes round %d ways, want 2", n)
	}
}

// The link is on before the hello that brought it is stored, and the deck is
// drawn in between: what reads the hello must not do so then, or the stream is
// dropped by the error.
func TestDrawnBeforeHello(t *testing.T) {
	deck := readFile(t, "phone/deck.js")
	inOrder(t, "the line of status", deck, "function paintStatus() {",
		"if (link !== 'on' || !hello) word = ", "else if (hello.device.may.every(")
	if n := strings.Count(deck, "hello.device"); n != 1 {
		t.Errorf("deck.js reads the hello's device %d times, want once", n)
	}
	// The card asks for a right only once there is a layout, which comes after it.
	inOrder(t, "the card", readFile(t, "phone/card.js"), "export function cardOf(",
		"if (link === 'on' && items.length && can('approve')) {", "if (!layout || !state) return { kind: 'connecting'",
		"if (link === 'on' && !can('approve')) {")
}

// The phone's tiles took over the logic of the editor's widgets. While both are
// there, what the slider, an old limit and the order of sessions go by is the
// same in both.
func TestTilesSame(t *testing.T) {
	constant := func(file, name string) string {
		t.Helper()
		m := regexp.MustCompile(`(?m)^const ` + name + ` = ([^;]*);`).FindStringSubmatch(readFile(t, file))
		if m == nil {
			t.Fatalf("%s has no %s", file, name)
		}
		return m[1]
	}
	for _, name := range []string{"DEAD", "TRAVEL", "GAP", "QUIET", "OLD", "ORDER"} {
		if tiles, widgets := constant("extra/tiles.js", name), constant("extra/widgets.js", name); tiles != widgets {
			t.Errorf("%s is %s in tiles.js and %s in widgets.js", name, tiles, widgets)
		}
	}
}
