package httpd

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"deck/internal/actions"
	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/style"
	"deck/web"
)

// A name that can be looked for, and that would break a sheet if it got there.
const styleName = `Zzyzx shift }</style>url(`

// nightShift is a worn style of one's own, made from Mono.
func nightShift() model.DeckStyle {
	s := style.Looks()[1].Style
	s.ID, s.Name, s.From, s.Hue = "st_night", styleName, model.ThemeMono, 264
	return s
}

// wear saves the configuration with s as its one style, worn.
func (r *rig) wear(s model.DeckStyle) {
	r.t.Helper()
	r.change(func(c *model.Config) {
		c.Styles = model.List[model.DeckStyle]{s}
		c.Settings.Look.Wear = s.ID
	})
}

func (r *rig) sheet(target string) *httptest.ResponseRecorder {
	return serve(r.phone, phoneRequest("GET", target, ""))
}

// Rule 153: the file of a style is answered only after the checks of every file,
// holds at most what it may, is not on the setup port, and a style's name is
// neither in it, nor in the layout, nor in a log.
func TestRule153(t *testing.T) {
	private := &fakePrivate{}
	r := newRig(t, with(private))
	captureLog(t, r.log)
	r.store.OnConfig(func(c model.Config, rev int) { r.hub.SetLayout(actions.BuildLayout(c, rev, r.deps.Icons.URL)) })

	// Nothing made is worn, so there is no file.
	wantError(t, r.sheet("/style.css"), http.StatusNotFound, "notfound", "Not found")
	mine := nightShift()
	r.wear(mine)
	want, err := style.Resolve(mine)
	if err != nil {
		t.Fatal(err)
	}

	w := r.sheet("/style.css?" + want.ID())
	h := w.Header()
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), want.Sheet()) {
		t.Fatalf("the file: %d %q", w.Code, w.Body)
	}
	if h.Get("Content-Type") != "text/css; charset=utf-8" || h.Get("Cache-Control") != "no-cache" ||
		h.Get("ETag") == "" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
	// The query is not looked at.
	if got := r.sheet("/style.css?x=1"); got.Body.String() != w.Body.String() {
		t.Errorf("with another query: %d", got.Code)
	}
	again := phoneRequest("GET", "/style.css", "")
	again.Header.Set("If-None-Match", h.Get("ETag"))
	if got := serve(r.phone, again); got.Code != http.StatusNotModified || got.Body.Len() != 0 {
		t.Errorf("asked again: %d, %d bytes", got.Code, got.Body.Len())
	}
	packed := phoneRequest("GET", "/style.css", "")
	packed.Header.Set("Accept-Encoding", "gzip")
	got := serve(r.phone, packed)
	if got.Header().Get("Content-Encoding") != "gzip" || got.Body.Len() > 1024 {
		t.Errorf("packed: %v, %d bytes", got.Header(), got.Body.Len())
	}
	unpack, err := gzip.NewReader(got.Body)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := io.ReadAll(unpack); err != nil || !bytes.Equal(plain, want.Sheet()) {
		t.Errorf("unpacked: %v", err)
	}
	wantError(t, serve(r.phone, phoneRequest("POST", "/style.css", "")), http.StatusNotFound, "notfound", "Not found")

	// Only after the checks of address, Host and Origin.
	for name, change := range map[string]func(*http.Request){
		"from the internet": func(req *http.Request) { req.Header.Set(funnelHeader, "?1") },
		"a far address":     func(req *http.Request) { req.RemoteAddr = "8.8.8.8:1000" },
		"another host":      func(req *http.Request) { req.Host = "evil.example:47800" },
		"another origin":    func(req *http.Request) { req.Header.Set("Origin", "http://evil.example") },
	} {
		req := phoneRequest("GET", "/style.css", "")
		change(req)
		refused := serve(r.phone, req)
		if refused.Code != http.StatusForbidden || strings.Contains(refused.Body.String(), "--ground") {
			t.Errorf("%s: %d %s", name, refused.Code, refused.Body)
		}
	}

	// The layout on the stream says what is worn, without the name.
	st := openStream(t, server(t, r.phone), r.addDevice("Pixel"))
	st.next(t) // hello
	e := st.next(t)
	var layout model.Layout
	if err := model.DecodeStrict(strings.NewReader(e.data), &layout); err != nil {
		t.Fatal(err)
	}
	if layout.Look != (model.LookView{Theme: "made", Sheet: want.ID(), Mark: "plain", Hold: "line"}) {
		t.Errorf("the look of the layout: %+v", layout.Look)
	}
	for where, text := range map[string]string{"the file": w.Body.String(), "the layout": e.data, "the log": r.log.String()} {
		if strings.Contains(text, "Zzyzx") || strings.Contains(text, "st_night") {
			t.Errorf("%s holds the style's name or ID: %s", where, text)
		}
	}

	// The setup page's port has no such file, whatever is worn.
	own := newOwn(t, lanIP)
	own.open = true
	up := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	up.wear(nightShift())
	wantError(t, serve(up.setupPage(), setupRequest("GET", "/style.css")), http.StatusNotFound, "notfound", "Not found")
}

// Rule 154: a style that can't be drawn is not worn, and nothing is lost by it.
func TestRule154(t *testing.T) {
	r := newRig(t)
	captureLog(t, r.log)
	r.wear(nightShift())
	saved, _ := r.store.Config()

	draw := style.Draw
	style.Draw = func(model.DeckStyle) (style.Look, error) { return style.Look{}, errors.New("no") }
	t.Cleanup(func() { style.Draw = draw })

	// The settings load, as they were saved.
	again, err := store.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, rev := again.Config()
	if again.Fresh() || !reflect.DeepEqual(loaded, saved) {
		t.Fatalf("fresh %v, or not as saved", again.Fresh())
	}
	layout := actions.BuildLayout(loaded, rev, r.deps.Icons.URL)
	if layout.Look != (model.LookView{Theme: "tide"}) {
		t.Errorf("the deck wears %+v", layout.Look)
	}
	if log := r.log.String(); strings.Count(log, "the style can't be drawn") != 1 || strings.Contains(log, "Zzyzx") {
		t.Errorf("the log: %s", log)
	}
	// A save afterwards keeps the style.
	r.change(func(c *model.Config) { c.Settings.KeepAwake = !c.Settings.KeepAwake })
	wantError(t, r.sheet("/style.css"), http.StatusNotFound, "notfound", "Not found")
	if now, _ := r.store.Config(); !reflect.DeepEqual(now.Styles, saved.Styles) || now.Settings.Look != saved.Settings.Look {
		t.Errorf("styles %+v, look %+v", now.Styles, now.Settings.Look)
	}
}

// A saved style reaches an open stream as a layout, and its file follows every
// save.
func TestSavedStyleReachesStream(t *testing.T) {
	r := newRig(t)
	show := func(c model.Config, rev int) { r.hub.SetLayout(actions.BuildLayout(c, rev, r.deps.Icons.URL)) }
	r.store.OnConfig(show)
	show(r.store.Config())

	st := openStream(t, server(t, r.phone), r.addDevice("Pixel"))
	layout := func() model.Layout {
		t.Helper()
		e := st.next(t)
		if e.name != model.EvLayout {
			t.Fatalf("event = %s, want %s", e.name, model.EvLayout)
		}
		var l model.Layout
		if err := model.DecodeStrict(strings.NewReader(e.data), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	st.next(t) // hello
	layout()
	st.next(t) // state
	st.next(t) // approvals
	st.next(t) // widgets

	save := func(change func(*model.Config)) model.Layout {
		t.Helper()
		config, rev := r.store.Config()
		change(&config)
		body, err := json.Marshal(model.ConfigEnvelope{Rev: rev, Config: config})
		if err != nil {
			t.Fatal(err)
		}
		wantOK(t, r.editor("PUT", "/admin/config", string(body)))
		return layout()
	}
	// fits checks that the file is the one that the layout's mark names.
	fits := func(l model.Layout) {
		t.Helper()
		w := r.sheet("/style.css?" + l.Look.Sheet)
		config, _ := r.store.Config()
		look, ok := style.Worn(config)
		if !ok || l.Look.Theme != "made" || l.Look.Sheet != look.ID() || !bytes.Equal(w.Body.Bytes(), look.Sheet()) {
			t.Errorf("the look %+v and the file %d %s", l.Look, w.Code, w.Body)
		}
	}

	first := save(func(c *model.Config) {
		c.Styles = model.List[model.DeckStyle]{nightShift()}
		c.Settings.Look.Wear = "st_night"
	})
	fits(first)
	second := save(func(c *model.Config) { c.Styles[0].Gap = 10 })
	fits(second)
	if second.Look.Sheet == first.Look.Sheet {
		t.Error("another gap has the same mark")
	}
	light := save(func(c *model.Config) { c.Styles[0].Light = true })
	if fits(light); !light.Look.Light {
		t.Errorf("a light style: %+v", light.Look)
	}
	clocked := save(func(c *model.Config) { c.Settings.Clock = model.Clock24 })
	if clocked.Clock != "24" || clocked.Look != light.Look {
		t.Errorf("clock %q, look %+v", clocked.Clock, clocked.Look)
	}
	off := save(func(c *model.Config) { c.Settings.Look.Wear = "" })
	if off.Look != (model.LookView{Theme: "tide"}) {
		t.Errorf("taken off: %+v", off.Look)
	}
	wantError(t, r.sheet("/style.css"), http.StatusNotFound, "notfound", "Not found")
	paper := save(func(c *model.Config) { c.Settings.Look.Theme = model.ThemePaper })
	fits(paper)
}

// Rule 155: reading a file gives a style and changes nothing; a wrong file is
// refused with what is wrong with it.
func TestRule155(t *testing.T) {
	r := newRig(t)
	before, rev := r.store.Config()
	exported := func(s model.DeckStyle) model.StyleFile {
		t.Helper()
		body, err := json.Marshal(model.StyleRequest{Style: s})
		if err != nil {
			t.Fatal(err)
		}
		w := r.editor("POST", "/admin/style/export", string(body))
		wantOK(t, w)
		return decode[model.StyleFile](t, w)
	}
	read := func(text string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(model.StyleText{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return r.editor("POST", "/admin/style/read", string(body))
	}

	mine := nightShift()
	mine.Name = "Night shift"
	file := exported(mine)
	if file.Name != "Night shift.style.json" {
		t.Errorf("the file is called %q", file.Name)
	}
	const good = `{
  "kind": "afterf12-style",
  "format": 1,
  "name": "Night shift",
  "style": {
    "light": false,
    "hue": 264,
    "tint": 0,
    "contrast": "strong",
    "pools": false,
    "hue2": 124,
    "surface": "matte",
    "corners": 14,
    "gap": 8,
    "weight": 500,
    "mark": "plain",
    "hold": "line"
  }
}
`
	if file.Text != good {
		t.Errorf("the file holds\n%s", file.Text)
	}
	w := read(file.Text)
	wantOK(t, w)
	got := decode[model.StyleRead](t, w)
	want := mine
	want.ID, want.From = "", ""
	if got.Style != want || got.Notes == nil || len(got.Notes) != 0 {
		t.Errorf("read %+v, notes %q", got.Style, got.Notes)
	}
	// What was adjusted is said.
	adjusted := mine
	adjusted.Hue, adjusted.Tint, adjusted.Surface = 70, 100, model.StyleGlass
	w = read(exported(adjusted).Text)
	wantOK(t, w)
	if notes := decode[model.StyleRead](t, w).Notes; len(notes) == 0 {
		t.Error("no note for a warm tint")
	}
	// A name that can't be a file's.
	odd := mine
	odd.Name = "a/b\\c:d\u202e"
	if name := exported(odd).Name; name != "a-b-c-d-.style.json" {
		t.Errorf("the file is called %q", name)
	}

	const (
		notOne = "This isn't a style."
		more   = "It holds something that is not one of the twelve settings. A style is a list of settings and nothing else, so that no file can hide a request or change what a key says."
		value  = "One of its settings has a value that doesn't exist."
		newer  = "It was saved by a newer version of AfterF12."
		large  = "This file is too large for a style."
		name   = "Its name can't be used."
	)
	with := func(old, new string) string {
		t.Helper()
		out := strings.Replace(good, old, new, 1)
		if out == good {
			t.Fatalf("the file has no %q", old)
		}
		return out
	}
	for label, c := range map[string]struct{ text, want string }{
		"empty":                 {"", notOne},
		"no JSON":               {"hello", notOne},
		"a list":                {"[]", notOne},
		"text after it":         {good + "x", notOne},
		"another kind":          {with("afterf12-style", "afterf12-backup"), notOne},
		"no kind":               {with(`"kind": "afterf12-style",`, ""), notOne},
		"no format":             {with(`"format": 1,`, ""), notOne},
		"format 0":              {with(`"format": 1`, `"format": 0`), notOne},
		"format as text":        {with(`"format": 1`, `"format": "1"`), notOne},
		"a newer format":        {with(`"format": 1`, `"format": 2, "css": "x"`), newer},
		"a field too many":      {with(`"format": 1,`, `"format": 1, "css": ".key{}",`), more},
		"an id":                 {with(`"format": 1,`, `"format": 1, "id": "st_1",`), more},
		"a thirteenth setting":  {with(`"light": false,`, `"light": false, "css": "x",`), more},
		"a from":                {with(`"light": false,`, `"light": false, "from": "mono",`), more},
		"another spelling":      {with(`"hue":`, `"Hue":`), more},
		"out of bounds":         {with(`"hue": 264`, `"hue": 360`), value},
		"a text for a number":   {with(`"hue": 264`, `"hue": "264"`), value},
		"a part of a number":    {with(`"hue": 264`, `"hue": 2.5`), value},
		"null":                  {with(`"light": false`, `"light": null`), value},
		"an unknown word":       {with(`"matte"`, `"wood"`), value},
		"a ring, no plate":      {with(`"hold": "line"`, `"hold": "ring"`), value},
		"one missing":           {with(`"gap": 8,`, ""), value},
		"no style":              {`{"kind":"afterf12-style","format":1,"name":"x"}`, value},
		"a style that is text":  {`{"kind":"afterf12-style","format":1,"name":"x","style":"x"}`, value},
		"too large":             {good + strings.Repeat(" ", 16<<10), large},
		"no name":               {with(`"name": "Night shift",`, ""), name},
		"an empty name":         {with(`"Night shift"`, `" "`), name},
		"a long name":           {with(`"Night shift"`, `"`+strings.Repeat("é", 41)+`"`), name},
		"a number for a name":   {with(`"Night shift"`, `7`), name},
		"a hidden character":    {with(`"Night shift"`, `"Night\u200bshift"`), name},
		"a name over two lines": {with(`"Night shift"`, `"Night\nshift"`), name},
	} {
		w := read(c.text)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", label, w.Code)
			continue
		}
		if e := decode[model.ErrorResponse](t, w); e.Error != model.ErrInvalid || e.Message != c.want {
			t.Errorf("%s: %+v, want %s", label, e, c.want)
		}
	}
	if w := read(good + strings.Repeat(" ", 16<<10-len(good))); w.Code != http.StatusOK {
		t.Errorf("16 KiB: %d", w.Code)
	}

	if now, nowRev := r.store.Config(); nowRev != rev || !reflect.DeepEqual(now, before) {
		t.Error("reading a file changed the settings")
	}
}

// The editor's routes of styles: what is offered, and what a style looks like.
func TestStyleRoutes(t *testing.T) {
	r := newRig(t)
	w := r.editor("GET", "/admin/style", "")
	wantOK(t, w)
	offered := decode[model.StyleLooks](t, w)
	if offered.Max != 12 || len(offered.Looks) != 6 {
		t.Fatalf("max %d, %d looks", offered.Max, len(offered.Looks))
	}
	var ids []string
	for i, l := range offered.Looks {
		ids = append(ids, l.ID)
		if l.Style != style.Looks()[i].Style || l.Name != style.Looks()[i].Name || l.Drawn != (i < 3) {
			t.Errorf("%s: %+v", l.ID, l)
		}
		// The two dots of a look can be told apart.
		if l.Swatch[0] == l.Swatch[1] || len(l.Swatch[0]) != 7 || len(l.Swatch[1]) != 7 {
			t.Errorf("%s: swatches %v", l.ID, l.Swatch)
		}
	}
	if got := strings.Join(ids, " "); got != "tide mono graphite midnight moss paper" {
		t.Errorf("looks %s", got)
	}
	if offered.Looks[0].Swatch != [2]string{"#0e5e66", "#cafa47"} {
		t.Errorf("Tide: %v", offered.Looks[0].Swatch)
	}
	// The first dot of a worked-out look is its hue made visible, not its ground,
	// and the second its lit colour.
	for _, l := range offered.Looks[3:] {
		look, err := style.Resolve(l.Style)
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]string{}
		for _, v := range look.Values {
			values[v.Name] = v.Value
		}
		if l.Swatch[0] == values["--ground"] || l.Swatch[0] == values["--solid"] || l.Swatch[1] != values["--lit"] {
			t.Errorf("%s: swatches %v", l.ID, l.Swatch)
		}
	}

	post := func(path string, s model.DeckStyle) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(model.StyleRequest{Style: s})
		if err != nil {
			t.Fatal(err)
		}
		return r.editor("POST", path, string(body))
	}
	w = post("/admin/style/resolve", nightShift())
	wantOK(t, w)
	preview := decode[model.StylePreview](t, w)
	if len(preview.Values) != len(style.Names()) || preview.Mark != "plain" || preview.Hold != "line" || preview.Light ||
		preview.Notes == nil || preview.Swatch[0] != preview.Values["--ground"] {
		t.Errorf("preview %+v", preview)
	}
	for _, name := range style.Names() {
		if preview.Values[name] == "" {
			t.Errorf("no value for %s", name)
		}
	}
	// A setting that doesn't exist is answered as a refused one of the settings.
	wrong := nightShift()
	wrong.Corners = 40
	for _, path := range []string{"/admin/style/resolve", "/admin/style/export"} {
		e := wantError(t, post(path, wrong), http.StatusUnprocessableEntity, "invalid", "Unknown value")
		if e.Path != "style.corners" {
			t.Errorf("%s: path %q", path, e.Path)
		}
	}
	nameless := nightShift()
	nameless.Name = ""
	if e := wantError(t, post("/admin/style/export", nameless), http.StatusUnprocessableEntity, "invalid", "Enter a name"); e.Path != "style.name" {
		t.Errorf("path %q", e.Path)
	}
	// A name is not needed to see a style.
	wantOK(t, post("/admin/style/resolve", nameless))
	wantError(t, r.editor("POST", "/admin/style/resolve", `{"style":{},"css":"x"}`), http.StatusBadRequest, "invalid", "The request isn't valid")
	if strings.Contains(r.log.String(), "Zzyzx") {
		t.Error("the log holds a style's name")
	}
}
