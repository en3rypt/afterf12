package web

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/style"
)

const (
	deckSheet = "shared/deck.css"
	appSheet  = "phone/app.css"
	// Until the sheets have the new look, their file has colours of its own.
	oldSheet = "extra/sheets.css"
	// The light version of a request: one block of values.
	lightSheet = "extra/light.css"
	fixedLight = `.dk[data-fixed="light"]`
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
// token blocks of deck.css and of the old sheets, in light.css, and in
// mono.css. There is no blur and no address.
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
			if name == deckSheet && tokenBlock(rule) || name == oldSheet && rule.selector == ":where(.layer) > .old" && onlyTokens(rule) ||
				name == lightSheet && rule.selector == fixedLight { // Rule151 holds that it is that block alone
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
	// The orange of a filled button is no mark's: it does not follow --need,
	// which a light look darkens.
	if vars["--need-fill"] != vars["--need"] {
		t.Errorf("--need-fill is %q and --need %q in the block .dk", vars["--need-fill"], vars["--need"])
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
// deck.css, for the light version of a request those of light.css, and for a
// made look those that the program works out.
func TestRule168(t *testing.T) {
	const text, mark = 4.5, 3.0
	light := deckTokens(t, ".dk")
	maps.Copy(light, lightTokens(t))
	looks := map[string]map[string]string{
		"tide":            deckTokens(t, ".dk"),
		"graphite":        deckTokens(t, ".dk", `.dk[data-look="graphite"]`),
		"solid":           deckTokens(t, ".dk", ".dk[data-solid]"),
		"a light request": light,
	}
	// The light forms of the deck: Paper, and light styles of one's own. Their
	// orange marks are in the orange of the words.
	own := model.DeckStyle{
		Light: true, Hue: 155, Tint: 40, Contrast: model.ContrastNormal, Hue2: 205, Surface: model.StyleSoft,
		Corners: 16, Gap: 8, Weight: model.WeightSemibold, Mark: model.MarkPlate, Hold: model.SignalRing,
	}
	clear := own
	clear.Hue, clear.Hue2, clear.Surface, clear.Pools, clear.Tint = 80, 60, model.StyleGlass, true, 100
	made := map[string]model.DeckStyle{"a light style of one's own": own, "a light style of glass over pools": clear}
	for _, ready := range style.Looks() {
		if ready.ID == model.ThemePaper {
			made["paper"] = ready.Style
		}
	}
	for name, settings := range made {
		worked, err := style.Resolve(settings)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		vars := deckTokens(t, ".dk")
		for _, v := range worked.Values {
			vars[v.Name] = v.Value
		}
		maps.Copy(vars, deckTokens(t, ".dk[data-light]"))
		looks[name] = vars
	}
	// The ring of a hold and the handle of a slider take the look's ink, the
	// handle at a part of its strength.
	rings, handle := 0, 0.0
	for _, rule := range sheetRules(t, deckSheet) {
		for _, decl := range rule.decls {
			switch {
			case decl[0] == "--arc":
				rings++
				if !strings.HasPrefix(decl[1], "conic-gradient(var(--ink) 0 var(--h), ") {
					t.Errorf("the filled ring is not of the ink: %s", decl[1])
				}
			case decl[0] == "opacity" && rule.selector == ".key.slide .fill::before":
				handle, _ = strconv.ParseFloat(decl[1], 64)
			}
		}
	}
	if rings != 2 || handle == 0 {
		t.Fatalf("deck.css has %d rings and a handle of %v", rings, handle)
	}
	for look, vars := range looks {
		asked := look == "a light request"
		_, worked := made[look]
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
			{"the sunk ground", sunk, []string{"--ink", "--ink-2", "--ink-3", "--lit", "--ok", "--need-ink", "--busy-ink", "--bad-ink"},
				[]string{"--need"}},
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
		// An orange button, --need-fill: its ink is the ground's colour, and on a
		// light look the dark one of sheets.css, under a light request also over
		// what fills it while it is held.
		ink := "--ground"
		if asked || worked {
			ink = "--on-need"
		}
		if asked {
			check(text, "--on-need on --solid, the fill of a held button", one(ink), []colour{one("--solid")})
		}
		check(text, ink+" on --need-fill", one(ink), []colour{one("--need-fill")})
		// A mark also stands on a key or a button that is under the finger.
		check(mark, "--need on a key under the finger", one("--need"), over("--down-bg", walls))
		// The two parts of a control that only their shape shows. A request has
		// neither.
		if !asked {
			check(mark, "the filled ring of a hold", one("--ink"), over("--down-bg", walls))
			grip := one("--grip")
			grip.a *= handle
			check(mark, "the handle of a slider", grip, over("--fill-bg", raised))
		}
		t.Logf("%s: lowest text %.2f (%s), lowest mark %.2f (%s)", look, lowest[text], where[1], lowest[mark], where[0])
		if !asked {
			grip := one("--grip")
			grip.a *= handle
			worst := func(fore colour, behind []colour) float64 {
				low := 99.0
				for _, b := range behind {
					low = min(low, contrast(fore.over(b), b))
				}
				return low
			}
			t.Logf("%s: ring %.2f, handle %.2f, orange mark on raised %.2f, ground %.2f, sunk %.2f", look,
				worst(one("--ink"), over("--down-bg", walls)), worst(grip, over("--fill-bg", raised)),
				worst(one("--need"), raised), worst(one("--need"), walls), worst(one("--need"), sunk))
		}
	}
	// A mark and a filled ground have each their orange: nothing is filled with
	// the one of the marks, which a light look darkens.
	for _, name := range phoneSheets(t) {
		for _, rule := range sheetRules(t, name) {
			for _, decl := range rule.decls {
				if strings.HasPrefix(decl[0], "background") && strings.Contains(decl[1], "var(--need)") {
					t.Errorf("%s: %s fills with the orange of the marks", name, rule.selector)
				}
			}
		}
	}
	if !strings.Contains(readFile(t, oldSheet), ":where(.layer) > .old :is(.ap-yes, .talk-wait) { --accent: var(--need-fill); }") {
		t.Error("a sheet's orange button is filled with the orange of the marks")
	}
	plates(t, mark, text)
}

// lightTokens are the values of the light version of a request.
func lightTokens(t *testing.T) map[string]string {
	t.Helper()
	vars := map[string]string{}
	for _, rule := range sheetRules(t, lightSheet) {
		for _, decl := range rule.decls {
			if strings.HasPrefix(decl[0], "--") {
				vars[decl[0]] = strings.Join(strings.Fields(decl[1]), " ")
			}
		}
	}
	return vars
}

// The page of a request takes no value of a style. It wears none of a look's
// attributes; under a light look it gets a light version of its own, which sets
// every name that a style can set.
func TestRule151(t *testing.T) {
	rules := sheetRules(t, lightSheet)
	if len(rules) != 1 || rules[0].selector != fixedLight || rules[0].at != "" {
		t.Fatalf("light.css is not the one block %s", fixedLight)
	}
	for _, decl := range rules[0].decls {
		if !strings.HasPrefix(decl[0], "--") && (decl[0] != "color-scheme" || decl[1] != "light") {
			t.Errorf("light.css sets %s: %s", decl[0], decl[1])
		}
	}
	dark, light := deckTokens(t, ".dk"), lightTokens(t)
	for _, name := range append(style.Names(), "--need", "--need-fill") {
		if dark[name] == "" {
			t.Errorf("the block .dk of deck.css does not declare %s", name)
		}
		if light[name] == "" {
			t.Errorf("light.css does not declare %s", name)
		}
	}

	app := readFile(t, "phone/app.js")
	inOrder(t, "openLayer", app, "function openLayer(", "if (kind !== 'screen') wearOn(node);",
		"else if (document.body.hasAttribute('data-light')) {", "once(LIGHT)", "node.setAttribute('data-fixed', 'light')",
		"layer.handle = mountFn(box, layer.close, ready);")
	// The attributes of a look reach a layer in two places, and neither is the
	// request's.
	if !strings.Contains(app, "if (!node.querySelector('.screen')) wearOn(node);") || strings.Count(app, "wearOn(") != 2 {
		t.Error("app.js has another way to give a layer a look")
	}
	written := regexp.MustCompile(`\w+\.setAttribute\([^,]+,`).FindAllString(app, -1)
	want := []string{"node.setAttribute(name,", "body.setAttribute(name,", "node.setAttribute('data-fixed',"}
	if !slices.Equal(written, want) {
		t.Errorf("app.js writes the attributes %q, want %q", written, want)
	}
	if found := regexp.MustCompile(`dataset\.(look|mark|hold|light|solid)|toggleAttribute`).FindString(app); found != "" {
		t.Errorf("app.js has %q", found)
	}

	// The two values of the light request that no name carries: the ink of the
	// orange button and what fills it.
	var got []string
	for _, rule := range sheetRules(t, oldSheet) {
		if strings.Contains(rule.selector, "[data-fixed]") {
			for _, decl := range rule.decls {
				got = append(got, rule.selector+" "+decl[0]+": "+decl[1])
			}
		}
	}
	const old = ":where(.layer) > .old"
	want = []string{
		old + ":where([data-fixed] > *) --down: var(--down-bg)",
		old + " .ap-yes:where([data-fixed] *) --bg: var(--on-need)",
		old + " .ap-yes > .fill:where([data-fixed] *) --text: var(--solid)",
	}
	// The other orange button is a conversation's, which wears the look: under a
	// light one its ink is dark too.
	if !strings.Contains(readFile(t, oldSheet), old+" .talk-wait:where([data-light] *) { --bg: var(--on-need); }") {
		t.Error("the orange button of a conversation has light ink on a light look")
	}
	if !slices.Equal(got, want) {
		t.Errorf("sheets.css has for the light request\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Of a look only the fixed words go to the page, and the file of a made look is
// named by its mark alone (rule 55, the phone's part).
func TestWear(t *testing.T) {
	app := readFile(t, "phone/app.js")
	for _, want := range []string{
		"const SHEET = /^[0-9a-f]{16}$/;",
		fmt.Sprintf("const MARKS = ['%s', '%s'];", model.MarkPlain, model.MarkPlate),
		fmt.Sprintf("const HOLDS = ['%s', '%s', '%s'];", model.SignalRing, model.SignalLine, model.SignalKey),
		fmt.Sprintf("const theme = made ? '%s' : ['%s', '%s'].find((word) => word === look?.theme);",
			model.ThemeMade, model.ThemeGraphite, model.ThemeMono),
		"look?.theme === '" + model.ThemeMade + "' && SHEET.test(look.sheet) && MARKS.includes(look.mark) && HOLDS.includes(look.hold);",
		"'data-solid': !made && look?.style === '" + model.StyleContrast + "' && '',",
		"const next = dressOf(PLAIN ? null : look);",
	} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js does not have %q", want)
		}
	}
	// One address is made from what the computer says, and only with a mark that
	// has passed.
	if got := regexp.MustCompile("`[^`]*style\\.css[^`]*`").FindAllString(app, -1); !slices.Equal(got, []string{"`/style.css?${next.sheet}`"}) {
		t.Errorf("app.js names the file of a style as %q", got)
	}
	// Every attribute that a look sets is one that a layer takes.
	_, rest, found := strings.Cut(app, "\n    attributes: {\n")
	attributes, _, closed := strings.Cut(rest, "\n    },\n")
	if !found || !closed {
		t.Fatal("the attributes of a look not found")
	}
	var set []string
	for _, m := range regexp.MustCompile(`'(data-[a-z]+)':`).FindAllStringSubmatch(attributes, -1) {
		set = append(set, "'"+m[1]+"'")
	}
	if want := "const LOOKS = [" + strings.Join(set, ", ") + "];"; !strings.Contains(app, want) {
		t.Errorf("app.js does not have %q", want)
	}
}

// Every time of day that the deck shows is written by one formatter, in the
// clock that the computer has chosen.
func TestClock(t *testing.T) {
	kept := notPhone(t)
	other := regexp.MustCompile(`toLocaleTimeString|toLocaleString|DateTimeFormat\([^)]*(minute|timeStyle)`)
	var got []string
	for _, name := range files(t, "phone", "extra", "shared") {
		if path.Ext(name) != ".js" || slices.Contains(kept, name) {
			continue
		}
		for range other.FindAllString(readFile(t, name), -1) {
			got = append(got, name)
		}
	}
	// deck.js has the formatter. The conversation is a sheet of before and still
	// writes its own: phase 5 takes it off this list.
	if want := []string{"phone/deck.js", "extra/talk.js"}; !slices.Equal(got, want) {
		t.Errorf("times of day are written in %v, want %v", got, want)
	}
	deck := readFile(t, "phone/deck.js")
	for _, want := range []string{
		fmt.Sprintf("const CYCLES = new Map([['%s', 'h12'], ['%s', 'h23']]);", model.Clock12, model.Clock24),
		"const wanted = data.layout?.clock ?? '';",
		"hourCycle: CYCLES.get(wanted)",
		"back: pages[index]?.name ?? '', clock, ...args,",
	} {
		if !strings.Contains(deck, want) {
			t.Errorf("deck.js does not have %q", want)
		}
	}
	// Beside large digits AM or PM is small; a tile of one place has it with the
	// date.
	tiles := readFile(t, "extra/tiles.js")
	for _, want := range []string{
		"el('time', {}, time, half && el('small', {}, half))",
		"const day = [!wide && half, dated(date, 'short')]",
		"put(clock_, [digits(clockText, half)]);",
	} {
		if !strings.Contains(tiles, want) {
			t.Errorf("tiles.js does not have %q", want)
		}
	}
	css := readFile(t, "extra/tiles.css")
	for _, want := range []string{".key .val > time > small {", ".key .clock small {"} {
		if !strings.Contains(css, want) {
			t.Errorf("tiles.css does not have %q", want)
		}
	}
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
	deck, card := readFile(t, "phone/deck.js"), readFile(t, "shared/card.js")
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
	card := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(readFile(t, "shared/card.js"), "")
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
	for _, name := range []string{"shared/card.js", "phone/deck.js"} {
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
	inOrder(t, "the card", readFile(t, "shared/card.js"), "export function cardOf(",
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

// Two letters as wide as they are high don't fit on a plate, a round one least:
// such a mark shows one. A count of requests is a number and stays.
func TestFullWidthLetter(t *testing.T) {
	script := readFile(t, "shared/key.js")
	inOrder(t, "drawArt", script, `const full = (letter) => letter > '\u2e80';`, "function drawArt(",
		"if (count === undefined && [...letters].some(full)) [letters] = letters;", "chip.classList.toggle('three',")
}
