package style

import (
	"slices"

	"deck/internal/model"
)

// Ready is a look of the program. Drawn says that the phone has it in its own
// files. Style is what a style made from it starts with.
type Ready struct {
	ID, Name string
	Drawn    bool
	Style    model.DeckStyle
}

// Looks are the looks of the program, in the order they are offered.
func Looks() []Ready {
	// A look starts from: dark, no pools, glass and a ring on a plate.
	look := func(hue, tint, hue2 int, change func(*model.DeckStyle)) model.DeckStyle {
		s := model.DeckStyle{
			Hue: hue, Tint: tint, Contrast: model.ContrastNormal, Hue2: hue2, Surface: model.StyleGlass,
			Corners: 14, Gap: 8, Weight: model.WeightSemibold, Mark: model.MarkPlate, Hold: model.SignalRing,
		}
		change(&s)
		return s
	}
	pools := func(s *model.DeckStyle) { s.Pools = true }
	return []Ready{
		{model.ThemeTide, "Tide", true, look(205, 70, 124, pools)},
		{model.ThemeMono, "Mono", true, look(205, 0, 124, func(s *model.DeckStyle) {
			s.Contrast, s.Surface, s.Weight = model.ContrastStrong, model.StyleMatte, model.WeightMedium
			s.Mark, s.Hold = model.MarkPlain, model.SignalLine
		})},
		{model.ThemeGraphite, "Graphite", true, look(205, 0, 124, pools)},
		{model.ThemeMidnight, "Midnight", false, look(264, 45, 300, func(s *model.DeckStyle) { s.Surface = model.StyleMatte })},
		{model.ThemeMoss, "Moss", false, look(155, 35, 110, func(s *model.DeckStyle) { s.Surface = model.StyleSoft })},
		{model.ThemePaper, "Paper", false, look(90, 30, 205, func(s *model.DeckStyle) {
			s.Light, s.Surface = true, model.StyleSoft
		})},
	}
}

// Swatch is the small picture of a look of the program. The ground and the keys
// of a worked-out look are nearly alike, so its second colour is that of what is
// lit.
func (r Ready) Swatch() [2]string {
	if r.Drawn {
		return drawnSwatches[r.ID]
	}
	p := work(r.Style)
	return [2]string{p.ground.hex(), p.lit.hex()}
}

// Catalogue is what the editor offers: the looks and how many styles there can
// be.
func Catalogue() model.StyleLooks {
	out := model.StyleLooks{Max: model.MaxStyles}
	for _, r := range Looks() {
		out.Looks = append(out.Looks, model.StyleLook{ID: r.ID, Name: r.Name, Drawn: r.Drawn, Swatch: r.Swatch(), Style: r.Style})
	}
	return out
}

// Made gives the settings of what a configuration wears, if they have to be
// worked out: the worn style, or a look of the program that the phone has no
// files for. With "Strong outlines" of before, such a look gets the surface
// Contrast. It is false for the drawn looks.
func Made(c model.Config) (model.DeckStyle, bool) {
	look := c.Settings.Look
	if i := slices.IndexFunc(c.Styles, func(s model.DeckStyle) bool { return s.ID == look.Wear }); look.Wear != "" && i >= 0 {
		return c.Styles[i], true
	}
	for _, r := range Looks() {
		if r.ID != look.Theme || r.Drawn {
			continue
		}
		s := r.Style
		if look.Style == model.StyleContrast {
			s.Surface = model.StyleContrast
		}
		return s, true
	}
	return model.DeckStyle{}, false
}

// Draw works out what is worn. A test puts one that fails in its place.
var Draw = Resolve

// Worn is the look that Made names. It is false for a drawn look, and for one
// that can't be drawn: the deck then wears Tide, and nothing is lost.
func Worn(c model.Config) (Look, bool) {
	s, made := Made(c)
	if !made {
		return Look{}, false
	}
	l, err := Draw(s)
	return l, err == nil
}

// The small pictures of the drawn looks, as their design has them: their own
// files draw them, and the settings of a copy only come close.
var drawnSwatches = map[string][2]string{
	model.ThemeTide:     {"#0e5e66", "#cafa47"},
	model.ThemeMono:     {"#000000", "#2a2a2e"},
	model.ThemeGraphite: {"#1c1c1f", "#6b6b70"},
}

// drawnSwatch gives the picture of a drawn look to a style that has its twelve
// settings.
func drawnSwatch(s model.DeckStyle) ([2]string, bool) {
	s.ID, s.Name, s.From = "", "", ""
	for _, r := range Looks() {
		if r.Drawn && r.Style == s {
			return drawnSwatches[r.ID], true
		}
	}
	return [2]string{}, false
}
