package style

// This checker does not use the arithmetic of the package. It reads the names and
// values that a look gives, as a browser would, lays them over each other and
// measures what stands on them.

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"deck/internal/model"
)

// A paint is a colour with its strength, as a sheet writes it.
type paint struct{ r, g, b, a float64 }

func (c paint) on(b paint) paint {
	return paint{c.r*c.a + b.r*(1-c.a), c.g*c.a + b.g*(1-c.a), c.b*c.a + b.b*(1-c.a), 1}
}

func lightOf(v float64) float64 {
	v /= 255
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// measure is the contrast of two opaque colours, as a screen draws them: in
// whole values.
func measure(a, b paint) float64 {
	lum := func(c paint) float64 {
		return 0.2126*lightOf(math.Round(c.r)) + 0.7152*lightOf(math.Round(c.g)) + 0.0722*lightOf(math.Round(c.b))
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

var paintPattern = regexp.MustCompile(`#[0-9a-f]{6}|rgb\([^()]*\)`)

func readPaint(s string) (paint, error) {
	if strings.HasPrefix(s, "#") && len(s) == 7 {
		n, err := strconv.ParseUint(s[1:], 16, 32)
		return paint{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255), 1}, err
	}
	var c paint
	if strings.Contains(s, "/") {
		_, err := fmt.Sscanf(s, "rgb(%g %g %g / %g)", &c.r, &c.g, &c.b, &c.a)
		return c, err
	}
	c.a = 1
	_, err := fmt.Sscanf(s, "rgb(%g %g %g)", &c.r, &c.g, &c.b)
	return c, err
}

// layersOf gives the colours of each layer of a background, the top one first.
func layersOf(value string) ([][]paint, error) {
	var parts []string
	depth, from := 0, 0
	for i, r := range value {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, value[from:i])
				from = i + 1
			}
		}
	}
	var out [][]paint
	for _, part := range append(parts, value[from:]) {
		var stops []paint
		for _, found := range paintPattern.FindAllString(part, -1) {
			c, err := readPaint(found)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", found, err)
			}
			stops = append(stops, c)
		}
		if len(stops) == 0 {
			return nil, fmt.Errorf("a layer without a colour: %q", part)
		}
		out = append(out, stops)
	}
	return out, nil
}

// oklchOf gives the lightness, chroma and hue of a colour.
func oklchOf(c paint) (float64, float64, float64) {
	r, g, b := lightOf(math.Round(c.r)), lightOf(math.Round(c.g)), lightOf(math.Round(c.b))
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	a := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	bb := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s
	hue := math.Atan2(bb, a) * 180 / math.Pi
	if hue < 0 {
		hue += 360
	}
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s, math.Hypot(a, bb), hue
}

// keyColours are the six colours of a key as a drawing without a plate, read
// from the pages: the tints of mono.css in the dark, the foot of the plate in
// the light.
var keyColours = sync.OnceValues(func() (out [2][]paint, err error) {
	for i, from := range []struct {
		file    string
		pattern *regexp.Regexp
	}{
		{"../../web/extra/mono.css", regexp.MustCompile(`\.dk\[data-mark="plain"\] \[data-c="[a-z]+"\]\s*\{ --tint: (#[0-9a-f]{6}); \}`)},
		{"../../web/shared/deck.css", regexp.MustCompile(`(?m)^\[data-c="[a-z]+"\]\s*\{ --c1: #[0-9a-f]{6}; --c2: (#[0-9a-f]{6}); \}`)},
	} {
		src, err := os.ReadFile(from.file)
		if err != nil {
			return out, err
		}
		for _, m := range from.pattern.FindAllStringSubmatch(string(src), -1) {
			c, err := readPaint(m[1])
			if err != nil {
				return out, err
			}
			out[i] = append(out[i], c)
		}
		if len(out[i]) != len(model.Colours) {
			return out, fmt.Errorf("%s has %d colours of keys, want %d", from.file, len(out[i]), len(model.Colours))
		}
	}
	return out, nil
})

// Lows are the lowest contrast seen of each kind of text and mark, and the style
// that gave it.
type low struct {
	ratio float64
	style model.DeckStyle
}

type lows map[string]low

func (all lows) see(what string, ratio float64, s model.DeckStyle) {
	if old, ok := all[what]; !ok || ratio < old.ratio {
		all[what] = low{ratio, s}
	}
}

// What every kind has at least. Under the finger that holds a key it is less, for
// text and marks alike: the moment is short and the key is covered.
func needed(what string) float64 {
	if strings.HasSuffix(what, "(mark)") || strings.HasSuffix(what, "(held)") {
		return 3.0
	}
	return 4.6
}

// measureLook lays the values of a look over each other and measures everything
// against them. The names of the result start with the form and the ground.
func measureLook(s model.DeckStyle, l Look, into lows) error {
	keys, err := keyColours()
	if err != nil {
		return err
	}
	for _, solid := range []bool{false, true} {
		vars := map[string]string{}
		for _, v := range l.Values {
			vars[v.Name] = v.Value
		}
		form := "dark "
		if l.Light {
			form = "light "
		}
		if solid {
			form += "solid "
			for _, v := range l.Solid {
				vars[v.Name] = v.Value
			}
		}
		var fail error
		layers := func(name string) [][]paint {
			value := strings.ReplaceAll(vars[name], "var(--ground)", vars["--ground"])
			value = strings.ReplaceAll(value, "var(--lit)", vars["--lit"])
			out, err := layersOf(value)
			if err != nil {
				fail = fmt.Errorf("%s: %w", name, err)
				return [][]paint{{{a: 1}}}
			}
			return out
		}
		over := func(name string, below []paint) []paint {
			all := layers(name)
			for i := len(all) - 1; i >= 0; i-- {
				var next []paint
				for _, b := range below {
					for _, c := range all[i] {
						next = append(next, c.on(b))
					}
				}
				below = next
			}
			return below
		}
		// The pools of the wall lie side by side, each over the ground.
		wall := layers("--wall")
		ground := wall[len(wall)-1][0]
		walls := []paint{ground}
		for _, pool := range wall[:len(wall)-1] {
			walls = append(walls, pool[0].on(ground))
		}
		raised, sunk := over("--raised-bg", walls), over("--sunk-bg", walls)
		down, off := over("--down-bg", walls), over("--off-bg", walls)
		fill, held := over("--fill-bg", raised), over("--fill", raised)
		// A key under the finger that holds it has sunk, and the fill lies on that.
		heldDown := over("--fill", down)
		sunkDown := slices.Concat(down, heldDown)
		flat := slices.Concat(walls, raised, sunk)
		every := slices.Concat(walls, raised, sunk, down, off)
		one := func(name string) paint { return layers(name)[0][0] }
		on := func(what string, fore paint, backs ...[]paint) {
			for _, back := range backs {
				for _, b := range back {
					into.see(form+what, measure(fore, b), s)
				}
			}
		}
		on("--ink", one("--ink"), every, fill, held, heldDown)
		on("--ink-2", one("--ink-2"), every, held, heldDown)
		on("--ink-3", one("--ink-3"), every)
		on("--ok", one("--ok"), flat)
		on("--busy", one("--busy"), flat)
		on("--need-ink", one("--need-ink"), flat)
		on("--busy-ink", one("--busy-ink"), every)
		on("--bad-ink", one("--bad-ink"), every)
		on("--lit", one("--lit"), every)
		on("--bad (mark)", one("--bad"), flat)
		six := keys[0]
		if l.Light {
			six = keys[1]
		}
		for _, c := range six {
			on("key colours (mark)", c, raised, down)
			on("key colours (held)", c, sunkDown)
		}
		// --ink and --ink-2 are measured there above, at their full aim.
		for _, name := range []string{"--ink-3", "--ok", "--busy", "--need-ink", "--busy-ink", "--bad-ink", "--lit", "--bad"} {
			on(name+" (held)", one(name), sunkDown)
		}
		if fail != nil {
			return fail
		}
		// No surface comes near the orange of "needs you".
		for _, c := range slices.Concat(walls, raised, sunk, down) {
			if _, chroma, hue := oklchOf(c); hue >= 35 && hue <= 100 && chroma >= 0.06 {
				return fmt.Errorf("%sa surface is orange: rgb(%.0f %.0f %.0f)", form, c.r, c.g, c.b)
			}
		}
	}
	return nil
}

// gridStyles are all four surfaces and both grounds, every contrast, 24 hues, 4
// tints, without pools and with seven second colours.
func gridStyles() []model.DeckStyle {
	var out []model.DeckStyle
	for _, light := range []bool{false, true} {
		for hue := 0; hue < 360; hue += 15 {
			for _, tint := range []int{0, 35, 70, 100} {
				for _, contrast := range []string{model.ContrastGentle, model.ContrastNormal, model.ContrastStrong} {
					for _, surface := range []string{model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast} {
						s := filled(model.DeckStyle{Light: light, Hue: hue, Tint: tint, Contrast: contrast, Surface: surface})
						out = append(out, s)
						s.Pools = true
						for _, hue2 := range []int{0, 60, 90, 124, 180, 240, 300} {
							s.Hue2 = hue2
							out = append(out, s)
						}
					}
				}
			}
		}
	}
	return out
}

// anyStyle makes twelve settings within their bounds of any twelve numbers.
func anyStyle(n [12]uint) model.DeckStyle {
	s := model.DeckStyle{
		Light:    n[0]%2 == 1,
		Hue:      int(n[1] % (model.MaxHue + 1)),
		Tint:     int(n[2] % (model.MaxTint + 1)),
		Contrast: []string{model.ContrastGentle, model.ContrastNormal, model.ContrastStrong}[n[3]%3],
		Pools:    n[4]%2 == 1,
		Hue2:     int(n[5] % (model.MaxHue + 1)),
		Surface:  []string{model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast}[n[6]%4],
		Corners:  int(n[7] % (model.MaxCorners + 1)),
		Gap:      model.MinGap + int(n[8]%(model.MaxGap-model.MinGap+1)),
		Weight:   []int{model.WeightMedium, model.WeightSemibold, model.WeightBold}[n[9]%3],
		Mark:     []string{model.MarkPlain, model.MarkPlate}[n[10]%2],
		Hold:     []string{model.SignalRing, model.SignalLine, model.SignalKey}[n[11]%3],
	}
	if s.Mark == model.MarkPlain && s.Hold == model.SignalRing {
		s.Hold = model.SignalLine
	}
	return s
}

func randomStyles(count int, seed uint64) []model.DeckStyle {
	r := rand.New(rand.NewPCG(seed, 152))
	out := make([]model.DeckStyle, count)
	for i := range out {
		var n [12]uint
		for j := range n {
			n[j] = r.UintN(1 << 30)
		}
		out[i] = anyStyle(n)
	}
	return out
}

// eachStyle calls do for every style, on all processors. do gets a part of its
// own of the result.
func eachStyle(styles []model.DeckStyle, do func(s model.DeckStyle, part int)) int {
	parts := runtime.GOMAXPROCS(0)
	var wait sync.WaitGroup
	for part := range parts {
		wait.Go(func() {
			for i := part; i < len(styles); i += parts {
				do(styles[i], part)
			}
		})
	}
	wait.Wait()
	return parts
}

// Every style that can be made keeps all text at 4.6 to 1 and every mark at 3 to
// 1 on everything behind it, in both of its forms, and nothing of it is orange.
func TestRule152(t *testing.T) {
	styles := slices.Concat(gridStyles(), randomStyles(4000, 1))
	found := make([]lows, runtime.GOMAXPROCS(0))
	var failures sync.Map
	eachStyle(styles, func(s model.DeckStyle, part int) {
		l, err := Resolve(s)
		if err != nil {
			failures.LoadOrStore(err.Error(), s)
			return
		}
		if found[part] == nil {
			found[part] = lows{}
		}
		if err := measureLook(s, l, found[part]); err != nil {
			failures.LoadOrStore(err.Error(), s)
		}
	})
	// A few of them say enough.
	shown := 0
	failures.Range(func(err, s any) bool {
		t.Errorf("%s: %+v", err, s)
		shown++
		return shown < 10
	})
	all := lows{}
	for _, part := range found {
		for what, l := range part {
			all.see(what, l.ratio, l.style)
		}
	}
	for _, what := range slices.Sorted(maps.Keys(all)) {
		l := all[what]
		if l.ratio < needed(what) {
			t.Errorf("%s is %.3f, under %.1f: %+v", what, l.ratio, needed(what), l.style)
		}
		t.Logf("%-28s %.2f", what, l.ratio)
	}
	// Without anything to measure, nothing would be too low.
	if want := 4 * 20; len(all) != want {
		t.Errorf("%d kinds of text and mark were measured, want %d", len(all), want)
	}
	t.Logf("%d styles", len(styles))
}

func FuzzResolve(f *testing.F) {
	// The corners of every range.
	for _, corner := range [][12]uint{
		{},
		{1, model.MaxHue, model.MaxTint, 2, 1, model.MaxHue, 3, model.MaxCorners, 6, 2, 1, 2},
		{0, 70, model.MaxTint, 0, 1, 90, 2, 0, 0, 0, 0, 0},
		{1, 70, model.MaxTint, 0, 1, 90, 2, 0, 0, 0, 0, 1},
		{0, 15, 0, 2, 0, 0, 1, model.MaxCorners, 6, 2, 1, 0},
		{1, 115, model.MaxTint, 2, 1, 115, 0, 0, 6, 1, 1, 2},
	} {
		f.Add(corner[0], corner[1], corner[2], corner[3], corner[4], corner[5], corner[6], corner[7], corner[8], corner[9], corner[10], corner[11])
	}
	f.Fuzz(func(t *testing.T, a, b, c, d, e, g, h, i, j, k, l, m uint) {
		s := anyStyle([12]uint{a, b, c, d, e, g, h, i, j, k, l, m})
		look, err := Resolve(s)
		if err != nil {
			t.Fatalf("%v: %+v", err, s)
		}
		all := lows{}
		if err := measureLook(s, look, all); err != nil {
			t.Fatalf("%v: %+v", err, s)
		}
		for what, low := range all {
			if low.ratio < needed(what) {
				t.Errorf("%s is %.3f: %+v", what, low.ratio, s)
			}
		}
	})
}
