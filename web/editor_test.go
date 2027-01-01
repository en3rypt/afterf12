package web

import (
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const editorTheme = "admin/theme.css"

// comingUp are the scripts, pictures and colours whose first user is still to
// come, with the task or view that brings it. An entry is taken out once it is
// used; it is empty between the phases of a build.
var comingUp = map[string]string{
	"admin/places.js":  "the Deck view of phase 6",
	"admin/preview.js": "the Deck view of phase 6",
	"side":             "the choice of the device on the Deck view of phase 6",
	"up":               "the choice of the device on the Deck view of phase 6",
	"tablet":           "the choice of the device on the Deck view of phase 6",
	"--e-hues":         "the sliders of the Style page of phase 6",
}

// editorIcons are the names of the pictures that icons.js draws.
func editorIcons(t *testing.T) map[string]bool {
	t.Helper()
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
	return icons
}

// shownIcons are the names that the editor asks a picture by: as the first
// argument of a part that draws one, in the table of pages, and in the table of
// the pictures of steps.
func shownIcons(t *testing.T) map[string]bool {
	t.Helper()
	shown := map[string]bool{}
	first := regexp.MustCompile(`\b(?:icon|iconButton|tile|empty)\(\s*([^,)]*)`)
	quoted := regexp.MustCompile(`'([a-z-]+)'`)
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" || name == "admin/icons.js" {
			continue
		}
		for _, call := range first.FindAllStringSubmatch(readFile(t, name), -1) {
			for _, m := range quoted.FindAllStringSubmatch(call[1], -1) {
				shown[m[1]] = true
			}
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*\['[a-z]+', '[^']*', '([a-z-]+)'`).FindAllStringSubmatch(readFile(t, "admin/admin.js"), -1) {
		shown[m[1]] = true
	}
	_, rest, found := strings.Cut(readFile(t, "admin/macros.js"), "const PICTURES = {")
	block, _, closed := strings.Cut(rest, "\n};")
	if !found || !closed {
		t.Fatal("PICTURES not found")
	}
	for _, m := range regexp.MustCompile(`:\s*'([a-z-]+)'`).FindAllStringSubmatch(block, -1) {
		shown[m[1]] = true
	}
	return shown
}

// inUse fails for a name that nothing uses, unless it is in comingUp, and for
// an entry of comingUp that is used by now.
func inUse(t *testing.T, what, name string, used bool) {
	t.Helper()
	switch _, coming := comingUp[name]; {
	case !used && !coming:
		t.Errorf("nothing uses the %s %s", what, name)
	case used && coming:
		t.Errorf("comingUp has the %s %s, which is used", what, name)
	}
}

// editorSheets are the stylesheets of the editor that may use its colours but
// name none.
func editorSheets(t *testing.T) []string {
	t.Helper()
	return slices.DeleteFunc(files(t, "admin"), func(name string) bool {
		return path.Ext(name) != ".css" || name == editorTheme
	})
}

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
// or a colour of the deck but for a key that it draws. Every colour and every
// picture is used.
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
	sheets := editorSheets(t)
	for _, name := range sheets {
		for _, rule := range cssFile(t, name) {
			for _, decl := range rule.decls {
				defined[decl[0]] = true
			}
		}
	}
	used := regexp.MustCompile(`var\(\s*(--e-[\w-]*)`)
	// The colours and the measures of the editor: theme.css does not count as a
	// user of its own.
	named := map[string]bool{}
	for _, name := range first {
		named[name] = false
	}
	for _, rule := range cssFile(t, "admin/editor.css") {
		if rule.selector == ":root" {
			for _, decl := range rule.decls {
				named[decl[0]] = false
			}
		}
	}
	for _, name := range sheets {
		src := cssComments.ReplaceAllString(readFile(t, name), "")
		if found := colours.FindString(src); found != "" {
			t.Errorf("%s has the colour %q", name, found)
		}
		if found := accent.FindString(src); found != "" {
			t.Errorf("%s has %q", name, found)
		}
		for _, m := range used.FindAllStringSubmatch(src, -1) {
			if _, ours := named[m[1]]; ours {
				named[m[1]] = true
			}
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

	for name, is := range named {
		if strings.HasPrefix(name, "--e-") {
			inUse(t, "colour or measure", name, is)
		}
	}
	shown := shownIcons(t)
	for name := range editorIcons(t) {
		inUse(t, "picture", name, shown[name])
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

// withoutNot cuts every :not(…) out of a selector.
func withoutNot(selector string) string {
	for {
		before, rest, found := strings.Cut(selector, ":not(")
		if !found {
			return selector
		}
		depth, end := 1, len(rest)
		for i, c := range rest {
			if c == '(' {
				depth++
			} else if c == ')' {
				if depth--; depth == 0 {
					end = i + 1
					break
				}
			}
		}
		selector = before + rest[end:]
	}
}

// In both versions all text reaches 4.5:1 on every surface it stands on. Red
// that doesn't is used for marks only, at 3:1. A colour for every p of a
// container stays light, so that .error, .hint and .dim win.
func TestRule115(t *testing.T) {
	dark, light, _, _ := themeBlocks(t)
	surfaces := []string{"bg", "panel", "raise", "raise-2", "field", "trough"}
	text := []string{"ink", "ink-2", "ink-3", "lit-ink", "ok", "bad-ink", "busy", "warn-ink"}
	marks := []string{"c-blue", "c-sky", "c-violet", "c-teal", "c-pink", "c-slate"}
	pairs := []struct {
		need         float64
		backs, texts []string
	}{
		{4.5, surfaces, text},
		{4.5, []string{"press"}, []string{"ink", "ink-2"}},
		{4.5, []string{"lit"}, []string{"on-lit"}},
		{4.5, []string{"bad"}, []string{"on-bad"}},
		{3, []string{"bg", "panel", "raise", "raise-2"}, []string{"bad"}},
		// The colours of a key are marks.
		{3, []string{"bg", "panel", "raise", "raise-2"}, marks},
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
		// A mark also stands on a field of its own colour, which lies on one of
		// those surfaces.
		field := 21.0
		for _, name := range marks {
			for _, back := range []string{"bg", "panel", "raise", "raise-2"} {
				behind := get(name + "-soft").over(get(back))
				field = min(field, contrast(get(name), behind))
			}
		}
		if field < 3 {
			t.Errorf("%s: a colour of a key is %.2f on its own field, under 3", version.name, field)
		}
		t.Logf("%s: lowest text %.2f, lowest mark %.2f, on its field %.2f", version.name, lowest[4.5], lowest[3], field)
	}

	red := regexp.MustCompile(`var\(\s*--e-bad\s*[,)]`)
	// The last part of a selector is a p with nothing added.
	bare := regexp.MustCompile(`(^|[\s>+~])p$`)
	drawn := regexp.MustCompile(`\.deck([^\w-]|$)`)
	for _, name := range editorSheets(t) {
		for _, rule := range cssFile(t, name) {
			for _, decl := range rule.decls {
				if decl[0] != "color" {
					continue
				}
				for _, selector := range selectors(rule.selector) {
					if red.MatchString(decl[1]) && !strings.HasSuffix(selector, ".ic") && !strings.HasSuffix(selector, ".dot") {
						t.Errorf("%s: %s has text in --e-bad", name, selector)
					}
					if !drawn.MatchString(selector) && !strings.HasPrefix(selector, ":where(") && bare.MatchString(withoutNot(selector)) {
						t.Errorf("%s: %s colours every p, and outweighs .error, .hint and .dim: begin it with :where", name, selector)
					}
				}
			}
		}
	}
}

// editorPages are the addresses of the views, in the order of admin.js.
func editorPages(t *testing.T) []string {
	t.Helper()
	_, rest, found := strings.Cut(readFile(t, "admin/admin.js"), "const PAGES = [")
	block, _, closed := strings.Cut(rest, "\n];")
	if !found || !closed {
		t.Fatal("PAGES not found")
	}
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^\s*\['([a-z]+)',`).FindAllStringSubmatch(block, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

// oldAddresses are the addresses of before, each with the one it leads to.
func oldAddresses(t *testing.T) map[string]string {
	t.Helper()
	_, rest, found := strings.Cut(readFile(t, "admin/admin.js"), "const OLD = {")
	block, _, closed := strings.Cut(rest, "};")
	if !found || !closed {
		t.Fatal("OLD not found")
	}
	old := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+): '(\w+)'`).FindAllStringSubmatch(block, -1) {
		old[m[1]] = m[2]
	}
	return old
}

// The shell lists the nine views in one table, Overview first, and marks the one
// on screen; the page loads every file of the editor. The map is decision 1 of
// the plan of the redesign: Overview; Deck, Style, Macros, Shared; Phones,
// Agents; Settings. The addresses it gave up keep working.
func TestRule116(t *testing.T) {
	shell := readFile(t, "admin/admin.js")
	ids := editorPages(t)
	if want := []string{"overview", "deck", "style", "macros", "shared", "phones", "agents", "settings", "help"}; !slices.Equal(ids, want) {
		t.Errorf("PAGES holds %v, want %v", ids, want)
	}
	if old, want := oldAddresses(t), map[string]string{"layout": "deck", "look": "style", "claude": "agents", "codex": "agents"}; !maps.Equal(old, want) {
		t.Errorf("OLD holds %v, want %v", old, want)
	}
	for _, want := range []string{`'aria-current'`, `'aria-label': 'Views'`} {
		if !strings.Contains(shell, want) {
			t.Errorf("admin.js does not have %s", want)
		}
	}

	page := readFile(t, "admin/index.html")
	var sheets []string
	for _, m := range regexp.MustCompile(`<link rel="stylesheet" href="/s/([^"]*)">`).FindAllStringSubmatch(page, -1) {
		sheets = append(sheets, m[1])
	}
	want := []string{"shared/tokens.css", "shared/keys.css", editorTheme, "shared/deck.css", "admin/editor.css", "admin/preview.css"}
	if len(sheets) < len(want) || !slices.Equal(sheets[:len(want)], want) {
		t.Errorf("index.html links %v, which does not begin with %v", sheets, want)
	}
	for _, name := range files(t, "admin") {
		if path.Ext(name) == ".css" && !slices.Contains(want, name) {
			want = append(want, name)
		}
	}
	slices.Sort(sheets)
	slices.Sort(want)
	if !slices.Equal(sheets, want) {
		t.Errorf("index.html links %v, want each of %v once", sheets, want)
	}
	if n := strings.Count(page, "<script"); n != 1 {
		t.Errorf("index.html has %d scripts, want 1", n)
	}

	var scripts []string
	imported := map[string]bool{}
	imports := regexp.MustCompile(`(?m)(?:\bfrom|^import)\s+'\./([^']*)'`)
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		scripts = append(scripts, name)
		for _, m := range imports.FindAllStringSubmatch(readFile(t, name), -1) {
			if other := "admin/" + m[1]; other != name {
				imported[other] = true
			}
		}
	}
	for _, name := range scripts {
		if name == "admin/admin.js" {
			continue
		}
		if _, coming := comingUp[name]; coming && imported[name] {
			t.Errorf("comingUp has the script %s, which is imported", name)
		} else if !coming && !imported[name] {
			t.Errorf("no script imports %s", name)
		}
	}
}

// The editor asks the program for what it asked for before the new look and, from
// phase 4 on, for the history, the backups, starting again and choosing a
// folder: only through api.js, and it keeps and sends nothing elsewhere. Phase 5
// adds what phones did lately.
func TestRule119(t *testing.T) {
	used := []string{
		"/admin/apps", "/admin/arrivals", "/admin/backup", "/admin/backup/read", "/admin/backup/restore", "/admin/choose",
		"/admin/claude", "/admin/claude/install", "/admin/claude/plan", "/admin/claude/uninstall",
		"/admin/codex", "/admin/codex/install", "/admin/codex/plan", "/admin/codex/uninstall", "/admin/config",
		"/admin/devices", "/admin/devices/", "/admin/git", "/admin/help", "/admin/history", "/admin/history/back",
		"/admin/history/page", "/admin/input", "/admin/input/ask", "/admin/log/open", "/admin/login",
		"/admin/macro/cancel",
		"/admin/macro/run", "/admin/own", "/admin/pair", "/admin/path", "/admin/private", "/admin/push",
		"/admin/push/test", "/admin/quit", "/admin/release", "/admin/reset", "/admin/script/test", "/admin/system",
		"/admin/template/export", "/admin/template/read", "/admin/usage", "/admin/usage/install",
		"/admin/usage/plan", "/admin/usage/uninstall",
	}
	// The routes of styles, which the views of phase 6 ask one after the other.
	coming := []string{"/admin/style", "/admin/style/export", "/admin/style/read", "/admin/style/resolve"}
	address := regexp.MustCompile("['\"`](/admin/[\\w/-]*)")
	var got []string
	for _, name := range files(t, "admin") {
		if path.Ext(name) != ".js" {
			continue
		}
		src := readFile(t, name)
		// The first start keeps that it was done, in the browser alone.
		if name == "admin/first.js" {
			for _, kept := range []string{"localStorage.getItem('deck.first')", "localStorage.setItem('deck.first', 'done')"} {
				src = strings.Replace(src, kept, "", 1)
			}
		}
		for _, m := range address.FindAllStringSubmatch(src, -1) {
			got = append(got, m[1])
		}
		if name != "admin/api.js" && strings.Contains(src, "fetch(") {
			t.Errorf("%s has \"fetch(\": ask through api.js", name)
		}
		for _, other := range []string{"XMLHttpRequest", "sendBeacon", "WebSocket", "EventSource", "localStorage"} {
			if strings.Contains(src, other) {
				t.Errorf("%s has %q", name, other)
			}
		}
	}
	slices.Sort(got)
	got = slices.Compact(got)
	for _, one := range got {
		if !slices.Contains(used, one) && !slices.Contains(coming, one) {
			t.Errorf("the editor names %s, which it did not before", one)
		}
	}
	for _, one := range used {
		if !slices.Contains(got, one) {
			t.Errorf("the editor no longer names %s", one)
		}
	}
}

// A button with only a picture has a name, and every picture that is asked for
// exists.
func TestRule117(t *testing.T) {
	icons := editorIcons(t)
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
	for _, name := range editorSheets(t) {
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

// Every address that the editor ever had leads somewhere, and so does the one
// that the menu opens.
func TestRule120(t *testing.T) {
	ids, old := editorPages(t), oldAddresses(t)
	for _, id := range []string{"layout", "look", "macros", "phones", "claude", "codex", "settings"} {
		if !slices.Contains(ids, id) && !slices.Contains(ids, old[id]) {
			t.Errorf("the address %s leads nowhere", id)
		}
	}
	menu, err := os.ReadFile("../cmd/deck/menu.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const pagePhones = "([a-z]+)"`).FindSubmatch(menu)
	if m == nil {
		t.Fatal("pagePhones not found")
	}
	if !slices.Contains(ids, string(m[1])) {
		t.Errorf("the menu opens %s, which is not in PAGES", m[1])
	}
}

// A drawer is the only dialog of the editor. While it is open the rest of the
// page is out of reach, and closing it takes that back.
func TestRule121(t *testing.T) {
	parts := readFile(t, "admin/parts.js")
	for _, want := range []string{
		`setAttribute('inert'`, `removeAttribute('inert')`,
		`setAttribute('aria-expanded'`, `removeAttribute('aria-expanded')`,
		// The node's attributes are set from one table and taken back from it.
		`'aria-modal': 'true'`, `node.removeAttribute(key)`,
	} {
		if !strings.Contains(parts, want) {
			t.Errorf("parts.js does not have %s", want)
		}
	}
	dialog := regexp.MustCompile(`\brole['"]?\s*[:=,]\s*['"]dialog`)
	for _, name := range files(t, "admin") {
		src := readFile(t, name)
		if name != "admin/parts.js" && dialog.MatchString(src) {
			t.Errorf("%s makes a dialog: use drawer of parts.js", name)
		}
		for _, other := range []string{"showModal", "<dialog", "el('dialog'"} {
			if strings.Contains(src, other) {
				t.Errorf("%s has %q", name, other)
			}
		}
	}
}

// Every type of action of the model has a right, or none, in rightOf, and full
// control is the first four rights.
func TestRights(t *testing.T) {
	sources, err := os.ReadDir("../internal/model")
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	action := regexp.MustCompile(`(?m)^\s*Act[A-Z]\w*\s*=\s*"([^"]+)"`)
	for _, source := range sources {
		if name := source.Name(); strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			src, err := os.ReadFile("../internal/model/" + name)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range action.FindAllSubmatch(src, -1) {
				types = append(types, string(m[1]))
			}
		}
	}
	if len(types) == 0 {
		t.Fatal("no types of action found in internal/model")
	}
	rights := readFile(t, "admin/rights.js")
	_, rest, found := strings.Cut(rights, "function rightOf(action) {")
	body, _, closed := strings.Cut(rest, "\n}")
	if !found || !closed {
		t.Fatal("rightOf not found")
	}
	for _, one := range types {
		if !strings.Contains(body, "case '"+one+"':") {
			t.Errorf("rightOf has no case for %s", one)
		}
	}

	_, rest, found = strings.Cut(rights, "const RIGHTS = [")
	block, _, closed := strings.Cut(rest, "\n];")
	if !found || !closed {
		t.Fatal("RIGHTS not found")
	}
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^\s*\['([a-z]+)',`).FindAllStringSubmatch(block, -1) {
		ids = append(ids, m[1])
	}
	if want := []string{"keys", "macros", "approve", "sessions", "read", "type"}; !slices.Equal(ids, want) {
		t.Errorf("RIGHTS holds %v, want %v", ids, want)
	}
	if !strings.Contains(rights, "const FULL = RIGHTS.slice(0, -2).map(([id]) => id);") {
		t.Error("FULL is not the first four of RIGHTS")
	}
}

// functionBody is the text of the exported function of that name in parts.js.
func functionBody(t *testing.T, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(readFile(t, "admin/parts.js"), "export function "+name+"(")
	body, _, closed := strings.Cut(rest, "\n}")
	if !found || !closed {
		t.Fatalf("parts.js has no function %s", name)
	}
	return body
}

// A question has the way out first and puts the focus there, and only the
// question has a button that is filled with red.
func TestRule125(t *testing.T) {
	body := functionBody(t, "ask")
	stay, away := strings.Index(body, "const stayButton = el("), strings.Index(body, "const goButton = el(")
	if stay < 0 || away < 0 || stay > away {
		t.Errorf("ask does not make the button that stays before the one that goes")
	}
	if !strings.Contains(body, "el('div', { class: 'acts' }, stayButton, goButton)") {
		t.Errorf("ask does not put the button that stays first")
	}
	if n := strings.Count(body, ".focus("); n != 1 || !strings.Contains(body, "stayButton.focus()") {
		t.Errorf("ask focuses %d times, want only the button that stays", n)
	}
	for _, name := range files(t, "admin") {
		if path.Ext(name) == ".js" && name != "admin/parts.js" && strings.Contains(readFile(t, name), "fill-bad") {
			t.Errorf("%s has \"fill-bad\": use ask of parts.js", name)
		}
	}
}

// A question can head what stops and what stays, and can offer a third way
// between the one that stays and the one that goes.
func TestAskHeadingsAndThirdWay(t *testing.T) {
	body := functionBody(t, "ask")
	for _, want := range []string{
		"heads = false", "'What stops'", "'What stays'",
		"goButton.before(el('button'", "await other.run()", "error.textContent = err.message",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ask does not have %s", want)
		}
	}
}

// What was done is announced: the place that says it is there before anything is
// said, and nothing takes a message away by the clock.
func TestRule126(t *testing.T) {
	before, after, found := strings.Cut(functionBody(t, "said"), "const say = ")
	if !found || !strings.Contains(before, "role: 'status'") || strings.Contains(after, "status") {
		t.Errorf("said does not make role=\"status\" when it is made, and only then")
	}
	if strings.Contains(readFile(t, "admin/parts.js"), "setTimeout") {
		t.Errorf("parts.js has setTimeout")
	}
}
