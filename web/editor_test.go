package web

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The stylesheets of the editor that may use its colours but name none.
var editorSheets = []string{"admin/editor.css"}

const editorTheme = "admin/theme.css"

// themeBlocks reads theme.css: the values of both versions, and in the first
// :root and the light one the names that each of them sets.
func themeBlocks(t *testing.T) (dark, light map[string]string, first, changed []string) {
	t.Helper()
	dark, light = map[string]string{}, map[string]string{}
	var lightRules []cssRule
	for _, rule := range cssFile(t, editorTheme) {
		switch {
		case rule.at == "" && rule.selector == ":root":
			for _, decl := range rule.decls {
				dark[decl[0]] = decl[1]
				light[decl[0]] = decl[1]
			}
			if first == nil {
				for _, decl := range rule.decls {
					first = append(first, decl[0])
				}
			}
		case rule.at == "@media (prefers-color-scheme: light)" && rule.selector == ":root":
			lightRules = append(lightRules, rule)
		default:
			t.Errorf("theme.css has the rule %s %s", rule.at, rule.selector)
		}
	}
	for _, rule := range lightRules {
		for _, decl := range rule.decls {
			light[decl[0]] = decl[1]
			changed = append(changed, decl[0])
		}
	}
	if len(first) == 0 || len(changed) == 0 {
		t.Fatalf("theme.css: %d names in the first :root, %d in the light one", len(first), len(changed))
	}
	return dark, light, first, changed
}

// The editor's colours are only in theme.css, with the same names in both
// versions, and never orange. No other stylesheet of the editor names a colour,
// or a colour of the deck but for a key that it draws.
func TestRule114(t *testing.T) {
	dark, light, first, changed := themeBlocks(t)
	defined := map[string]bool{}
	for _, vars := range []map[string]string{dark, light} {
		for name, value := range vars {
			defined[name] = true
			if name != "color-scheme" && !strings.HasPrefix(name, "--e-") {
				t.Errorf("theme.css defines %s", name)
			}
			if strings.Contains(strings.ToUpper(value), "#FF8A1F") {
				t.Errorf("theme.css: %s is orange", name)
			}
		}
	}
	slices.Sort(first)
	slices.Sort(changed)
	if !slices.Equal(first, changed) {
		t.Errorf("the light version sets %v, the first :root %v", changed, first)
	}

	colours := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}([^a-z0-9_-]|$)|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)\(`)
	accent := regexp.MustCompile(`var\(\s*--accent\s*[,)]`)
	deck := regexp.MustCompile(`var\(\s*--(bg|key|down|well|line|text|dim|faint|brand|ok|bad|busy)\s*[,)]`)
	drawn := regexp.MustCompile(`\.deck([^\w-]|$)`)
	for _, name := range editorSheets {
		for _, rule := range cssFile(t, name) {
			for _, decl := range rule.decls {
				defined[decl[0]] = true
			}
		}
	}
	used := regexp.MustCompile(`var\(\s*(--e-[\w-]*)`)
	for _, name := range editorSheets {
		src := cssComments.ReplaceAllString(readFile(t, name), "")
		if found := colours.FindString(src); found != "" {
			t.Errorf("%s has the colour %q", name, found)
		}
		if found := accent.FindString(src); found != "" {
			t.Errorf("%s has %q", name, found)
		}
		for _, m := range used.FindAllStringSubmatch(src, -1) {
			if !defined[m[1]] {
				t.Errorf("%s uses %s, which is not defined", name, m[1])
			}
		}
		for _, rule := range cssFile(t, name) {
			if drawn.MatchString(rule.selector) {
				continue
			}
			for _, decl := range rule.decls {
				if found := deck.FindString(decl[1]); found != "" {
					t.Errorf("%s: %s has %q, a colour of the deck", name, rule.selector, found)
				}
			}
		}
	}
}

// selectors splits a selector list at the commas that are in no parentheses.
func selectors(list string) []string {
	var out []string
	depth, start := 0, 0
	for i, c := range list {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(list[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(list[start:]))
}

// In both versions all text reaches 4.5:1 on every surface it stands on. Red
// that doesn't is used for marks only, at 3:1.
func TestRule115(t *testing.T) {
	dark, light, _, _ := themeBlocks(t)
	surfaces := []string{"bg", "panel", "raise", "raise-2", "field", "trough"}
	text := []string{"ink", "ink-2", "ink-3", "lit-ink", "ok", "bad-ink", "busy", "warn-ink"}
	pairs := []struct {
		need         float64
		backs, texts []string
	}{
		{4.5, surfaces, text},
		{4.5, []string{"press"}, []string{"ink", "ink-2"}},
		{4.5, []string{"lit"}, []string{"on-lit"}},
		{3, []string{"bg", "panel", "raise", "raise-2"}, []string{"bad"}},
	}
	for _, version := range []struct {
		name string
		vars map[string]string
	}{{"dark", dark}, {"light", light}} {
		get := func(name string) colour {
			t.Helper()
			c, ok := hexColour(version.vars["--e-"+name])
			if !ok {
				t.Fatalf("%s: --e-%s is %q, not a colour", version.name, name, version.vars["--e-"+name])
			}
			return c
		}
		lowest := map[float64]float64{}
		for _, p := range pairs {
			for _, back := range p.backs {
				behind := get(back)
				if behind.a != 1 {
					t.Fatalf("%s: the surface --e-%s is not opaque", version.name, back)
				}
				for _, name := range p.texts {
					ratio := contrast(get(name).over(behind), behind)
					if ratio < p.need {
						t.Errorf("%s: %s on %s is %.2f, under %.1f", version.name, name, back, ratio, p.need)
					}
					if was, ok := lowest[p.need]; !ok || ratio < was {
						lowest[p.need] = ratio
					}
				}
			}
		}
		t.Logf("%s: lowest text %.2f, lowest mark %.2f", version.name, lowest[4.5], lowest[3])
	}

	red := regexp.MustCompile(`var\(\s*--e-bad\s*[,)]`)
	for _, name := range editorSheets {
		for _, rule := range cssFile(t, name) {
			for _, decl := range rule.decls {
				if decl[0] != "color" || !red.MatchString(decl[1]) {
					continue
				}
				for _, selector := range selectors(rule.selector) {
					if !strings.HasSuffix(selector, ".ic") && !strings.HasSuffix(selector, ".dot") {
						t.Errorf("%s: %s has text in --e-bad", name, selector)
					}
				}
			}
		}
	}
}

// A button with only a picture has a name, and every picture that is asked for
// exists.
func TestRule117(t *testing.T) {
	_, rest, found := strings.Cut(readFile(t, "admin/icons.js"), "const ICONS = {")
	block, _, closed := strings.Cut(rest, "\n};")
	if !found || !closed {
		t.Fatal("ICONS object not found")
	}
	icons := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*'?([a-z-]+)'?:\s*\[`).FindAllStringSubmatch(block, -1) {
		icons[m[1]] = true
	}
	if len(icons) == 0 {
		t.Fatal("ICONS has no names")
	}
	unnamed := regexp.MustCompile("\\biconButton\\(\\s*(?:'[^']*'|\"[^\"]*\"|`[^`]*`)\\s*,\\s*(?:''|\"\"|``)")
	asked := regexp.MustCompile("\\b(?:icon|iconButton)\\(\\s*(?:'([^']*)'|\"([^\"]*)\"|`([^`]*)`)")
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		src := readFile(t, name)
		if name != "admin/parts.js" && strings.Contains(src, "btn icon") {
			t.Errorf("%s has \"btn icon\": use iconButton of parts.js", name)
		}
		for _, found := range unnamed.FindAllString(src, -1) {
			t.Errorf("%s: %s has no name", name, found)
		}
		for _, m := range asked.FindAllStringSubmatch(src, -1) {
			if icon := m[1] + m[2] + m[3]; !icons[icon] {
				t.Errorf("%s asks for the icon %q, which is not in ICONS", name, icon)
			}
		}
	}
}

// Where the keyboard is, one line shows it. Nothing takes the line away and
// nothing else looks like it.
func TestRule118(t *testing.T) {
	found := 0
	for _, name := range editorSheets {
		for _, rule := range cssFile(t, name) {
			for _, decl := range rule.decls {
				if decl[0] != "outline" && !strings.HasPrefix(decl[0], "outline-") {
					continue
				}
				found++
				if !strings.Contains(rule.selector, ":focus-visible") {
					t.Errorf("%s: %s sets %s", name, rule.selector, decl[0])
				}
				if slices.ContainsFunc(strings.Fields(decl[1]), func(word string) bool {
					return word == "none" || word == "0" || word == "0px"
				}) {
					t.Errorf("%s: %s sets %s: %s", name, rule.selector, decl[0], decl[1])
				}
			}
		}
	}
	if found == 0 {
		t.Error("the editor draws no line where the keyboard is")
	}
}
