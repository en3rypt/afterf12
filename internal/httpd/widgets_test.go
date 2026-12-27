package httpd

// One test for each rule of spec 51.9 that the servers keep.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/actions"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
)

// Rule 65: /api/slide can only set the volume, only from 0 to 100, only for a
// slider key of the layout and only with keys. A missing value is refused.
func TestRule65(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		full := r.addDevice("iPhone")
		config, _ := r.store.Config()

		rid := 0
		// slide asks for the key with what follows it in the body.
		slide := func(d device, key, rest string) *httptest.ResponseRecorder {
			rid++
			return r.post(d, "/api/slide", `{"rid":"s`+strconv.Itoa(rid)+`","keyId":"`+key+`"`+rest+`}`)
		}
		value := func(v string) string { return `,"value":` + v }
		// onlySet fails unless the Mac was asked to set the volume to these, and
		// for nothing else.
		onlySet := func(what string, want ...int) {
			t.Helper()
			var got []int
			for _, call := range r.fake.Calls() {
				if call.Method != "SetVolume" {
					t.Errorf("%s: the Mac was asked for %s", what, call.Method)
					continue
				}
				got = append(got, call.Args[0].(int))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: volume set to %v, want %v", what, got, want)
			}
			if runs := r.macros.Runs(); len(runs) != 0 {
				t.Errorf("%s: %d macros ran", what, len(runs))
			}
			r.fake.Reset()
		}

		var sliders, others []string
		for _, profile := range config.Profiles {
			for _, p := range profile.Pages {
				for _, key := range p.Keys {
					if key.Action.Type == model.ActSliderVolume {
						sliders = append(sliders, key.ID)
					} else {
						others = append(others, key.ID)
					}
				}
			}
		}
		if len(sliders) < 2 || len(others) < 20 {
			t.Fatalf("the fixture has %d sliders and %d other keys", len(sliders), len(others))
		}

		for _, key := range sliders {
			for _, v := range []int{0, 1, 40, 99, 100} {
				w := slide(full, key, value(strconv.Itoa(v)))
				wantOK(t, w)
				if got := decode[model.ActionResponse](t, w); got != (model.ActionResponse{Status: "ok"}) {
					t.Errorf("answer = %+v", got)
				}
				onlySet(key+" at "+strconv.Itoa(v), v)
				if audio, err := r.fake.Audio(); err != nil || audio.Volume != v {
					t.Errorf("volume = %d, %v, want %d", audio.Volume, err, v)
				}
				time.Sleep(time.Second)
			}
		}

		// 13 slides within one second pass the rate limit.
		start := time.Now()
		var sent []int
		for i := range 13 {
			wantOK(t, slide(full, sliders[0], value(strconv.Itoa(i))))
			sent = append(sent, i)
			if i < 12 {
				time.Sleep(80 * time.Millisecond)
			}
		}
		if took := time.Since(start); took >= time.Second {
			t.Errorf("the 13 slides took %v", took)
		}
		onlySet("13 slides", sent...)
		time.Sleep(time.Second)

		// The same request ID runs once.
		const again = `{"rid":"twice","keyId":"k_slider","value":7}`
		wantOK(t, r.post(full, "/api/slide", again))
		wantOK(t, r.post(full, "/api/slide", again))
		onlySet("a repeated request", 7)

		for _, rest := range []string{
			"", value("null"), value("-1"), value("101"), value("1000000"), value("40.5"), value("1e1"),
			value(`"40"`), value("true"), value("[40]"), value("999999999999999999999"), `,"volume":40`,
		} {
			time.Sleep(100 * time.Millisecond)
			wantError(t, slide(full, sliders[0], rest), http.StatusBadRequest, "invalid", "The request isn't valid")
		}
		onlySet("values that are refused")

		// Only a slider, whatever the key would do if it were pressed.
		for _, key := range others {
			time.Sleep(100 * time.Millisecond)
			wantError(t, slide(full, key, value("40")), http.StatusBadRequest, "invalid", "This key isn't a slider")
		}
		onlySet("other keys")
		for _, key := range []string{"", "nope", "k_slider "} {
			wantError(t, slide(full, key, value("40")), http.StatusNotFound, "notfound", "This key no longer exists")
		}
		onlySet("unknown keys")

		for name, may := range rightSets() {
			if slices.Contains(may, model.MayKeys) {
				continue
			}
			d := r.addPhone(name, may...)
			for _, key := range sliders {
				wantForbidden(t, slide(d, key, value("40")))
				// The right comes before what is wrong with the value.
				wantForbidden(t, slide(d, key, value("101")))
			}
		}
		onlySet("without keys")

		// A right that is taken away counts at the next request.
		d := r.addPhone("Once", model.MayKeys)
		wantOK(t, slide(d, sliders[0], value("5")))
		onlySet("with keys alone", 5)
		if _, err := r.store.SetDeviceMay(d.id, model.List[string]{}); err != nil {
			t.Fatal(err)
		}
		wantForbidden(t, slide(d, sliders[0], value("6")))
		onlySet("after keys was taken")

		for failure, message := range map[error]string{
			platform.ErrNoVolume:    "No volume control",
			errors.New("no answer"): "",
		} {
			time.Sleep(time.Second)
			r.fake.Fail("SetVolume", failure)
			wantError(t, slide(full, sliders[0], value("40")), http.StatusInternalServerError, "failed", message)
			onlySet("a failure", 40)
		}

		// Only a slider of the layout: once the key is gone, its ID does nothing.
		saved, rev := r.store.Config()
		for i := range saved.Profiles {
			for j := range saved.Profiles[i].Pages {
				keys := &saved.Profiles[i].Pages[j].Keys
				*keys = slices.DeleteFunc(*keys, func(k model.Key) bool { return k.ID == "k_slider" })
			}
		}
		if _, err := r.store.SaveConfig(saved, rev); err != nil {
			t.Fatal(err)
		}
		wantError(t, slide(full, "k_slider", value("40")), http.StatusNotFound, "notfound", "This key no longer exists")
		onlySet("a removed key")
	})
}

// Rule 66: a widget of the kinds sessions, git, clock and usage makes the Mac do
// and send nothing: the state is the same with and without them, pressing one is
// refused, and the layout holds at most a project's name. A script key runs a
// command of the user's and is not of these; rules 38, 84 and 87 cover it.
func TestRule66(t *testing.T) {
	// A name that is neither the project's ID nor its folder.
	const projectName = "Shop front"
	r := newRig(t)
	s := server(t, r.phone)
	d := r.addDevice("iPhone")

	isWidget := func(k model.Key) bool {
		return strings.HasPrefix(k.Action.Type, "widget.") && k.Action.Type != model.ActWidgetScript
	}
	with, rev := r.store.Config()
	with.Projects[0].Name = projectName
	var widgets []model.Key
	for _, profile := range with.Profiles {
		for _, p := range profile.Pages {
			for _, key := range p.Keys {
				if isWidget(key) {
					widgets = append(widgets, key)
				}
			}
		}
	}
	for _, kind := range []string{model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock} {
		if !slices.ContainsFunc(widgets, func(k model.Key) bool { return k.Action.Type == kind }) {
			t.Fatalf("the fixture has no %s", kind)
		}
	}
	if !slices.ContainsFunc(widgets, func(k model.Key) bool { return k.Action.Project == with.Projects[0].ID }) {
		t.Fatal("the fixture has no widget with the first project")
	}
	// save stores a configuration and shows it, as the program does.
	save := func(c model.Config) {
		t.Helper()
		next, err := r.store.SaveConfig(c, rev)
		if err != nil {
			t.Fatal(err)
		}
		rev = next
		r.hub.SetLayout(actions.BuildLayout(c, rev, r.deps.Icons.URL))
	}
	without, _ := r.store.Config()
	without.Projects[0].Name = projectName
	for i := range without.Profiles {
		for j := range without.Profiles[i].Pages {
			keys := &without.Profiles[i].Pages[j].Keys
			*keys = slices.DeleteFunc(*keys, isWidget)
		}
	}
	// open returns a new stream with its layout and its state.
	open := func() (st *stream, layout, state string) {
		t.Helper()
		st = openStream(t, s, d)
		st.next(t) // hello
		layout, state = st.next(t).data, st.next(t).data
		st.next(t) // approvals
		st.next(t) // widgets
		return st, layout, state
	}

	save(without)
	// A state with something in it. It is sent a moment after the change.
	r.hub.Update(func(st *model.State) { st.Audio = model.AudioState{Volume: 38, HasVolume: true} })
	settled := openStream(t, s, d)
	for !strings.Contains(settled.next(t).data, `"volume":38`) {
	}
	settled.stop()
	before, _, stateWithout := open()
	save(with)
	if e := before.next(t); e.name != model.EvLayout {
		t.Errorf("after widgets were saved: event %s", e.name)
	}
	_, layoutData, stateWith := open()
	if stateWith != stateWithout {
		t.Errorf("state with widgets %s, without %s", stateWith, stateWithout)
	}

	var layout model.Layout
	if err := model.DecodeStrict(strings.NewReader(layoutData), &layout); err != nil {
		t.Fatal(err)
	}
	views := map[string]model.KeyView{}
	for _, profile := range layout.Profiles {
		for _, p := range profile.Pages {
			for _, key := range p.Keys {
				views[key.ID] = key
			}
		}
	}
	symbols := map[string]string{
		model.ActWidgetSessions: "terminal", model.ActWidgetGit: "branch", model.ActWidgetClock: "clock",
		model.ActWidgetUsage: "adjust",
	}
	for _, key := range widgets {
		got := views[key.ID]
		ref := ""
		if key.Action.Project != "" {
			ref = projectName
		}
		if key.Action.Agent != "" {
			ref = key.Action.Agent // of a usage widget
		}
		// The place is rule 64's. Beside it there is only what was typed for the
		// key and the name of its project.
		want := model.KeyView{ID: key.ID, Slot: key.Slot, Side: got.Side, W: key.W, H: key.H, Label: key.Label,
			Icon: model.IconView{Symbol: symbols[key.Action.Type]}, Kind: key.Action.Type, Ref: ref}
		if got != want {
			t.Errorf("layout: %+v, want %+v", got, want)
		}
	}
	for _, project := range with.Projects {
		if strings.Contains(layoutData, project.Path) {
			t.Error("the layout holds the folder of a project")
		}
	}

	// Pressing one is refused, with every right and with none.
	nothing := r.addPhone("Viewer")
	rid := 0
	for _, key := range widgets {
		for _, phone := range []device{d, nothing} {
			rid++
			w := r.post(phone, "/api/press", `{"rid":"w`+strconv.Itoa(rid)+`","keyId":"`+key.ID+`","held":true}`)
			wantError(t, w, http.StatusBadRequest, "invalid", "This key is handled on the phone")
			time.Sleep(40 * time.Millisecond) // within the rate limit on any machine
		}
	}
	if calls := slices.DeleteFunc(r.fake.Calls(), func(c fake.Call) bool { return c.Method == "KeepResponsive" }); len(calls) != 0 {
		t.Errorf("calls = %v", calls)
	}
	if runs := r.macros.Runs(); len(runs) != 0 {
		t.Errorf("%d macros ran", len(runs))
	}
}
