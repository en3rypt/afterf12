// Package style turns the twelve settings of a style into the colours and
// measures of the deck, and checks that everything can be read. It only
// calculates: no file, no clock, nothing that a person typed in what it gives.
package style

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strconv"

	"deck/internal/model"
)

// Value is one token of the deck and what it is set to.
type Value struct{ Name, Value string } // "--ground", "#050a0c"

// Look is what a deck wears.
type Look struct {
	Values []Value  // in the order of Names
	Solid  []Value  // for a phone that asks for less transparency or more contrast
	Light  bool     // dark text on a light ground
	Mark   string   // model.Mark*
	Hold   string   // model.Signal*
	Notes  []string // what was changed from the settings, at most two sentences
	Swatch [2]string
}

// Every name that a made style sets, so that nothing of Tide is left over.
var names = []string{
	"--ground", "--wall", "--solid", "--ink", "--ink-2", "--ink-3", "--raised-bg", "--raised-sh",
	"--sunk-bg", "--sunk-sh", "--down-bg", "--down-sh", "--off-bg", "--off-sh", "--fill-bg", "--fill",
	"--lit", "--lit-sh", "--ok", "--busy", "--bad", "--need-ink", "--busy-ink", "--bad-ink",
	"--w", "--corner", "--space", "--w-name",
}

// Names are the tokens of a look, in their order.
func Names() []string { return slices.Clone(names) }

const (
	textAim   = 4.6  // what every text has at least
	markAim   = 3.1  // what the red of a failure is moved to
	markLeast = 3.0  // what every mark has at least, and a text on a held key
	moved     = 0.03 // a lightness that moved further than this is told
	warmMost  = 0.045
)

var (
	errSetting = errors.New("A setting of the style has a value that doesn't exist")
	errRead    = errors.New("The style can't be drawn, because something in it couldn't be read")
)

// The colours of the keys as drawings without a plate: on a dark ground those of
// extra/mono.css, on a light one the darker colour of the plate.
var (
	darkMarks = []colour{
		{143, 180, 255}, {124, 200, 245}, {176, 164, 255}, {105, 210, 196}, {255, 154, 193}, {194, 198, 206},
	}
	lightMarks = []colour{
		{33, 87, 214}, {15, 107, 176}, {84, 64, 207}, {12, 111, 104}, {184, 45, 107}, {86, 91, 101},
	}
)

// Orange as a word or a ring: the first of three that can be read.
var (
	darkNeed  = []colour{{255, 138, 31}, {255, 165, 82}, {255, 190, 130}}
	lightNeed = []colour{{168, 67, 0}, {154, 61, 0}, {138, 54, 0}}
)

// Problem is the first setting of a style that has a value that doesn't exist,
// by its name in a file, or "".
func Problem(s model.DeckStyle) string {
	hue := func(h int) bool { return h >= 0 && h <= model.MaxHue }
	for _, setting := range []struct {
		name string
		ok   bool
	}{
		{"hue", hue(s.Hue)},
		{"tint", s.Tint >= 0 && s.Tint <= model.MaxTint},
		{"contrast", slices.Contains([]string{model.ContrastGentle, model.ContrastNormal, model.ContrastStrong}, s.Contrast)},
		{"hue2", hue(s.Hue2)},
		{"surface", slices.Contains([]string{model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast}, s.Surface)},
		{"corners", s.Corners >= 0 && s.Corners <= model.MaxCorners},
		{"gap", s.Gap >= model.MinGap && s.Gap <= model.MaxGap},
		{"weight", slices.Contains([]int{model.WeightMedium, model.WeightSemibold, model.WeightBold}, s.Weight)},
		{"mark", slices.Contains([]string{model.MarkPlain, model.MarkPlate}, s.Mark)},
		{"hold", slices.Contains([]string{model.SignalRing, model.SignalLine, model.SignalKey}, s.Hold) &&
			// A ring goes round a plate.
			!(s.Mark == model.MarkPlain && s.Hold == model.SignalRing)},
	} {
		if !setting.ok {
			return setting.name
		}
	}
	return ""
}

// A palette is every colour that a style gives, before it is written.
type palette struct {
	ground, key, sunk, down, top colour // top: the upper edge of a soft key
	pa, pb, pc                   colour // the pools of the ground

	ink, ink2, ink3       colour
	ok, busy, bad         colour
	busyInk, badInk, lit  colour
	need                  colour
	solidInk2, solidInk3  colour
	dimMoved, accentMoved bool
	pale, unreadable      bool
}

// Surfaces are the colours that can lie behind a text or a mark.
type surfaces struct{ walls, raised, sunk, down, off, fill, held, heldDown []colour }

func (f surfaces) flat() []colour  { return slices.Concat(f.walls, f.raised, f.sunk) }
func (f surfaces) every() []colour { return slices.Concat(f.walls, f.raised, f.sunk, f.down, f.off) }

// surfaces lays the parts of a look over each other as the browser does. Solid
// is the form with no pools and no clear keys.
func (p *palette) surfaces(s model.DeckStyle, solid bool) surfaces {
	glass := s.Surface == model.StyleGlass && !solid
	f := surfaces{walls: []colour{p.ground}}
	if s.Pools && !solid {
		f.walls = append(f.walls, p.pa, p.pb, p.pc)
	}
	switch {
	case glass:
		hi, lo, base := 0.085, 0.035, 0.45
		if s.Light {
			hi, lo, base = 0.80, 0.50, 0.35
		}
		for _, b := range f.walls {
			for _, a := range []float64{hi, lo} {
				f.raised = append(f.raised, over(white, a, over(p.key, base, b)))
			}
		}
	case s.Surface == model.StyleSoft && !solid:
		f.raised = []colour{p.key, p.top}
	default:
		f.raised = []colour{p.key}
	}
	// A clear key under a finger stays clear in the solid form too.
	if s.Surface == model.StyleGlass {
		ink, base, strengths := white, p.ground, []float64{0.06, 0.03}
		if s.Light {
			base, strengths = p.key, []float64{0.30, 0.20}
		}
		for _, b := range f.walls {
			for _, a := range strengths {
				f.down = append(f.down, over(ink, a, over(base, 0.58, b)))
			}
		}
	} else {
		f.down = []colour{p.down}
	}
	w, sink, off, fill, held := white, []float64{0.50, 0.36}, []float64{0.035, 0.015}, []float64{0.18, 0.12}, 0.14
	if s.Light {
		w, sink, off, fill, held = black, []float64{0.07, 0.04}, []float64{0.05, 0.03}, []float64{0.14, 0.10}, 0.10
	}
	switch {
	case glass:
		for _, b := range f.walls {
			for _, a := range sink {
				f.sunk = append(f.sunk, over(black, a, b))
			}
		}
	case solid:
		f.sunk = []colour{p.ground}
	default:
		f.sunk = []colour{p.sunk}
	}
	for _, b := range f.walls {
		for _, a := range off {
			f.off = append(f.off, over(w, a, b))
		}
	}
	for _, r := range f.raised {
		for _, a := range fill {
			f.fill = append(f.fill, over(w, a, r))
		}
		f.held = append(f.held, over(w, held, r))
	}
	// A key under the finger that holds it has sunk, and the fill lies on that.
	for _, d := range f.down {
		f.heldDown = append(f.heldDown, over(w, held, d))
	}
	return f
}

// settle starts a text at one lightness and moves it away from the ground in
// steps until it has need to 1 on all of backs. It gives how far it went.
func (p *palette) settle(light bool, L, C float64, hue int, backs []colour, need float64) (colour, float64) {
	step := 0.005
	if light {
		step = -step
	}
	start := L
	for {
		c := oklch(L, C, float64(hue))
		low := least(c, backs)
		if low >= need || L+step < 0 || L+step > 1 {
			if low < need {
				p.unreadable = true
			}
			return c, math.Abs(L - start)
		}
		L += step
	}
}

// work is the arithmetic. The style is within its bounds.
func work(s model.DeckStyle) *palette {
	p := &palette{}
	t := float64(s.Tint) / 100
	contrast := slices.Index([]string{model.ContrastGentle, model.ContrastNormal, model.ContrastStrong}, s.Contrast)
	// chroma keeps a warm hue pale.
	chroma := func(h int, C float64) float64 {
		if !warm(h) || C <= warmMost {
			return C
		}
		if warmMost <= C*2/3 {
			p.pale = true
		}
		return warmMost
	}
	tone := func(L, most float64) colour { return oklch(L, chroma(s.Hue, most*t), float64(s.Hue)) }
	pool := func(L, C float64, h int) colour { return oklch(L, chroma(h, C), float64(h)) }

	var ground, key, sunk, top, down, groundC, keyC, sunkC float64
	third := (s.Hue + 40) % 360
	if s.Light {
		ground, key = [3]float64{0.945, 0.93, 0.92}[contrast], [3]float64{0.985, 0.985, 1}[contrast]
		groundC, keyC, sunk, sunkC = 0.03, 0.012, ground-0.03, 0.035
		top, down = min(key+0.01, 1), key-0.07
	} else {
		ground, key = [3]float64{0.17, 0.12, 0}[contrast], [3]float64{0.265, 0.245, 0.22}[contrast]
		groundC, keyC, sunkC = 0.05, 0.09, 0.05
		if contrast < 2 {
			sunk = ground + 0.03
		}
		top, down = key+0.035, max(key-0.05, ground)
	}
	p.ground = tone(ground, groundC)
	p.down = tone(down, keyC)
	if s.Surface == model.StyleContrast {
		p.key, p.sunk = p.ground, p.ground
		shift := 0.08
		if s.Light {
			// No deeper: the mark of a failure would be lost on a held key.
			shift = -0.03
		}
		p.down = tone(ground+shift, keyC)
	} else {
		p.key = tone(key, keyC)
		p.sunk = tone(sunk, sunkC)
		if s.Surface == model.StyleSoft {
			p.top = tone(top, keyC)
		}
	}
	// Pools that are not shown say nothing about the tint.
	if s.Pools {
		if s.Light {
			p.pa = pool(0.88, 0.06*t, s.Hue)
			p.pb = pool(0.89, 0.05*max(t, 0.3), s.Hue2)
			p.pc = pool(0.90, 0.04*t, third)
		} else {
			p.pa = pool(0.29, 0.09*t, s.Hue)
			p.pb = pool(0.30, 0.08*max(t, 0.3), s.Hue2)
			p.pc = pool(0.26, 0.08*t, third)
		}
	}

	f := p.surfaces(s, false)
	flat, every := f.flat(), f.every()
	// pick starts a text of a dark style or of a light one.
	pick := func(dark, light float64) float64 {
		if s.Light {
			return light
		}
		return dark
	}
	inkBacks := slices.Concat(every, f.fill, f.held)
	var inkFar, far float64
	p.ink, inkFar = p.settle(s.Light, pick(0.965, 0.22), 0.012*t, s.Hue, inkBacks, textAim)
	// With strong outlines there is one text colour for names and states.
	p.ink2, far = p.ink, inkFar
	if s.Surface != model.StyleContrast {
		p.ink2, far = p.settle(s.Light, pick(0.80, 0.43), 0.03*t, s.Hue, slices.Concat(every, f.held), textAim)
	}
	p.dimMoved = far > moved
	p.ink3, far = p.settle(s.Light, pick(0.72, 0.50), 0.03*t, s.Hue, every, textAim)
	p.dimMoved = p.dimMoved || far > moved

	accent := func(c colour, far float64) colour {
		p.accentMoved = p.accentMoved || far > moved
		return c
	}
	if s.Light {
		p.ok = accent(p.settle(true, 0.466, 0.11, 154, flat, textAim))
		p.busy = accent(p.settle(true, 0.46, 0.14, 254, flat, textAim))
		p.bad, _ = p.settle(true, 0.55, 0.19, 29, flat, markAim)
		p.badInk = accent(p.settle(true, 0.50, 0.178, 29, every, textAim))
		p.lit = accent(p.settle(true, 0.47, 0.12, 125, every, textAim))
		p.busyInk, _ = p.settle(true, 0.46, 0.14, 254, every, textAim)
	} else {
		p.ok = accent(p.settle(false, 0.75, 0.16, 155, flat, textAim))
		p.busy = accent(p.settle(false, 0.75, 0.13, 254, flat, textAim))
		p.bad, _ = p.settle(false, 0.70, 0.19, 27, flat, markAim)
		p.badInk = accent(p.settle(false, 0.77, 0.13, 25, every, textAim))
		p.lit = colour{202, 250, 71}
		p.unreadable = p.unreadable || least(p.lit, every) < textAim
		p.busyInk, _ = p.settle(false, 0.75, 0.13, 254, every, textAim)
	}

	need, marks := darkNeed, darkMarks
	if s.Light {
		need, marks = lightNeed, lightMarks
	}
	at := slices.IndexFunc(need, func(c colour) bool { return least(c, flat) >= textAim })
	if at < 0 {
		p.unreadable, at = true, len(need)-1
	}
	p.need = need[at]
	for _, m := range marks {
		if least(m, f.raised) < markLeast || least(m, f.down) < markLeast {
			p.unreadable = true
		}
	}

	solid := p.surfaces(s, true)
	// With strong outlines --ink-2 is --ink, and no dimmer for a phone that asks
	// for more contrast.
	p.solidInk2 = p.ink
	if s.Surface != model.StyleContrast {
		p.solidInk2, _ = p.settle(s.Light, pick(0.86, 0.36), 0.03*t, s.Hue, slices.Concat(solid.every(), solid.held), textAim)
	}
	p.solidInk3, _ = p.settle(s.Light, pick(0.80, 0.42), 0.03*t, s.Hue, solid.every(), textAim)
	// The other texts are the same in the solid form, on its grounds.
	if least(p.ink, slices.Concat(solid.every(), solid.fill, solid.held)) < textAim ||
		min(least(p.ok, solid.flat()), least(p.busy, solid.flat()), least(p.need, solid.flat())) < textAim ||
		min(least(p.badInk, solid.every()), least(p.busyInk, solid.every()), least(p.lit, solid.every())) < textAim ||
		least(p.bad, solid.flat()) < markLeast {
		p.unreadable = true
	}
	// A held key has sunk, and a hold may fill it: what stands on it keeps 3 to 1,
	// in both forms.
	for _, held := range []struct {
		on         surfaces
		ink2, ink3 colour
	}{{f, p.ink2, p.ink3}, {solid, p.solidInk2, p.solidInk3}} {
		backs := slices.Concat(held.on.down, held.on.heldDown)
		on := slices.Concat([]colour{p.ink, held.ink2, held.ink3, p.ok, p.busy, p.need, p.busyInk, p.badInk, p.lit, p.bad}, marks)
		if slices.ContainsFunc(on, func(c colour) bool { return least(c, backs) < markLeast }) {
			p.unreadable = true
		}
	}
	return p
}

// alpha writes a colour with a strength, as ".085".
func alpha(c string, a float64) string {
	return "rgb(" + c + " / " + strconv.FormatFloat(a, 'f', -1, 64)[1:] + ")"
}

func channels(c colour) string {
	return strconv.Itoa(c.channel(0)) + " " + strconv.Itoa(c.channel(1)) + " " + strconv.Itoa(c.channel(2))
}

func gradient(top, foot string) string { return "linear-gradient(180deg," + top + "," + foot + ")" }

// write gives the palette its names.
func (p *palette) write(s model.DeckStyle) Look {
	const whites, blacks = "255 255 255", "0 0 0"
	w := whites
	if s.Light {
		w = blacks
	}
	// at picks the strength of a dark style or of a light one.
	at := func(dark, light float64) float64 {
		if s.Light {
			return light
		}
		return dark
	}
	thin := func(a float64) string { return alpha(w, a) }

	wall := "var(--ground)"
	if s.Pools {
		wall = "radial-gradient(66% 84% at 74% 110%," + p.pb.hex() + ",transparent 66%)," +
			"radial-gradient(72% 96% at 0% 0%," + p.pa.hex() + ",transparent 64%)," +
			"radial-gradient(46% 62% at 100% 0%," + p.pc.hex() + ",transparent 70%)," + wall
	}

	raised, sunk, down := p.key.hex(), p.sunk.hex(), p.down.hex()
	var raisedSh string
	sunkSh := "inset 0 0 0 1px " + thin(0.11)
	switch s.Surface {
	case model.StyleMatte:
		raisedSh = "inset 0 1px 0 " + alpha(whites, 0.08)
		if s.Light {
			raisedSh = "inset 0 0 0 1px " + alpha(blacks, 0.07) + ",0 1px 2px " + alpha(blacks, 0.1)
		}
	case model.StyleSoft:
		raised = gradient(p.top.hex(), p.key.hex())
		raisedSh = "inset 0 1px 0 " + alpha(whites, 0.14) + ",0 1px 3px " + alpha(blacks, 0.5)
		if s.Light {
			raisedSh = "inset 0 1px 0 #ffffff,0 1px 3px " + alpha(blacks, 0.22)
		}
	case model.StyleGlass:
		raised = gradient(alpha(whites, at(0.085, 0.8)), alpha(whites, at(0.035, 0.5))) +
			"," + alpha(channels(p.key), at(0.45, 0.35))
		raisedSh = "inset 0 1px 0 " + alpha(whites, 0.17) + ",inset 0 0 0 1px " + alpha(whites, 0.055) +
			",0 10px 18px -12px " + alpha(blacks, 0.9) + ",0 1px 2px " + alpha(blacks, 0.4)
		if s.Light {
			raisedSh = "inset 0 0 0 1px " + alpha(whites, 0.7) + ",0 1px 3px " + alpha(blacks, 0.15)
		}
		sunk = gradient(alpha(blacks, at(0.5, 0.07)), alpha(blacks, at(0.36, 0.04)))
		base := p.ground
		if s.Light {
			base = p.key
		}
		down = gradient(alpha(whites, at(0.06, 0.3)), alpha(whites, at(0.03, 0.2))) + "," + alpha(channels(base), 0.58)
	case model.StyleContrast:
		raisedSh = "inset 0 0 0 1.5px " + thin(0.5)
		sunkSh = "inset 0 0 0 1px " + thin(0.24)
	}

	values := []string{
		p.ground.hex(), wall, p.key.hex(), p.ink.hex(), p.ink2.hex(), p.ink3.hex(), raised, raisedSh,
		sunk, sunkSh, down, "inset 0 2px 5px " + alpha(blacks, at(0.35, 0.18)),
		gradient(thin(at(0.035, 0.05)), thin(at(0.015, 0.03))), "inset 0 0 0 1px " + thin(at(0.05, 0.1)),
		gradient(thin(at(0.18, 0.14)), thin(at(0.12, 0.1))), thin(at(0.14, 0.1)),
		p.lit.hex(), "inset 0 0 0 1.5px var(--lit)", p.ok.hex(), p.busy.hex(), p.bad.hex(), p.need.hex(), p.busyInk.hex(), p.badInk.hex(),
		w, strconv.Itoa(s.Corners) + "px", strconv.Itoa(s.Gap) + "px", strconv.Itoa(s.Weight),
	}
	l := Look{Light: s.Light, Mark: s.Mark, Hold: s.Hold, Notes: p.notes(s.Light)}
	for i, name := range names {
		l.Values = append(l.Values, Value{name, values[i]})
	}
	l.Solid = []Value{
		{"--wall", "var(--ground)"},
		{"--raised-bg", p.key.hex()},
		{"--raised-sh", "inset 0 0 0 1px " + thin(0.34)},
		{"--sunk-bg", p.ground.hex()},
		{"--sunk-sh", "inset 0 0 0 1px " + thin(0.24)},
		{"--ink-2", p.solidInk2.hex()},
		{"--ink-3", p.solidInk3.hex()},
	}
	l.Swatch = [2]string{p.ground.hex(), p.key.hex()}
	if s.Pools {
		l.Swatch = [2]string{p.pa.hex(), p.pb.hex()}
	}
	return l
}

// notes says what was not taken as it stood.
func (p *palette) notes(light bool) []string {
	way := "lighter"
	if light {
		way = "darker"
	}
	var out []string
	if p.dimMoved {
		out = append(out, "Dim text was made "+way+" so that it stays readable: 4.6 to 1.")
	}
	if p.accentMoved {
		out = append(out, "The colours of done, working and failed were made "+way+" so that they stay readable: 4.6 to 1.")
	}
	if p.pale {
		out = append(out, "The tint was kept pale, so that nothing looks like orange.")
	}
	return out[:min(len(out), 2)]
}

// Resolve works out the look of a style. It gives an error if a setting is out
// of its bounds or something could not be read.
func Resolve(s model.DeckStyle) (Look, error) {
	if Problem(s) != "" {
		return Look{}, errSetting
	}
	p := work(s)
	if p.unreadable {
		return Look{}, errRead
	}
	l := p.write(s)
	if swatch, ok := drawnSwatch(s); ok {
		l.Swatch = swatch
	}
	return l, nil
}

// Preview is what the editor is told of a style that it shows before it is
// saved.
func Preview(s model.DeckStyle) (model.StylePreview, error) {
	l, err := Resolve(s)
	if err != nil {
		return model.StylePreview{}, err
	}
	values := make(map[string]string, len(l.Values))
	for _, v := range l.Values {
		values[v.Name] = v.Value
	}
	return model.StylePreview{
		Values: values, Light: l.Light, Mark: l.Mark, Hold: l.Hold, Swatch: l.Swatch, Notes: l.Notes,
	}, nil
}

// Sheet is the file that a phone gets: the look, and its solid form. Nothing in
// it was typed by a person.
func (l Look) Sheet() []byte {
	const selector = `.dk[data-look="made"]{`
	var b bytes.Buffer
	list := func(values []Value) {
		for i, v := range values {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteString(v.Name)
			b.WriteByte(':')
			b.WriteString(v.Value)
		}
	}
	scheme := "dark"
	if l.Light {
		scheme = "light"
	}
	b.WriteString(selector + "color-scheme:" + scheme + ";")
	list(l.Values)
	b.WriteString("}\n@media (prefers-reduced-transparency:reduce),(prefers-contrast:more){" + selector)
	list(l.Solid)
	b.WriteString("}}\n")
	return b.Bytes()
}

// ID marks one Sheet, so that a phone knows when to load it again.
func (l Look) ID() string {
	sum := sha256.Sum256(l.Sheet())
	return hex.EncodeToString(sum[:8])
}
