package web

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

const monoSheet = "extra/mono.css"

var (
	monoStart = regexp.MustCompile(`^(\.dk|:where\(\.dk)([^\w-]|$)`)
	// A request looks the same in every look.
	requestClass = regexp.MustCompile(`\.(fr-read|ask|answers|codebox|btn)([^\w-]|$)`)
	// A block of .dk alone, with no part of the deck after it: a block of tokens.
	formBlock = regexp.MustCompile(`^\.dk(\[[^\]]*\]|:where\(\[[^\]]*\]\))*$`)
	chipSize  = regexp.MustCompile(`\.chip(\.[\w-]+)*( svg)?$`)
	holdPart  = regexp.MustCompile(`\.sig$`)
	holdKey   = regexp.MustCompile(`\.key\.hold$`)
	gone      = regexp.MustCompile(`(\.badge|\.hold \.chip::after)$`)
)

// mono.css only dresses the deck: colours, type and the drawing of a mark and of
// a hold. It moves nothing but what draws a hold and hides nothing but the badge
// and the ring, and what hangs on the mark or the hold does so whatever the look
// is.
func TestRule171(t *testing.T) {
	looks := []string{"color", "background", "box-shadow", "font", "font-weight", "letter-spacing", "border-radius",
		"fill", "stroke", "stroke-width", "filter"}
	rules := sheetRules(t, monoSheet)
	if len(rules) == 0 {
		t.Fatal("mono.css has no rules")
	}
	for _, rule := range rules {
		for _, selector := range selectors(rule.selector) {
			if !monoStart.MatchString(selector) {
				t.Errorf("%q does not start at .dk", selector)
			}
			if requestClass.MatchString(selector) {
				t.Errorf("%q names a class of a request", selector)
			}
			if formBlock.MatchString(selector) && !onlyTokens(rule) {
				t.Errorf("%q sets more than tokens", selector)
			}
			if (strings.Contains(selector, ".chip") || strings.Contains(selector, ".sig") || strings.Contains(selector, ".badge")) &&
				!strings.Contains(selector, `[data-mark="plain"]`) && !strings.Contains(selector, `[data-hold="line"]`) &&
				!strings.Contains(selector, `[data-hold="key"]`) {
				t.Errorf("%q hangs on neither the mark nor the hold", selector)
			}
			for _, decl := range rule.decls {
				property, ok := decl[0], false
				switch property {
				case "width", "height":
					ok = chipSize.MatchString(selector) || property == "height" && holdPart.MatchString(selector)
				case "display":
					ok = decl[1] == "none" && gone.MatchString(selector)
				case "content", "position", "inset", "z-index":
					ok = holdPart.MatchString(selector)
				// So that a fill of the whole key stays behind its words and over its ground.
				case "isolation":
					ok = holdKey.MatchString(selector)
				default:
					ok = strings.HasPrefix(property, "--") || slices.Contains(looks, property)
				}
				if !ok {
					t.Errorf("%q sets %s: %s", selector, property, decl[1])
				}
			}
		}
	}
	for _, word := range model.Colours {
		if monoTokens(t, `.dk[data-mark="plain"] [data-c="`+word+`"]`)["--tint"] == "" {
			t.Errorf("no tint for %s", word)
		}
	}
}

// A made look can draw a hold as the whole key, behind what the key says, and
// has darker tints on a light ground. Only where the hold is a ring does the
// line of a script tile fill by itself.
func TestMadeLookParts(t *testing.T) {
	declared := func(sheet, selector string) map[string]string {
		t.Helper()
		got := map[string]string{}
		for _, rule := range sheetRules(t, sheet) {
			if rule.selector == selector && rule.at == "" {
				for _, decl := range rule.decls {
					got[decl[0]] = decl[1]
				}
			}
		}
		if len(got) == 0 {
			t.Errorf("%s has no rule %s", sheet, selector)
		}
		return got
	}
	for selector, want := range map[string]map[string]string{
		`.dk[data-hold="key"] .key.hold`:              {"isolation": "isolate"},
		`.dk[data-hold="key"] .key.hold .chip::after`: {"display": "none"},
		`.dk[data-hold="key"] .key.hold > .sig`: {
			"inset": "0", "z-index": "-1", "height": "auto",
			"background": "linear-gradient(90deg, var(--fill) var(--h), transparent 0)",
		},
		`.dk[data-light][data-mark="plain"] .key`: {"--tint": "var(--c2)"},
		// Where the word is not "Hold", the lower edge says at rest that the key
		// needs one.
		`.dk[data-hold="key"] .key.hold:not(.worded) > .sig`: {
			"background": "linear-gradient(90deg, var(--fill) var(--h), transparent 0), " +
				"linear-gradient(rgb(var(--w) / .16), rgb(var(--w) / .16)) bottom / 100% var(--edge) no-repeat",
		},
	} {
		if got := declared(monoSheet, selector); !maps.Equal(got, want) {
			t.Errorf("%s sets %v, want %v", selector, got, want)
		}
	}
	// A key and a tile say whether their word is "Hold".
	for name, want := range map[string]string{
		"shared/key.js":  "worded: view.word === 'Hold',",
		"extra/tiles.js": "node.classList.toggle('worded', node.querySelector('.state')?.textContent === 'Hold');",
	} {
		if !strings.Contains(readFile(t, name), want) {
			t.Errorf("%s does not have %q", name, want)
		}
	}
	rings := 0
	for _, rule := range sheetRules(t, "extra/tiles.css") {
		if strings.Contains(rule.selector, ".script.hold > .sig") {
			rings++
			if !strings.HasPrefix(rule.selector, ".dk:not([data-hold]) ") {
				t.Errorf("tiles.css: %s also fills a line under a hold drawn another way", rule.selector)
			}
		}
	}
	if rings != 2 {
		t.Errorf("tiles.css has %d rules for the ring of a script, want 2", rings)
	}
}

// Solid keys and stronger greys stand above the look: a token that they set is
// set by the look with no more weight than the first block of deck.css, or the
// look, which is loaded later, would take it from them.
func TestMonoKeepsSolid(t *testing.T) {
	solid := deckTokens(t, ".dk[data-solid]")
	seen := 0
	for _, rule := range sheetRules(t, monoSheet) {
		for _, decl := range rule.decls {
			if solid[decl[0]] == "" {
				continue
			}
			seen++
			if rule.at != "" || rule.selector != `.dk:where([data-look="mono"])` {
				t.Errorf("%s sets %s over solid keys", rule.selector, decl[0])
			}
		}
	}
	if seen == 0 {
		t.Error("mono.css sets none of the tokens of solid keys")
	}
}

// monoTokens are the custom properties of the rules of mono.css with the
// selector, outside every at-rule.
func monoTokens(t *testing.T, selector string) map[string]string {
	t.Helper()
	vars := map[string]string{}
	for _, rule := range sheetRules(t, monoSheet) {
		if rule.at != "" || rule.selector != selector {
			continue
		}
		for _, decl := range rule.decls {
			if strings.HasPrefix(decl[0], "--") {
				vars[decl[0]] = strings.Join(strings.Fields(decl[1]), " ")
			}
		}
	}
	return vars
}

// Rule 168 for the quieter look: all its text is at 4.5:1 and every mark at 3:1
// on the ground behind it, with solid keys too.
func TestMonoContrast(t *testing.T) {
	const text, mark = 4.5, 3.0
	var lit string
	for _, rule := range sheetRules(t, monoSheet) {
		if strings.Contains(rule.selector, ".key.on:not(") {
			for _, decl := range rule.decls {
				if decl[0] == "background" {
					lit = decl[1]
				}
			}
		}
	}
	if lit == "" {
		t.Fatal("no ground of a key that is on")
	}
	handle := 0.0
	for _, rule := range sheetRules(t, deckSheet) {
		for _, decl := range rule.decls {
			if decl[0] == "opacity" && rule.selector == ".key.slide .fill::before" {
				handle, _ = strconv.ParseFloat(decl[1], 64)
			}
		}
	}
	base := monoTokens(t, `.dk:where([data-look="mono"])`)
	if len(base) == 0 {
		t.Fatal("mono.css has no block of the look")
	}
	for name, solid := range map[string]bool{"mono": false, "mono, solid": true} {
		vars := deckTokens(t, ".dk")
		maps.Copy(vars, base)
		if solid {
			maps.Copy(vars, deckTokens(t, ".dk[data-solid]"))
		}
		ref := regexp.MustCompile(`var\((--[\w-]+)\)`)
		var value func(string) string
		value = func(s string) string {
			return ref.ReplaceAllStringFunc(s, func(m string) string {
				key := ref.FindStringSubmatch(m)[1]
				if vars[key] == "" {
					t.Fatalf("%s: %s is not set", name, key)
				}
				return value(vars[key])
			})
		}
		// over lays the layers of a background on each of below, the last one first.
		over := func(background string, below []colour) []colour {
			t.Helper()
			layers := selectors(value(background))
			for i := len(layers) - 1; i >= 0; i-- {
				if strings.TrimSpace(layers[i]) == "none" {
					continue
				}
				stops := colourLiteral.FindAllString(layers[i], -1)
				if len(stops) == 0 {
					t.Fatalf("%s: no colour in %s", name, layers[i])
				}
				var next []colour
				for _, b := range below {
					for _, stop := range stops {
						next = append(next, cssColour(t, stop).over(b))
					}
				}
				below = next
			}
			return below
		}
		one := func(token string) colour {
			t.Helper()
			return cssColour(t, value("var("+token+")"))
		}
		lowest := 99.0
		check := func(need float64, what string, fore colour, behind []colour) {
			t.Helper()
			worst := 99.0
			for _, b := range behind {
				worst = min(worst, contrast(fore.over(b), b))
			}
			if worst < need {
				t.Errorf("%s: %s is %.2f, under %.1f", name, what, worst, need)
			}
			if need == text {
				lowest = min(lowest, worst)
			}
		}
		ground := over("var(--wall)", []colour{{a: 1}})
		raised := over("var(--raised-bg)", ground)
		grounds := map[string][]colour{
			"the ground": ground, "a raised key": raised, "a sunk tile": over("var(--sunk-bg)", ground),
		}
		for where, behind := range grounds {
			for _, token := range []string{"--ink", "--ink-2", "--ink-3", "--lit", "--ok", "--need-ink", "--busy-ink", "--bad-ink"} {
				check(text, token+" on "+where, one(token), behind)
			}
			for _, token := range []string{"--busy", "--bad", "--need"} {
				check(mark, token+" on "+where, one(token), behind)
			}
		}
		// A tint is the drawing of a mark, and the letters that stand for one.
		for _, word := range model.Colours {
			tint := cssColour(t, monoTokens(t, `.dk[data-mark="plain"] [data-c="`+word+`"]`)["--tint"])
			check(text, "the "+word+" tint on a raised key", tint, raised)
		}
		on := over(lit, ground)
		for _, token := range []string{"--ink", "--lit"} {
			check(text, token+" on a key that is on", one(token), on)
		}
		for _, token := range []string{"--ink", "--ink-2", "--ink-3"} {
			check(text, token+" on a pressed key", one(token), over("var(--down-bg)", ground))
		}
		check(text, "--ink on --fill-bg", one("--ink"), over("var(--fill-bg)", raised))
		// The slider's handle is the ink at a part of its strength.
		grip := one("--grip")
		grip.a *= handle
		check(mark, "the slider's handle", grip, over("var(--fill-bg)", raised))
		card := over("var(--need-bg)", ground)
		inset := over("var(--need-in)", card)
		check(text, "--on-need on the card", one("--on-need"), card)
		check(text, "--on-need-2 on the card", one("--on-need-2"), card)
		check(text, "--on-need in the card's box", one("--on-need"), inset)
		check(text, "--go-ink on --go-bg", one("--go-ink"), over("var(--go-bg)", card))
		t.Logf("%s: lowest text %.2f", name, lowest)
	}
}
