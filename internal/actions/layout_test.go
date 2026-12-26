package actions

import (
	"testing"

	"deck/internal/model"
)

// The layout carries each of the 16 looks as the settings have it.
func TestLayoutLook(t *testing.T) {
	c := fixture(t)
	for _, style := range []string{model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast} {
		for _, theme := range []string{model.ThemeGraphite, model.ThemeMidnight, model.ThemeMoss, model.ThemePaper} {
			look := model.LookSettings{Style: style, Theme: theme}
			c.Settings.Look = look
			if got := BuildLayout(c, 1, func(string) string { return "" }).Look; got != look {
				t.Errorf("look = %+v, want %+v", got, look)
			}
		}
	}
}
