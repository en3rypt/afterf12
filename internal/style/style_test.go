package style

import (
	"bytes"
	"compress/gzip"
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

// The names that a made style sets are those of TestStyleTokens in the web
// package, written out here a second time, and each stands in the first block of
// deck.css.
func TestNames(t *testing.T) {
	want := []string{
		"--ground", "--wall", "--solid", "--ink", "--ink-2", "--ink-3", "--raised-bg", "--raised-sh",
		"--sunk-bg", "--sunk-sh", "--down-bg", "--down-sh", "--off-bg", "--off-sh", "--fill-bg", "--fill",
		"--lit", "--lit-sh", "--ok", "--busy", "--bad", "--need-ink", "--busy-ink", "--bad-ink",
		"--w", "--corner", "--space", "--w-name",
	}
	if got := Names(); !slices.Equal(got, want) {
		t.Errorf("Names is\n%v\nwant\n%v", got, want)
	}
	src, err := os.ReadFile("../../web/shared/deck.css")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(src), "\n.dk {\n")
	block, _, closed := strings.Cut(rest, "\n}\n")
	if !found || !closed {
		t.Fatal("deck.css has no first block")
	}
	for _, name := range Names() {
		if !regexp.MustCompile(`(^|;|\s)` + name + `:`).MatchString(block) {
			t.Errorf("the block .dk does not declare %s", name)
		}
	}
	look, err := Resolve(Looks()[0].Style)
	if err != nil {
		t.Fatal(err)
	}
	var given []string
	for _, v := range look.Values {
		given = append(given, v.Name)
	}
	if !slices.Equal(given, want) {
		t.Errorf("a look gives\n%v\nwant\n%v", given, want)
	}
}

// What is written for each surface, on a dark and on a light ground, is the
// table of the plan. %g and the like stand for the colours of the palette.
func TestWritten(t *testing.T) {
	const pools = "radial-gradient(66% 84% at 74% 110%,{pb},transparent 66%),radial-gradient(72% 96% at 0% 0%,{pa},transparent 64%)," +
		"radial-gradient(46% 62% at 100% 0%,{pc},transparent 70%),var(--ground)"
	both := map[bool]map[string]string{
		false: {
			"--down-sh": "inset 0 2px 5px rgb(0 0 0 / .35)",
			"--off-bg":  "linear-gradient(180deg,rgb(255 255 255 / .035),rgb(255 255 255 / .015))",
			"--off-sh":  "inset 0 0 0 1px rgb(255 255 255 / .05)",
			"--fill-bg": "linear-gradient(180deg,rgb(255 255 255 / .18),rgb(255 255 255 / .12))",
			"--fill":    "rgb(255 255 255 / .14)",
			"--lit":     "#cafa47",
			"--w":       "255 255 255",
		},
		true: {
			"--down-sh": "inset 0 2px 5px rgb(0 0 0 / .18)",
			"--off-bg":  "linear-gradient(180deg,rgb(0 0 0 / .05),rgb(0 0 0 / .03))",
			"--off-sh":  "inset 0 0 0 1px rgb(0 0 0 / .1)",
			"--fill-bg": "linear-gradient(180deg,rgb(0 0 0 / .14),rgb(0 0 0 / .1))",
			"--fill":    "rgb(0 0 0 / .1)",
			"--w":       "0 0 0",
		},
	}
	const outlined = "inset 0 0 0 1px "
	for _, c := range []struct {
		surface string
		light   bool
		want    map[string]string
	}{
		{model.StyleMatte, false, map[string]string{
			"--raised-bg": "{key}", "--raised-sh": "inset 0 1px 0 rgb(255 255 255 / .08)", "--sunk-bg": "{sunk}",
			"--sunk-sh": outlined + "rgb(255 255 255 / .11)", "--down-bg": "{down}", "--solid": "{key}",
		}},
		{model.StyleMatte, true, map[string]string{
			"--raised-bg": "{key}", "--raised-sh": outlined + "rgb(0 0 0 / .07),0 1px 2px rgb(0 0 0 / .1)", "--sunk-bg": "{sunk}",
			"--sunk-sh": outlined + "rgb(0 0 0 / .11)", "--down-bg": "{down}",
		}},
		{model.StyleSoft, false, map[string]string{
			"--raised-bg": "linear-gradient(180deg,{top},{key})",
			"--raised-sh": "inset 0 1px 0 rgb(255 255 255 / .14),0 1px 3px rgb(0 0 0 / .5)", "--sunk-bg": "{sunk}", "--down-bg": "{down}",
		}},
		{model.StyleSoft, true, map[string]string{
			"--raised-bg": "linear-gradient(180deg,{top},{key})",
			"--raised-sh": "inset 0 1px 0 #ffffff,0 1px 3px rgb(0 0 0 / .22)", "--sunk-bg": "{sunk}", "--down-bg": "{down}",
		}},
		{model.StyleGlass, false, map[string]string{
			"--raised-bg": "linear-gradient(180deg,rgb(255 255 255 / .085),rgb(255 255 255 / .035)),rgb({k} / .45)",
			"--raised-sh": "inset 0 1px 0 rgb(255 255 255 / .17),inset 0 0 0 1px rgb(255 255 255 / .055),0 10px 18px -12px rgb(0 0 0 / .9),0 1px 2px rgb(0 0 0 / .4)",
			"--sunk-bg":   "linear-gradient(180deg,rgb(0 0 0 / .5),rgb(0 0 0 / .36))", "--sunk-sh": outlined + "rgb(255 255 255 / .11)",
			"--down-bg": "linear-gradient(180deg,rgb(255 255 255 / .06),rgb(255 255 255 / .03)),rgb({g} / .58)",
		}},
		{model.StyleGlass, true, map[string]string{
			"--raised-bg": "linear-gradient(180deg,rgb(255 255 255 / .8),rgb(255 255 255 / .5)),rgb({k} / .35)",
			"--raised-sh": outlined + "rgb(255 255 255 / .7),0 1px 3px rgb(0 0 0 / .15)",
			"--sunk-bg":   "linear-gradient(180deg,rgb(0 0 0 / .07),rgb(0 0 0 / .04))",
			"--down-bg":   "linear-gradient(180deg,rgb(255 255 255 / .3),rgb(255 255 255 / .2)),rgb({k} / .58)",
		}},
		{model.StyleContrast, false, map[string]string{
			"--raised-bg": "{ground}", "--raised-sh": "inset 0 0 0 1.5px rgb(255 255 255 / .5)", "--sunk-bg": "{ground}",
			"--sunk-sh": outlined + "rgb(255 255 255 / .24)", "--down-bg": "{down}", "--solid": "{ground}",
		}},
		{model.StyleContrast, true, map[string]string{
			"--raised-bg": "{ground}", "--raised-sh": "inset 0 0 0 1.5px rgb(0 0 0 / .5)", "--sunk-bg": "{ground}",
			"--sunk-sh": outlined + "rgb(0 0 0 / .24)", "--down-bg": "{down}", "--solid": "{ground}",
		}},
	} {
		s := filled(model.DeckStyle{Light: c.light, Hue: 205, Tint: 70, Contrast: model.ContrastNormal, Pools: true, Hue2: 124, Surface: c.surface})
		s.Corners, s.Gap, s.Weight = 0, 10, 700
		l, err := Resolve(s)
		if err != nil {
			t.Fatal(err)
		}
		p := work(s)
		colours := strings.NewReplacer(
			"{ground}", p.ground.hex(), "{key}", p.key.hex(), "{sunk}", p.sunk.hex(), "{down}", p.down.hex(), "{top}", p.top.hex(),
			"{pa}", p.pa.hex(), "{pb}", p.pb.hex(), "{pc}", p.pc.hex(), "{k}", channels(p.key), "{g}", channels(p.ground),
		)
		want := map[string]string{
			"--wall": pools, "--lit-sh": "inset 0 0 0 1.5px var(--lit)", "--corner": "0px", "--space": "10px", "--w-name": "700",
		}
		for _, table := range []map[string]string{both[c.light], c.want} {
			for name, v := range table {
				want[name] = v
			}
		}
		for name, v := range want {
			if got := value(l.Values, name); got != colours.Replace(v) {
				t.Errorf("%s, light %v: %s is\n%s\nwant\n%s", c.surface, c.light, name, got, colours.Replace(v))
			}
		}
		// The solid form.
		w := "255 255 255"
		if c.light {
			w = "0 0 0"
		}
		solid := []Value{
			{"--wall", "var(--ground)"}, {"--raised-bg", p.key.hex()}, {"--raised-sh", outlined + "rgb(" + w + " / .34)"},
			{"--sunk-bg", p.ground.hex()}, {"--sunk-sh", outlined + "rgb(" + w + " / .24)"},
			{"--ink-2", p.solidInk2.hex()}, {"--ink-3", p.solidInk3.hex()},
		}
		if !slices.Equal(l.Solid, solid) {
			t.Errorf("%s, light %v: the solid form is\n%v\nwant\n%v", c.surface, c.light, l.Solid, solid)
		}
		// Without pools the wall is the ground, and the swatches are ground and key.
		if l.Swatch != [2]string{p.pa.hex(), p.pb.hex()} {
			t.Errorf("%s: with pools the swatches are %v", c.surface, l.Swatch)
		}
		s.Pools = false
		l, err = Resolve(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := value(l.Values, "--wall"); got != "var(--ground)" {
			t.Errorf("%s without pools: --wall is %s", c.surface, got)
		}
		p = work(s)
		if l.Swatch != [2]string{p.ground.hex(), p.key.hex()} {
			t.Errorf("%s: without pools the swatches are %v", c.surface, l.Swatch)
		}
	}
}

// The file of a phone is two rules of listed names, small, with nothing in it
// that a person typed.
func TestSheet(t *testing.T) {
	const most = 1024
	declaration := `--[a-z0-9-]+:[^;{}<>]+`
	rule := `\.dk\[data-look="made"\]\{(color-scheme:(dark|light);)?` + declaration + `(;` + declaration + `)*\}`
	shape := regexp.MustCompile(`^` + rule + "\n" + `@media \(prefers-reduced-transparency:reduce\),\(prefers-contrast:more\)\{` + rule + `\}` + "\n$")
	name := regexp.MustCompile(`(--[a-z0-9-]+):`)
	listed := Names()

	styles := gridStyles()
	var mutex sync.Mutex
	largest := 0
	writers := make([]*gzip.Writer, runtime.GOMAXPROCS(0))
	eachStyle(styles, func(s model.DeckStyle, part int) {
		// Nothing of these is in the file.
		s.ID, s.Name, s.From = "st_1", `}</style><x url(`, `url(`
		l, err := Resolve(s)
		if err != nil {
			t.Errorf("%v: %+v", err, s)
			return
		}
		sheet := l.Sheet()
		var packed bytes.Buffer
		if writers[part] == nil {
			writers[part], _ = gzip.NewWriterLevel(&packed, gzip.BestCompression)
		} else {
			writers[part].Reset(&packed)
		}
		writers[part].Write(sheet)
		writers[part].Close()
		ok := shape.Match(sheet) && !bytes.Contains(sheet, []byte("url(")) && !bytes.Contains(sheet, []byte("<")) &&
			!bytes.Contains(sheet, []byte("st_1"))
		for _, m := range name.FindAllSubmatch(sheet, -1) {
			ok = ok && slices.Contains(listed, string(m[1]))
		}
		if !ok {
			t.Errorf("the file of %+v is\n%s", s, sheet)
		}
		mutex.Lock()
		largest = max(largest, packed.Len())
		mutex.Unlock()
	})
	if largest > most {
		t.Errorf("the largest file is %d bytes packed, over %d", largest, most)
	}
	t.Logf("the largest file is %d bytes packed, of %d styles", largest, len(styles))

	// The mark follows the file.
	first, err := Resolve(Looks()[0].Style)
	if err != nil {
		t.Fatal(err)
	}
	other := Looks()[0].Style
	other.Gap++
	second, err := Resolve(other)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(first.ID()) || first.ID() == second.ID() {
		t.Errorf("the marks are %q and %q", first.ID(), second.ID())
	}
	if same, _ := Resolve(Looks()[0].Style); same.ID() != first.ID() {
		t.Error("one style has two marks")
	}
}

func TestReadyLooks(t *testing.T) {
	looks := Looks()
	var ids []string
	for _, r := range looks {
		ids = append(ids, r.ID+" "+r.Name)
		l, err := Resolve(r.Style)
		if err != nil {
			t.Errorf("%s: %v", r.ID, err)
			continue
		}
		if !r.Drawn && len(l.Notes) > 0 {
			t.Errorf("%s has notes: %q", r.ID, l.Notes)
		}
		if r.Style.ID != "" || r.Style.Name != "" || r.Style.From != "" {
			t.Errorf("%s: a look's style has more than its twelve settings: %+v", r.ID, r.Style)
		}
		if l.Mark != r.Style.Mark || l.Hold != r.Style.Hold || l.Light != r.Style.Light {
			t.Errorf("%s: mark %q, hold %q, light %v", r.ID, l.Mark, l.Hold, l.Light)
		}
	}
	want := []string{"tide Tide", "mono Mono", "graphite Graphite", "midnight Midnight", "moss Moss", "paper Paper"}
	if !slices.Equal(ids, want) {
		t.Errorf("the looks are %v", ids)
	}
	if drawn := []bool{looks[0].Drawn, looks[1].Drawn, looks[2].Drawn, looks[3].Drawn, looks[4].Drawn, looks[5].Drawn}; !slices.Equal(drawn, []bool{true, true, true, false, false, false}) {
		t.Errorf("drawn: %v", drawn)
	}
	// A copy of a drawn look has the picture of its design, whatever it is called.
	for i, want := range [][2]string{{"#0e5e66", "#cafa47"}, {"#000000", "#2a2a2e"}, {"#1c1c1f", "#6b6b70"}} {
		s := looks[i].Style
		s.ID, s.Name, s.From = "st_1", "My style", looks[i].ID
		l, err := Resolve(s)
		if err != nil {
			t.Fatal(err)
		}
		if l.Swatch != want {
			t.Errorf("%s: swatches %v, want %v", looks[i].ID, l.Swatch, want)
		}
		// With another setting the picture is the copy's own.
		s.Corners = 2
		if l, _ = Resolve(s); l.Swatch == want {
			t.Errorf("%s changed: swatches still %v", looks[i].ID, l.Swatch)
		}
	}
}

// The dots of the looks tell them apart: of any two looks one dot differs by
// enough to be seen, also where both are lit in the same lime.
func TestLookSwatches(t *testing.T) {
	const seen = 48 // of the differences of the three channels, added up
	apart := func(a, b string) int {
		t.Helper()
		var sum int
		for i := 1; i < 7; i += 2 {
			x, errX := strconv.ParseUint(a[i:i+2], 16, 8)
			y, errY := strconv.ParseUint(b[i:i+2], 16, 8)
			if errX != nil || errY != nil {
				t.Fatalf("not colours: %q %q", a, b)
			}
			sum += max(int(x)-int(y), int(y)-int(x))
		}
		return sum
	}
	looks := Catalogue().Looks
	for i, a := range looks {
		for _, b := range looks[i+1:] {
			if apart(a.Swatch[0], b.Swatch[0]) < seen && apart(a.Swatch[1], b.Swatch[1]) < seen {
				t.Errorf("%s %v and %s %v can't be told apart", a.Name, a.Swatch, b.Name, b.Swatch)
			}
		}
	}
}

// What was not taken as it stood is said, in this order and at most twice.
func TestNotes(t *testing.T) {
	const (
		pale = "The tint was kept pale, so that nothing looks like orange."
		dim  = "Dim text was made lighter so that it stays readable: 4.6 to 1."
		done = "The colours of done, working and failed were made lighter so that they stay readable: 4.6 to 1."
		dimD = "Dim text was made darker so that it stays readable: 4.6 to 1."
		donD = "The colours of done, working and failed were made darker so that they stay readable: 4.6 to 1."
	)
	for _, c := range []struct {
		name  string
		p     palette
		light bool
		want  []string
	}{
		{"nothing", palette{}, false, nil},
		{"dim", palette{dimMoved: true}, false, []string{dim}},
		{"all, dark", palette{dimMoved: true, accentMoved: true, pale: true}, false, []string{dim, done}},
		{"all, light", palette{dimMoved: true, accentMoved: true, pale: true}, true, []string{dimD, donD}},
		{"pale last", palette{accentMoved: true, pale: true}, false, []string{done, pale}},
	} {
		if got := c.p.notes(c.light); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	// The tint is told as pale only where the cap took a third: a warm hue that
	// is shown, with a strong tint.
	base := filled(model.DeckStyle{Hue: 70, Tint: 75, Contrast: model.ContrastNormal, Surface: model.StyleMatte, Hue2: 250})
	for _, c := range []struct {
		name   string
		change func(*model.DeckStyle)
		pale   bool
	}{
		{"warm and strong", func(*model.DeckStyle) {}, true},
		{"a little less", func(s *model.DeckStyle) { s.Tint = 74 }, false},
		{"not warm", func(s *model.DeckStyle) { s.Hue = 116 }, false},
		{"a warm pool", func(s *model.DeckStyle) { s.Hue, s.Pools, s.Hue2, s.Tint = 250, true, 70, 100 }, true},
		{"a warm pool that is not shown", func(s *model.DeckStyle) { s.Hue, s.Hue2, s.Tint = 250, 70, 100 }, false},
	} {
		s := base
		c.change(&s)
		l, err := Resolve(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(l.Notes, pale); got != c.pale {
			t.Errorf("%s: notes %q", c.name, l.Notes)
		}
	}
}

func TestOutOfBounds(t *testing.T) {
	for name, change := range map[string]func(*model.DeckStyle){
		"hue":              func(s *model.DeckStyle) { s.Hue = 360 },
		"a hue below":      func(s *model.DeckStyle) { s.Hue = -1 },
		"second hue":       func(s *model.DeckStyle) { s.Hue2 = 360 },
		"tint":             func(s *model.DeckStyle) { s.Tint = 101 },
		"contrast":         func(s *model.DeckStyle) { s.Contrast = "" },
		"surface":          func(s *model.DeckStyle) { s.Surface = "wood" },
		"corners":          func(s *model.DeckStyle) { s.Corners = 19 },
		"a small gap":      func(s *model.DeckStyle) { s.Gap = 3 },
		"a large gap":      func(s *model.DeckStyle) { s.Gap = 11 },
		"weight":           func(s *model.DeckStyle) { s.Weight = 550 },
		"mark":             func(s *model.DeckStyle) { s.Mark = "}" },
		"hold":             func(s *model.DeckStyle) { s.Hold = "top" },
		"a ring, no plate": func(s *model.DeckStyle) { s.Mark = model.MarkPlain },
	} {
		s := Looks()[0].Style
		change(&s)
		if _, err := Resolve(s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// With strong outlines names and states share one text colour, and a phone that
// asks for more contrast gets no dimmer one.
func TestSolidKeepsStrongText(t *testing.T) {
	dimmer := 0
	for _, s := range gridStyles() {
		if s.Surface != model.StyleContrast {
			continue
		}
		l, err := Resolve(s)
		if err != nil {
			t.Fatalf("%v: %+v", err, s)
		}
		if ink, solid := value(l.Values, "--ink"), value(l.Solid, "--ink-2"); solid != ink {
			if dimmer++; dimmer <= 3 {
				t.Errorf("the solid --ink-2 is %s, --ink is %s: %+v", solid, ink, s)
			}
		}
	}
	if dimmer > 0 {
		t.Errorf("%d styles", dimmer)
	}
}

func BenchmarkResolve(b *testing.B) {
	// The most there is to lay over each other: clear keys and pools.
	s := Looks()[0].Style
	for b.Loop() {
		if _, err := Resolve(s); err != nil {
			b.Fatal(err)
		}
	}
}
