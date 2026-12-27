package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"deck/internal/actions"
	"deck/internal/model"
)

// The mock's layout is the program's, of the configuration as it is saved.
func TestLayoutAsTheProgram(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	same := func(when string, config model.Config) {
		t.Helper()
		m.mu.Lock()
		shown := m.shown
		m.mu.Unlock()
		if want := actions.BuildLayout(config, shown.Rev, iconURL); !reflect.DeepEqual(shown, want) {
			t.Errorf("%s: layout = %+v, want %+v", when, shown, want)
		}
	}
	same("at the start", fx.config)
	if got := m.keys["k_app0"].Icon.App; got != "/icon/calendar.png" {
		t.Errorf("icon = %q", got)
	}
	// A large key and one of each new kind, with the place sideways.
	if got := m.keys["k_slider_big"]; got.W != 2 || got.H != 2 || got.Side != 2 || got.Need != model.MayKeys {
		t.Errorf("slider = %+v", got)
	}
	if got := m.keys["k_git_web"].Ref; got != "Web" {
		t.Errorf("ref = %q", got)
	}

	config := clone(fx.config)
	config.Profiles[0].Pages[0].Keys[0].ID = "k_new_id"
	if got := m.putConfig(nil, model.ConfigEnvelope{Rev: 1, Config: config}); got.status != http.StatusOK {
		t.Fatalf("save: %+v", got)
	}
	same("after a save", config)
	if _, found := m.keys["k_new_id"]; !found {
		t.Error("a saved key is not known")
	}
	m.trigger("0")
	same("after a reset", fx.config)
}

// /api/slide answers as the program does.
func TestSlide(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	const notSlider, badValue = "This key isn't a slider", "The request isn't valid"
	for _, c := range []struct {
		audio, body string
		status      int
		message     string // "" with status 200
		volume      int
		muted       bool
	}{
		{"ok", `{"rid":"r","keyId":"k_slider","value":40}`, 200, "", 40, false},
		{"muted", `{"rid":"r","keyId":"k_slider_big","value":70}`, 200, "", 70, false},
		{"muted", `{"rid":"r","keyId":"k_slider","value":0}`, 200, "", 0, true},
		{"none", `{"rid":"r","keyId":"k_slider","value":40}`, 500, "No volume control", 100, false},
		{"ok", `{"rid":"r","keyId":"k_slider"}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_slider","value":null}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_slider","value":101}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_slider","value":-1}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_slider","value":4.5}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_slider","value":1,"extra":1}`, 400, badValue, 38, false},
		{"ok", `{"rid":"r","keyId":"k_clock","value":40}`, 400, notSlider, 38, false},
		{"ok", `{"rid":"r","keyId":"k_volup","value":40}`, 400, notSlider, 38, false},
		{"ok", `{"rid":"r","keyId":"k_none","value":40}`, 404, "This key no longer exists", 38, false},
	} {
		m := newMock(fx, webDir)
		if err := withAudio(c.audio, 0)(m); err != nil {
			t.Fatal(err)
		}
		m.reset()
		s := httptest.NewServer(m.phoneHandler())
		resp := request(t, context.Background(), "POST", s.URL+"/api/slide", c.body)
		answer, err := io.ReadAll(resp.Body)
		s.Close()
		if err != nil {
			t.Fatal(err)
		}
		var got model.ErrorResponse
		if resp.StatusCode != http.StatusOK {
			if err := json.Unmarshal(answer, &got); err != nil {
				t.Fatal(err)
			}
		}
		if resp.StatusCode != c.status || got.Message != c.message {
			t.Errorf("%s %s: %d %s", c.audio, c.body, resp.StatusCode, answer)
		}
		if audio := m.state.Audio; audio.Volume != c.volume || audio.Muted != c.muted || audio.HasVolume != (c.audio != "none") {
			t.Errorf("%s %s: audio = %+v", c.audio, c.body, audio)
		}
	}

	m := newMock(fx, webDir)
	for _, c := range []struct {
		audio string
		lag   int
	}{{"loud", 0}, {"", 0}, {"ok", -1}} {
		if err := withAudio(c.audio, c.lag)(m); err == nil {
			t.Errorf("-audio %q -lag %d were taken", c.audio, c.lag)
		}
	}
}

// With -lag the state changes at once and the answer comes later.
func TestSlideLag(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	const lag = 400 * time.Millisecond
	m := newMock(fx, webDir)
	m.lag = lag
	s := httptest.NewServer(m.phoneHandler())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(func() { cancel(); s.Close() })

	events := request(t, ctx, "GET", s.URL+"/api/events", "")
	lines := bufio.NewScanner(events.Body)
	lines.Buffer(nil, 1<<20)
	volume := func(want string) {
		t.Helper()
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), "data: ") && strings.Contains(lines.Text(), want) {
				return
			}
		}
		t.Fatalf("no state with %s: %v", want, lines.Err())
	}
	volume(`"volume":38`)
	start := time.Now()
	resp := request(t, ctx, "POST", s.URL+"/api/slide", `{"rid":"r","keyId":"k_slider","value":55}`)
	if took := time.Since(start); resp.StatusCode != http.StatusOK || took < lag {
		t.Errorf("status %d after %v", resp.StatusCode, took)
	}
	volume(`"volume":55`)
}
