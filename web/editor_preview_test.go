package web

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
)

// The editor's copy of the places has the numbers of the model. The scene
// places holds its upright() to internal/model/testdata/places.json.
func TestPlacesCopy(t *testing.T) {
	script := readFile(t, "admin/places.js")
	wide := make([]model.Size, 7)
	for i := range wide {
		wide[i] = model.Size{W: 2, H: 1}
	}
	_, most := model.Upright(wide)
	free := 0
	for cell := range model.Columns * model.Rows {
		if !model.CardCovers(model.Columns, cell) {
			free++
		}
	}
	for name, want := range map[string]int{
		"COLUMNS": model.Columns, "ROWS": model.Rows, "FREE": free,
		"UPRIGHT_COLUMNS": model.UprightColumns, "UPRIGHT_ROWS": model.UprightRows, "UPRIGHT_MOST": most,
	} {
		m := regexp.MustCompile(`\bconst ` + name + ` = (\d+);`).FindStringSubmatch(script)
		if m == nil || m[1] != strconv.Itoa(want) {
			t.Errorf("places.js: %s is %v, want %d", name, m, want)
		}
	}
	// As model.CardCovers, and the sizes of the model are one or two each way.
	for _, want := range []string{
		"export const covered = (columns, cell) => cell % columns < 2 && Math.floor(cell / columns) < 2;",
		"const rank = ({ w, h }) => 2 * (" + strconv.Itoa(model.MaxSpan) + " - h) + (" + strconv.Itoa(model.MaxSpan) + " - w);",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("places.js does not have %q", want)
		}
	}
}

// The editor draws the deck's own keys, whose rules name .key, .grid, .chip,
// .state and .dk. No rule of the editor takes hold of one by these names alone:
// a class of a view comes first.
func TestEditorOwnNames(t *testing.T) {
	deck := regexp.MustCompile(`\.(key|grid|chip|state|dk)([^\w-]|$)`)
	class := regexp.MustCompile(`\.[a-zA-Z]`)
	for _, name := range files(t, "admin") {
		if !strings.HasSuffix(name, ".css") {
			continue
		}
		for _, rule := range cssFile(t, name) {
			for _, selector := range selectors(rule.selector) {
				at := deck.FindStringIndex(selector)
				if at != nil && !class.MatchString(selector[:at[0]]) {
					t.Errorf("%s: %s begins at a part of the deck", name, selector)
				}
			}
		}
	}
}

// The editor can't load phone/app.css, so preview.css says the same of the rail,
// the line of status and the three forms. Where a rule of the one is a rule of
// the other, they say the same.
func TestPreviewAsThePhone(t *testing.T) {
	collect := func(name string, as func(string) []string) map[string]map[string]string {
		out := map[string]map[string]string{}
		for _, rule := range cssFile(t, name) {
			if rule.at != "" {
				continue
			}
			for _, selector := range selectors(rule.selector) {
				for _, key := range as(selector) {
					if out[key] == nil {
						out[key] = map[string]string{}
					}
					for _, decl := range rule.decls {
						out[key][decl[0]] = decl[1]
					}
				}
			}
		}
		return out
	}
	const both, one = `[data-form="wide"], [data-form="tall"]`, `[data-form="wide"]`
	phone := collect("phone/app.css", func(s string) []string {
		if strings.Contains(s, both) {
			return []string{strings.Replace(s, both, one, 1)}
		}
		return []string{s}
	})
	names := strings.NewReplacer(".pv-deck", ".deck", ".pv-main", ".deck main", ".pv-page", ".pager")
	preview := collect("admin/preview.css", func(s string) []string {
		rest, ours := strings.CutPrefix(s, ":where(.device) ")
		if !ours {
			return nil
		}
		// ".dk .pv-main" is ".dk .deck main", and ".pv-main" alone ".deck main".
		return []string{names.Replace(rest)}
	})
	// The pages of the phone lie side by side and swipe; here there is one.
	only := map[string]bool{"overflow": true, "overscroll-behavior": true, "display": true, "scroll-snap-type": true, "touch-action": true}
	compared := 0
	for selector, here := range preview {
		there, shared := phone[selector]
		if !shared {
			continue
		}
		compared++
		for property, value := range here {
			if selector == ".pager" && only[property] {
				continue
			}
			if there[property] != value {
				t.Errorf("%s: preview.css has %s: %s, app.css %q", selector, property, value, there[property])
			}
		}
		for property, value := range there {
			if selector == ".pager" && only[property] {
				continue
			}
			if _, has := here[property]; !has {
				t.Errorf("%s: preview.css lacks %s: %s", selector, property, value)
			}
		}
	}
	if compared < 40 {
		t.Errorf("only %d rules of preview.css are rules of app.css", compared)
	}
}
