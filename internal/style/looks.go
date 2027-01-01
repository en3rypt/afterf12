package style

import "deck/internal/model"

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
