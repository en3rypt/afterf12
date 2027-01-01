package style

// A style as a file to pass on: a name and the twelve settings, nothing else. It
// is read strictly, so that nothing can travel along with it.

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"deck/internal/brand"
	"deck/internal/model"
)

const (
	fileKind   = brand.ID + "-style"
	fileFormat = 1
	maxFile    = 16 << 10
	fileEnding = ".style.json"
)

// Why a file is refused.
var (
	errNoStyle = errors.New("This isn't a style.")
	errMore    = errors.New("It holds something that is not one of the twelve settings. " +
		"A style is a list of settings and nothing else, so that no file can hide a request or change what a key says.")
	errValue = errors.New("One of its settings has a value that doesn't exist.")
	errNewer = errors.New("It was saved by a newer version of " + brand.Name + ".")
	errLarge = errors.New("This file is too large for a style.")
	errName  = errors.New("Its name can't be used.")
)

// settings are the twelve, in the order of the file.
type settings struct {
	Light    bool   `json:"light"`
	Hue      int    `json:"hue"`
	Tint     int    `json:"tint"`
	Contrast string `json:"contrast"`
	Pools    bool   `json:"pools"`
	Hue2     int    `json:"hue2"`
	Surface  string `json:"surface"`
	Corners  int    `json:"corners"`
	Gap      int    `json:"gap"`
	Weight   int    `json:"weight"`
	Mark     string `json:"mark"`
	Hold     string `json:"hold"`
}

type styleFile struct {
	Kind   string   `json:"kind"`
	Format int      `json:"format"`
	Name   string   `json:"name"`
	Style  settings `json:"style"`
}

// File makes the file of a style, which has neither its ID nor the look it was
// made from. The caller has checked the name and the settings.
func File(s model.DeckStyle) (model.StyleFile, error) {
	text, err := json.MarshalIndent(styleFile{
		Kind: fileKind, Format: fileFormat, Name: s.Name,
		Style: settings{
			Light: s.Light, Hue: s.Hue, Tint: s.Tint, Contrast: s.Contrast, Pools: s.Pools, Hue2: s.Hue2,
			Surface: s.Surface, Corners: s.Corners, Gap: s.Gap, Weight: s.Weight, Mark: s.Mark, Hold: s.Hold,
		},
	}, "", "  ")
	if err != nil {
		return model.StyleFile{}, err
	}
	hidden := model.HasHidden(s.Name)
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune("/\\:\n\t", r) || hidden && model.HasHidden(string(r)) {
			return '-'
		}
		return r
	}, s.Name)
	return model.StyleFile{Name: name + fileEnding, Text: string(text) + "\n"}, nil
}

// Read gives the style of a file, without an ID, and what was not taken as its
// settings have it. The error is written for the page.
func Read(data []byte) (model.DeckStyle, []string, error) {
	var none model.DeckStyle
	if len(data) > maxFile {
		return none, nil, errLarge
	}
	var top, given map[string]json.RawMessage
	var kind string
	if json.Unmarshal(data, &top) != nil || json.Unmarshal(top["kind"], &kind) != nil || kind != fileKind {
		return none, nil, errNoStyle
	}
	// A newer format may hold anything, so it is told apart first.
	switch format, err := strconv.ParseFloat(string(top["format"]), 64); {
	case format > fileFormat:
		return none, nil, errNewer
	case err != nil || format != fileFormat:
		return none, nil, errNoStyle
	}
	for key := range top {
		if !slices.Contains([]string{"kind", "format", "name", "style"}, key) {
			return none, nil, errMore
		}
	}

	// The names are compared as they are written: the decoder alone would also
	// take "Hue" for "hue".
	var s model.DeckStyle
	into := map[string]any{
		"light": &s.Light, "hue": &s.Hue, "tint": &s.Tint, "contrast": &s.Contrast, "pools": &s.Pools, "hue2": &s.Hue2,
		"surface": &s.Surface, "corners": &s.Corners, "gap": &s.Gap, "weight": &s.Weight, "mark": &s.Mark, "hold": &s.Hold,
	}
	if json.Unmarshal(top["style"], &given) != nil {
		return none, nil, errValue
	}
	for key := range given {
		if into[key] == nil {
			return none, nil, errMore
		}
	}
	for key, value := range into {
		raw, there := given[key]
		if !there || string(raw) == "null" || json.Unmarshal(raw, value) != nil {
			return none, nil, errValue
		}
	}

	if json.Unmarshal(top["name"], &s.Name) != nil || strings.TrimSpace(s.Name) == "" ||
		utf8.RuneCountInString(s.Name) > model.MaxStyleName || model.HasHidden(s.Name) || strings.ContainsAny(s.Name, "\n\t") {
		return none, nil, errName
	}
	look, err := Resolve(s) // which refuses what is out of bounds
	if err != nil {
		return none, nil, errValue
	}
	return s, look.Notes, nil
}
