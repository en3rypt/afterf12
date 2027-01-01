package actions

import (
	"testing"

	"deck/internal/model"
	"deck/internal/style"
)

// The layout says what the deck wears: a drawn look by its word, everything
// else as made, with the mark of its file.
func TestLayoutLook(t *testing.T) {
	c := fixture(t)
	build := func() model.Layout { return BuildLayout(c, 1, func(string) string { return "" }) }
	themes := []string{
		model.ThemeTide, model.ThemeMono, model.ThemeGraphite,
		model.ThemeMidnight, model.ThemeMoss, model.ThemePaper,
	}
	// The looks that the phone has no files for, by the mark of their file.
	made := map[string]string{}
	for _, ready := range style.Looks() {
		if !ready.Drawn {
			l, err := style.Resolve(ready.Style)
			if err != nil {
				t.Fatal(err)
			}
			made[ready.ID] = l.ID()
		}
	}
	if len(made) != 3 {
		t.Fatalf("%d looks without files", len(made))
	}
	for _, theme := range themes {
		c.Settings.Look = model.LookSettings{Theme: theme}
		want := model.LookView{Theme: theme}
		if sheet := made[theme]; sheet != "" {
			want = model.LookView{
				Theme: "made", Sheet: sheet, Light: theme == model.ThemePaper, Mark: "plate", Hold: "ring",
			}
		}
		if got := build().Look; got != want {
			t.Errorf("%s: look = %+v, want %+v", theme, got, want)
		}
	}

	// A worn style decides, whatever the theme is.
	mine := style.Looks()[1].Style
	mine.ID, mine.Name, mine.Hue = "st_1", "Night shift", 300
	c.Styles = model.List[model.DeckStyle]{mine}
	want, err := style.Resolve(mine)
	if err != nil {
		t.Fatal(err)
	}
	for _, theme := range themes {
		c.Settings.Look = model.LookSettings{Theme: theme, Wear: "st_1"}
		if got := build().Look; got != (model.LookView{Theme: "made", Sheet: want.ID(), Mark: "plain", Hold: "line"}) {
			t.Errorf("a worn style over %s: %+v", theme, got)
		}
	}

	for _, clock := range []string{"", model.Clock12, model.Clock24} {
		c.Settings.Clock = clock
		if got := build().Clock; got != clock {
			t.Errorf("clock %q in the layout is %q", clock, got)
		}
	}
}
