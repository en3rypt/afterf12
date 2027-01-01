package web

import (
	"bytes"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

func TestSymbolNames(t *testing.T) {
	src, err := FS.ReadFile("shared/symbols.js")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(src), "export const SYMBOLS = {")
	block, _, closed := strings.Cut(rest, "\n};")
	if !found || !closed {
		t.Fatal("SYMBOLS object not found")
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^\s*'?([a-z-]+)'?:\s*'`).FindAllStringSubmatch(block, -1) {
		names = append(names, m[1])
	}
	if !slices.Equal(names, model.Symbols) {
		t.Errorf("symbols.js has %v, model.Symbols is %v", names, model.Symbols)
	}
}

// The setup page is served unencrypted, so it must show no fingerprint of its
// own, and it has no link into the phone's settings.
func TestRule36(t *testing.T) {
	entries, err := FS.ReadDir("setup")
	if err != nil || len(entries) == 0 {
		t.Fatalf("setup: %d entries, err %v", len(entries), err)
	}
	link := regexp.MustCompile(`(?i)intent:`)
	pairs := regexp.MustCompile(`(?i)[0-9a-f]{2}:[0-9a-f]{2}:`)
	for _, entry := range entries {
		src, err := FS.ReadFile("setup/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []*regexp.Regexp{link, pairs} {
			if found := banned.Find(src); found != nil {
				t.Errorf("setup/%s has %q", entry.Name(), found)
			}
		}
	}
}

// Only these folders are in the program, so the test page is not.
func TestRule37(t *testing.T) {
	entries, err := FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"admin", "extra", "phone", "setup", "shared"}; !slices.Equal(names, want) {
		t.Errorf("embedded are %v, want %v", names, want)
	}
}

func TestFoldersEmbedded(t *testing.T) {
	for _, dir := range []string{"shared", "phone", "extra", "admin", "setup"} {
		entries, err := FS.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			t.Errorf("%s: %d entries, err %v", dir, len(entries), err)
		}
	}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	src, err := FS.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// files lists the files under the given folders of FS.
func files(t *testing.T, folders ...string) []string {
	t.Helper()
	var names []string
	for _, folder := range folders {
		err := fs.WalkDir(FS, folder, func(name string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				names = append(names, name)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return names
}

// The first load is web/phone and web/shared. It may name a file of web/extra
// only in a dynamic import, in the links to the quieter look, to the light
// version of a request and to the old sheets, and as the source of the video
// that keeps the screen on.
func TestRule51(t *testing.T) {
	allowed := regexp.MustCompile("\\bimport\\(\\s*[`'\"]/s/extra/[^`'\"]*[`'\"]\\s*\\)" +
		`|\bhref: '/s/extra/(light|mono|sheets)\.css'` +
		`|\bvideo\.src = '/s/extra/awake\.mp4'`)
	extra := files(t, "extra")
	for _, name := range files(t, "phone", "shared") {
		if path.Ext(name) == ".mp4" {
			continue
		}
		rest := allowed.ReplaceAllString(readFile(t, name), "")
		if strings.Contains(rest, "extra/") {
			t.Errorf("%s names the extra folder outside import(), the three links and the video", name)
		}
		for _, other := range extra {
			if strings.Contains(rest, path.Base(other)) {
				t.Errorf("%s names %s outside import(), the three links and the video", name, other)
			}
		}
	}
}

type cssRule struct {
	at       string // the at-rule around it, or ""
	selector string
	decls    [][2]string // property and value
}

var cssComments = regexp.MustCompile(`(?s)/\*.*?\*/`)

// parseCSS reads the style rules of src, which has no comments, no braces and
// no semicolons in its values.
func parseCSS(t *testing.T, src, at string) []cssRule {
	t.Helper()
	var rules []cssRule
	for {
		head, rest, found := strings.Cut(src, "{")
		if !found {
			if strings.TrimSpace(src) != "" {
				t.Fatalf("css outside a rule: %q", src)
			}
			return rules
		}
		depth, end := 1, -1
		for i := 0; i < len(rest) && end < 0; i++ {
			switch rest[i] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					end = i
				}
			}
		}
		if end < 0 {
			t.Fatalf("css rule %q is not closed", head)
		}
		body, selector := rest[:end], strings.Join(strings.Fields(head), " ")
		src = rest[end+1:]
		if strings.HasPrefix(selector, "@") {
			rules = append(rules, parseCSS(t, body, selector)...)
			continue
		}
		rule := cssRule{at: at, selector: selector}
		for _, decl := range strings.Split(body, ";") {
			if strings.TrimSpace(decl) == "" {
				continue
			}
			property, value, ok := strings.Cut(decl, ":")
			if !ok {
				t.Fatalf("%s: %q is no declaration", selector, decl)
			}
			rule.decls = append(rule.decls, [2]string{strings.TrimSpace(property), strings.TrimSpace(value)})
		}
		rules = append(rules, rule)
	}
}

func cssFile(t *testing.T, name string) []cssRule {
	t.Helper()
	return parseCSS(t, cssComments.ReplaceAllString(readFile(t, name), ""), "")
}

type colour struct{ r, g, b, a float64 }

func hexColour(s string) (colour, bool) {
	digits, ok := strings.CutPrefix(s, "#")
	if len(digits) == 6 {
		digits += "FF"
	}
	n, err := strconv.ParseUint(digits, 16, 32)
	if !ok || len(digits) != 8 || err != nil {
		return colour{}, false
	}
	return colour{float64(n >> 24), float64(n >> 16 & 0xFF), float64(n >> 8 & 0xFF), float64(n&0xFF) / 255}, true
}

// over lays c on an opaque colour.
func (c colour) over(below colour) colour {
	mix := func(top, under float64) float64 { return top*c.a + under*(1-c.a) }
	return colour{mix(c.r, below.r), mix(c.g, below.g), mix(c.b, below.b), 1}
}

// luminance and contrast are those of WCAG 2.
func (c colour) luminance() float64 {
	linear := func(v float64) float64 {
		if v /= 255; v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.r) + 0.7152*linear(c.g) + 0.0722*linear(c.b)
}

func contrast(a, b colour) float64 {
	hi, lo := a.luminance(), b.luminance()
	if hi < lo {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

// pair is text in the colours of on the surface named back.
type pair struct {
	back  string
	texts []string
}

// Every theme in every style keeps all text at 4.5:1 against the worst point
// behind it. The colours are those of tokens.css and look.css.
func TestRule52(t *testing.T) {
	const need = 4.5
	sheets := map[string][]cssRule{"tokens": cssFile(t, "shared/tokens.css"), "look": cssFile(t, "extra/look.css")}
	six := []string{"text", "dim", "accent", "ok", "bad", "busy"}
	solid := []pair{
		{"key", six},
		{"bg", []string{"text", "dim", "faint", "accent", "bad"}},
		{"well", []string{"dim", "faint", "ok", "bad"}},
		{"down", []string{"text"}},
		{"accent", []string{"bg"}},
		{"text", []string{"bg"}},
	}
	for _, theme := range []string{"graphite", "midnight", "moss", "paper"} {
		// env holds the custom properties of an element: those of the theme, then
		// of the given selectors, later ones winning as in the files.
		env := func(selectors ...string) map[string]string {
			t.Helper()
			vars := map[string]string{}
			add := func(file, selector string) {
				found := false
				for _, rule := range sheets[file] {
					if rule.at != "" || rule.selector != selector {
						continue
					}
					found = true
					for _, decl := range rule.decls {
						if name, custom := strings.CutPrefix(decl[0], "--"); custom {
							vars[name] = decl[1]
						}
					}
				}
				if !found {
					t.Fatalf("%s.css has no rule %s", file, selector)
				}
			}
			add("tokens", ":root")
			add("look", "[data-theme]")
			add("look", `[data-theme="`+theme+`"]`)
			for _, selector := range selectors {
				add("look", selector)
			}
			return vars
		}
		get := func(vars map[string]string, name string) colour {
			t.Helper()
			value := vars[name]
			for range len(vars) {
				inner, ok := strings.CutPrefix(value, "var(--")
				if !ok {
					break
				}
				value = vars[strings.TrimSuffix(inner, ")")]
			}
			c, ok := hexColour(value)
			if !ok {
				t.Fatalf("%s: --%s is %q, not a colour", theme, name, value)
			}
			return c
		}
		lowest := map[string]float64{}
		check := func(group, text, back string, fore, behind colour) {
			t.Helper()
			ratio := contrast(fore, behind)
			if ratio < need {
				t.Errorf("%s, %s: %s on %s is %.2f, under %.1f", theme, group, text, back, ratio, need)
			}
			if was, ok := lowest[group]; !ok || ratio < was {
				lowest[group] = ratio
			}
		}
		solidPairs := func(group string, vars map[string]string) {
			t.Helper()
			for _, p := range solid {
				for _, text := range p.texts {
					check(group, text, p.back, get(vars, text), get(vars, p.back))
				}
			}
		}

		solidPairs("solid", env())

		soft := env(`[data-style="soft"]`)
		sheen := get(soft, "sheen").over(get(soft, "key"))
		for _, text := range six {
			check("soft", text, "key under the sheen", get(soft, text), sheen)
		}

		key := env(`[data-style="glass"]`, `[data-style="glass"] :is(.key, .strip, .empty)`, `[data-style="glass"] .key`)
		for _, behind := range []string{"bg", "pool-a", "pool-b"} {
			wall := get(key, behind)
			on := func(surface string, texts ...string) {
				t.Helper()
				for _, text := range texts {
					check("glass", text, surface+" over "+behind, get(key, text), get(key, surface).over(wall))
				}
			}
			// Faint is the text of a well only, so it is not measured on --glass.
			on("key", "text", "dim", "accent", "ok", "bad", "busy") // --glass
			on("well", "faint")                                     // --glass-well
			on("down", "text")                                      // --glass-down
			on(behind, "dim", "bad")                                // the bare wall
			on(behind, "text", "accent")                            // the line of the alerts, on the bare wall
			// The slider's level is --glass-down over the --glass of its key.
			check("glass", "text", "down over key over "+behind,
				get(key, "text"), get(key, "down").over(get(key, "key").over(wall)))
		}

		solidPairs("contrast", env(`[data-style="contrast"]`, `[data-style="contrast"] .key`))
		outlined := env(`[data-style="contrast"]`, `[data-style="contrast"] .key`)
		t.Logf("%s: lowest on solid %.2f, soft %.2f, glass %.2f, contrast %.2f; contrast style: text %.2f, unavailable outline %.2f",
			theme, lowest["solid"], lowest["soft"], lowest["glass"], lowest["contrast"],
			contrast(get(outlined, "text"), get(outlined, "key")), contrast(get(outlined, "faint"), get(outlined, "well")))
	}
}

// Gradients, shadows and blur are only in look.css, colour values only there
// and in tokens.css, and look.css loads nothing. The editor has its own rule,
// 114. Rule 161 holds deck.css, mono.css, frame.css, whose shadows are the
// design's and whose colours are all tokens, light.css, and the tokens of
// sheets.css.
func TestRule53(t *testing.T) {
	const looks, tokens = "extra/look.css", "shared/tokens.css"
	effects := regexp.MustCompile(`(?i)gradient\(|shadow|blur\(|backdrop-filter`)
	blur := regexp.MustCompile(`(?i)blur\(|backdrop-filter`)
	colours := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}([^a-z0-9_-]|$)|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)\(`)
	for _, name := range files(t, ".") {
		if path.Ext(name) != ".css" || name == looks || name == deckSheet || name == "extra/mono.css" || name == frameSheet {
			continue
		}
		src := cssComments.ReplaceAllString(readFile(t, name), "")
		banned := effects
		if strings.HasPrefix(name, "admin/") {
			banned = blur
		}
		if found := banned.FindString(src); found != "" {
			t.Errorf("%s has %q", name, found)
		}
		if found := colours.FindString(src); found != "" && name != tokens && name != editorTheme && name != oldSheet && name != lightSheet {
			t.Errorf("%s has the colour %q", name, found)
		}
	}
	if found := regexp.MustCompile(`(?i)url\(|@import|https?://`).FindString(readFile(t, looks)); found != "" {
		t.Errorf("%s has %q", looks, found)
	}
}

// A look can't hide or fake anything: it sets only custom properties and a few
// of the surface, and never names a part of the approval screen.
func TestRule54(t *testing.T) {
	allowed := []string{
		"color-scheme", "background", "background-image", "box-shadow", "border-top", "border-radius",
		"backdrop-filter", "-webkit-backdrop-filter", "transform",
	}
	approval := regexp.MustCompile(`\.(ap[\w-]*|opt|ln)([^\w-]|$)`)
	rules := cssFile(t, "extra/look.css")
	if len(rules) == 0 {
		t.Fatal("look.css has no rules")
	}
	for _, rule := range rules {
		if found := approval.FindString(rule.selector); found != "" {
			t.Errorf("%s names %q of the approval screen", rule.selector, found)
		}
		for _, decl := range rule.decls {
			if !strings.HasPrefix(decl[0], "--") && !slices.Contains(allowed, decl[0]) {
				t.Errorf("%s sets %s", rule.selector, decl[0])
			}
		}
	}
}

// The slider takes up and down only, so a sideways swipe that starts on it still
// turns the page. What a tap and a swipe do is checked in a browser. The editor
// draws it with widgets.css, the phone with deck.css and tiles.css.
func TestRule67(t *testing.T) {
	for _, sheet := range []struct {
		name, slider string
		sets         bool // whether it is the file that gives the slider its touch-action
	}{
		{"extra/widgets.css", "slider", true},
		{deckSheet, ".slide", true},
		{"extra/tiles.css", ".slide", false},
	} {
		found := 0
		for _, rule := range sheetRules(t, sheet.name) {
			for _, decl := range rule.decls {
				if decl[0] != "touch-action" {
					continue
				}
				if decl[1] == "none" {
					t.Errorf("%s: %s sets touch-action: none", sheet.name, rule.selector)
				}
				if !strings.Contains(rule.selector, sheet.slider) {
					continue
				}
				found++
				if decl[1] != "pan-x" {
					t.Errorf("%s: %s sets touch-action: %s, want pan-x", sheet.name, rule.selector, decl[1])
				}
			}
		}
		if sheet.sets && found == 0 {
			t.Errorf("%s: the slider sets no touch-action", sheet.name)
		}
	}
}

// Alerts send nothing and contact nothing, and use only a session's ID, name,
// slot and status.
func TestRule68(t *testing.T) {
	src := readFile(t, "extra/alerts.js")
	imports := regexp.MustCompile(`(?m)^\s*(?:import|export)\b[^'"\x60;]*['"\x60]([^'"\x60]*)['"\x60]|\bimport\s*\(([^)]*)\)`)
	var from []string
	for _, m := range imports.FindAllStringSubmatch(src, -1) {
		from = append(from, m[1]+m[2])
	}
	if want := []string{"/s/phone/feel.js"}; !slices.Equal(from, want) {
		t.Errorf("alerts.js imports %v, want %v", from, want)
	}
	banned := regexp.MustCompile(`fetch|XMLHttpRequest|sendBeacon|Notification|serviceWorker|/api/|\.(repo|test|note|project)\b`)
	for _, found := range banned.FindAllString(src, -1) {
		t.Errorf("alerts.js has %q", found)
	}
}

// No request opens and no page turns without a touch. Nothing goes to a page by
// itself, and a request is opened only by these lines, each of which runs in a
// tap.
func TestRule166(t *testing.T) {
	opened := regexp.MustCompile(`\bopenApproval\(`)
	var calls []string
	for _, name := range files(t, ".") {
		if path.Ext(name) == ".mp4" {
			continue
		}
		src := readFile(t, name)
		if regexp.MustCompile(`\bgoTo\b`).MatchString(src) {
			t.Errorf("%s names goTo", name)
		}
		if !strings.HasPrefix(name, "phone/") && !strings.HasPrefix(name, "extra/") && !strings.HasPrefix(name, "shared/") {
			continue
		}
		for _, line := range strings.Split(src, "\n") {
			if line = strings.TrimSpace(line); opened.MatchString(line) && !strings.HasPrefix(line, "function openApproval(") {
				calls = append(calls, name+": "+line)
			}
		}
	}
	want := []string{
		// In the tap of the sessions tile, which its onTap calls.
		"extra/tiles.js: if (approval) openApproval(approval.id);",
		// The onTap of a row of the board.
		"extra/tiles.js: if (waiting) openApproval(waiting.id);",
		// In tap(), which a widget's onTap calls.
		"extra/widgets.js: if (approval) openApproval(approval.id);",
		// answer, which is the onTap of the line over a conversation.
		"phone/app.js: answer: () => openApproval(data.approvals.items[0].id),",
		// The onTap of an Approvals key, of a session's tile and of the card.
		"phone/deck.js: case 'claude.approvals': return { onTap: () => items()[0] && openApproval(items()[0].id) };",
		"phone/deck.js: if (waiting) openApproval(waiting.id);",
		"shared/card.js: if (view.kind === 'request') press(next, () => tools.openApproval(view.id));",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("a request is opened by\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	// What makes those lines run in a tap.
	widgets, deck, card := readFile(t, "extra/widgets.js"), readFile(t, "phone/deck.js"), readFile(t, "shared/card.js")
	inOrder(t, "a widget", widgets, "    tap() {\n", "if (approval) openApproval(approval.id);")
	inOrder(t, "a widget's press", widgets, "tap = view.tap;", "{ onTap: () => (runs ? run(false) : tap?.()) };")
	if n := strings.Count(widgets, "tap?.(") + strings.Count(widgets, ".tap("); n != 1 {
		t.Errorf("widgets.js calls tap in %d places, want one, the onTap", n)
	}
	tiles := readFile(t, "extra/tiles.js")
	inOrder(t, "the sessions tile", tiles, "tap: open ? () => {", "if (approval) openApproval(approval.id);")
	inOrder(t, "a tile's press", tiles, "tap = view.tap ?? null;", "{ onTap: () => (runs ? run(false) : tap?.()) };")
	// The other call is the keyboard's, on a tile that is no button.
	inOrder(t, "a tile's keys", tiles, "if (node.localName !== 'button') {", "node.addEventListener('keydown',", "tap();")
	if n := strings.Count(tiles, "tap?.(") + strings.Count(tiles, "tap();") + strings.Count(tiles, ".tap("); n != 2 {
		t.Errorf("tiles.js calls tap in %d places, want the onTap and the key", n)
	}
	inOrder(t, "a row's press", tiles, "attachPress(button, {", "onTap: () => {", "if (waiting) openApproval(waiting.id);")
	inOrder(t, "the conversation", readFile(t, "extra/talk.js"), "button('talk-wait', '', { onTap: answer });")
	inOrder(t, "a session's tile", deck, "onTap: () => {", "if (waiting) openApproval(waiting.id);")
	inOrder(t, "the card's press", card, "const press = (target, onTap, needsLink = true) => {", "attachPress(target, { onTap, enabled });",
		"press(next, () => tools.openApproval(view.id));")
}

// Sound is off until switched on, on that phone. "Go to sessions when needed"
// is gone, and its stored choice with it (D12).
func TestRule70(t *testing.T) {
	const want = `export const choices = {
  buzz: choice('deck.buzz', true),
  sound: choice('deck.sound', false),
  done: choice('deck.done', true),
};
`
	if !strings.Contains(readFile(t, "phone/feel.js"), want) {
		t.Errorf("feel.js does not have these choices:\n%s", want)
	}
	if !strings.Contains(readFile(t, "phone/app.js"), "store.set('deck.visit', null);") {
		t.Error("app.js does not clear the choice that is gone")
	}
}

// Conversation text is shown as text only. The one link of talk.js is its own
// style file, and of an entry only data-kind and data-bad become attributes.
func TestRule77(t *testing.T) {
	const sheet = `'/s/extra/talk.css'`
	src := readFile(t, "extra/talk.js")
	// No other way to a node or an attribute than el and its object.
	other := regexp.MustCompile(`setAttribute|toggleAttribute|\.attributes|dataset|createElement|innerHTML|` +
		`insertAdjacent|Object\.assign|\.(href|src|style|className|id|title|on[a-z]+)\s*=[^=]`)
	for _, found := range other.FindAllString(src, -1) {
		t.Errorf("talk.js has %q", found)
	}
	calls := regexp.MustCompile(`\bel\(`).FindAllString(src, -1)
	objects := regexp.MustCompile(`\bel\([^,()]*,\s*\{([^{}]*)\}`).FindAllStringSubmatch(src, -1)
	if len(calls) == 0 || len(objects) != len(calls) {
		t.Fatalf("%d of %d calls of el have their attributes written out", len(objects), len(calls))
	}
	written := regexp.MustCompile(`^'?([\w-]+)'?:\s*(.+)$`)
	literal := regexp.MustCompile(`^'[^'\\]*'$`)
	for _, object := range objects {
		for _, part := range strings.Split(object[1], ",") {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
			m := written.FindStringSubmatch(part)
			switch {
			case m == nil:
				t.Errorf("talk.js sets an attribute as %q", part)
			case m[1] == "data-kind" || m[1] == "data-bad":
			case !slices.Contains([]string{"class", "role", "rel", "href"}, m[1]) || !literal.MatchString(m[2]):
				t.Errorf("talk.js sets the attribute %s to %s", m[1], m[2])
			case m[1] == "href" && m[2] != sheet:
				t.Errorf("talk.js links to %s", m[2])
			}
		}
	}
	if n := len(regexp.MustCompile(`\bhref\b`).FindAllString(src, -1)); n != 1 {
		t.Errorf("talk.js names href %d times, want once", n)
	}
}

// The phone's part of rule 78: a limit is never shown after its reset, and not
// without its age once it is older than 30 minutes. What shows is checked in a
// browser; here, every file that shows a limit has both conditions.
func TestRule78(t *testing.T) {
	var show []string
	for _, name := range files(t, "extra", "phone", "shared") {
		if path.Ext(name) != ".mp4" && strings.Contains(readFile(t, name), ".used") {
			show = append(show, name)
		}
	}
	if want := []string{"extra/session.js", "extra/tiles.js", "extra/widgets.js"}; !slices.Equal(show, want) {
		t.Fatalf("limits are shown in %v, want %v", show, want)
	}
	for _, name := range show {
		src := readFile(t, name)
		for _, need := range []string{".resetsAt > time", "30 * 60000", "min ago"} {
			if !strings.Contains(src, need) {
				t.Errorf("%s does not have %q", name, need)
			}
		}
	}
	// On a low key the widget's last line, which holds the age, is not cut off. In
	// the phone's tile the lines above it give way.
	has := func(sheet, selector string, decls ...[2]string) {
		t.Helper()
		for _, rule := range cssFile(t, sheet) {
			if rule.selector == selector && !slices.ContainsFunc(decls, func(decl [2]string) bool {
				return !slices.Contains(rule.decls, decl)
			}) {
				return
			}
		}
		t.Errorf("%s does not keep the last line of a usage or script tile in place: %s wants %v", sheet, selector, decls)
	}
	has("extra/widgets.css", `.key:is([data-live="usage"], [data-live="script"]) .facts > small`, [2]string{"position", "absolute"})
	has("extra/tiles.css", ".key .ti-last", [2]string{"flex", "none"})
	has("extra/tiles.css", ".key .ti-mid", [2]string{"min-height", "0"}, [2]string{"overflow", "hidden"})
}

// The worker of the notifications has only its two listeners, keeps nothing and
// asks nothing. Only push.js names it.
func TestRule99(t *testing.T) {
	src := readFile(t, "extra/sw.js")
	var events []string
	for _, m := range regexp.MustCompile(`addEventListener\(\s*'([^']*)'`).FindAllStringSubmatch(src, -1) {
		events = append(events, m[1])
	}
	if want := []string{"push", "notificationclick"}; !slices.Equal(events, want) {
		t.Errorf("sw.js listens to %v, want %v", events, want)
	}
	// No other way to a listener, so that these two are all.
	if n := len(regexp.MustCompile(`\baddEventListener\b`).FindAllString(src, -1)); n != 2 {
		t.Errorf("sw.js names addEventListener %d times, want twice", n)
	}
	if found := regexp.MustCompile(`\bon[a-z]+\s*=[^=]`).FindString(src); found != "" {
		t.Errorf("sw.js has %q", found)
	}
	banned := regexp.MustCompile(`\b(fetch|caches|indexedDB|importScripts|XMLHttpRequest|WebSocket|EventSource|sendBeacon)\b`)
	for _, found := range banned.FindAllString(src, -1) {
		t.Errorf("sw.js has %q", found)
	}
	var names []string
	for _, name := range files(t, ".") {
		if path.Ext(name) != ".mp4" && strings.Contains(readFile(t, name), "/sw.js") {
			names = append(names, name)
		}
	}
	if want := []string{"extra/push.js"}; !slices.Equal(names, want) {
		t.Errorf("/sw.js is named in %v, want %v", names, want)
	}
}

// The pictures of the installed app fit what the manifest says, are opaque, and
// the mark stays in the circle that every shape of icon shows.
func TestRule108(t *testing.T) {
	ground := color.NRGBA{0x14, 0x14, 0x14, 0xFF}
	for _, icon := range []struct{ size, most int }{{192, 1500}, {512, 4500}} {
		name := "extra/icon-" + strconv.Itoa(icon.size) + ".png"
		data := []byte(readFile(t, name))
		if len(data) > icon.most {
			t.Errorf("%s has %d bytes, over %d", name, len(data), icon.most)
		}
		picture, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		bounds := picture.Bounds()
		if bounds.Min.X != 0 || bounds.Min.Y != 0 || bounds.Dx() != icon.size || bounds.Dy() != icon.size {
			t.Fatalf("%s is %v, want %d square", name, bounds, icon.size)
		}
		at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(picture.At(x, y)).(color.NRGBA) }
		last := icon.size - 1
		for _, corner := range [][2]int{{0, 0}, {last, 0}, {0, last}, {last, last}} {
			if got := at(corner[0], corner[1]); got != ground {
				t.Errorf("%s: the corner %v is %v, want #141414", name, corner, got)
			}
		}
		middle, width := float64(icon.size)/2, float64(icon.size)
		clear, marked, far := 0, 0, 0.0
		for y := range icon.size {
			for x := range icon.size {
				got := at(x, y)
				if got.A != 0xFF {
					clear++
				}
				if got != ground {
					marked++
					far = max(far, math.Hypot(float64(x)+0.5-middle, float64(y)+0.5-middle)/width)
				}
			}
		}
		if clear > 0 {
			t.Errorf("%s: %d pixels are not opaque", name, clear)
		}
		if marked == 0 || far > 0.4 {
			t.Errorf("%s: %d pixels of the mark, the farthest %.3f of the width from the middle, over 0.4",
				name, marked, far)
		}
		t.Logf("%s: %d bytes, the mark reaches %.4f", name, len(data), far)
	}
}
