package actions

import (
	"testing"

	"deck/internal/model"
	"deck/internal/style"
)

// The layout says what the deck wears: a drawn look by its two words, everything
// else as made, with the mark of its file.
func TestLayoutLook(t *testing.T) {
	c := fixture(t)
	build := func() model.Layout { return BuildLayout(c, 1, func(string) string { return "" }) }
	sheets := map[string]string{}
	for _, surface := range []string{model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast} {
		for _, theme := range []string{model.ThemeGraphite, model.ThemeMidnight, model.ThemeMoss, model.ThemePaper} {
			c.Settings.Look = model.LookSettings{Style: surface, Theme: theme}
			got := build().Look
			want := model.LookView{Style: surface, Theme: theme}
			if theme != model.ThemeGraphite {
				want = model.LookView{
					Style: surface, Theme: "made", Sheet: got.Sheet,
					Light: theme == model.ThemePaper, Mark: "plate", Hold: "ring",
				}
				sheets[surface+" "+theme] = got.Sheet
			}
			if got != want {
				t.Errorf("look = %+v, want %+v", got, want)
			}
		}
	}
	// Strong outlines of before still give a look of the program solid keys.
	for _, theme := range []string{model.ThemeMidnight, model.ThemeMoss, model.ThemePaper} {
		if sheets["glass "+theme] == sheets["contrast "+theme] || sheets["glass "+theme] != sheets["matte "+theme] {
			t.Errorf("%s: the marks of the files are %v", theme, sheets)
		}
	}

	// A worn style decides, whatever the theme and the words of before say.
	mine := style.Looks()[1].Style
	mine.ID, mine.Name, mine.Hue = "st_1", "Night shift", 300
	c.Styles = model.List[model.DeckStyle]{mine}
	c.Settings.Look = model.LookSettings{Style: model.StyleContrast, Theme: model.ThemeGraphite, Wear: "st_1"}
	want, err := style.Resolve(mine)
	if err != nil {
		t.Fatal(err)
	}
	if got := build().Look; got != (model.LookView{Style: "contrast", Theme: "made", Sheet: want.ID(), Mark: "plain", Hold: "line"}) {
		t.Errorf("a worn style: %+v", got)
	}

	for _, clock := range []string{"", model.Clock12, model.Clock24} {
		c.Settings.Clock = clock
		if got := build().Clock; got != clock {
			t.Errorf("clock %q in the layout is %q", clock, got)
		}
	}
}
