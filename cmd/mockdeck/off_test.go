package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// The mock refuses what is switched off as the program does, and says so in its
// layout.
func TestOff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	m, p, a := mayServers(t, model.FullControl())

	// Switched off and on again by saves, as the editor does it.
	turn := func(off bool) {
		t.Helper()
		m.mu.Lock()
		config := clone(m.config)
		m.mu.Unlock()
		c := &config.Config
		for _, profile := range c.Profiles {
			for _, page := range profile.Pages {
				for j, k := range page.Keys {
					switch k.ID {
					case "k_app0", "k_script", "k_slider":
						page.Keys[j].Off = off
					}
				}
			}
		}
		c.Macros[1].Off = off  // m_test, of k_test
		c.Prompts[0].Off = off // pr_test, of k_prompt
		body, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		if code := adminRequest(t, "PUT", a.URL+"/admin/config", string(body), nil); code != http.StatusOK {
			t.Fatalf("save: %d", code)
		}
	}
	press := func(path, body string) (int, string) {
		t.Helper()
		resp := request(t, ctx, "POST", p.URL+path, body)
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, strings.TrimSpace(string(data))
	}
	const answer = `{"error":"conflict","message":"Turn this on in the editor first"}`
	refused := func(what string, code int, body string) {
		t.Helper()
		if code != http.StatusConflict || body != answer {
			t.Errorf("%s: %d %s", what, code, body)
		}
	}

	// The keys that are off and the number of prompts listed.
	shown := func() (off []string, prompts int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		for id, k := range m.keys {
			if k.Off {
				off = append(off, id)
			}
		}
		slices.Sort(off)
		return off, len(m.shown.Prompts)
	}
	offBefore, listedBefore := shown() // what the fixtures hold switched off

	next := widgetsStream(t, ctx, p.URL)
	if v := next().Items["k_script"]; v.At == 0 {
		t.Fatalf("before: %+v", v)
	}
	turn(true)
	if v := next().Items["k_script"]; v.At != 0 || len(v.Lines) != 0 {
		t.Errorf("an off script shows %+v", v)
	}

	off, listed := shown()
	want := append([]string{"k_app0", "k_prompt", "k_script", "k_slider", "k_test"}, offBefore...)
	slices.Sort(want)
	if !slices.Equal(off, want) {
		t.Errorf("off: %v, want %v", off, want)
	}
	if listed != listedBefore-1 {
		t.Errorf("%d prompts listed, want %d", listed, listedBefore-1)
	}

	for i, key := range []string{"k_app0", "k_test", "k_prompt", "k_script"} {
		code, body := press("/api/press", `{"rid":"`+string(rune('a'+i))+`","keyId":"`+key+`","held":false}`)
		refused(key, code, body)
	}
	code, body := press("/api/slide", `{"rid":"s","keyId":"k_slider","value":10}`)
	refused("slide", code, body)
	for _, op := range []string{"prompt", "follow"} {
		code, body = press("/api/session",
			`{"rid":"`+op+`","sessionId":"s_2","op":"`+op+`","promptId":"pr_test","held":true}`)
		refused(op, code, body)
	}
	var answered model.ErrorResponse
	code = adminRequest(t, "POST", a.URL+"/admin/macro/run", `{"macroId":"m_test"}`, &answered)
	if code != http.StatusConflict || answered.Message != "Turn this on in the editor first" {
		t.Errorf("the editor's run: %d %+v", code, answered)
	}

	turn(false)
	for i, key := range []string{"k_app0", "k_test", "k_script"} {
		code, body := press("/api/press", `{"rid":"on`+string(rune('a'+i))+`","keyId":"`+key+`","held":false}`)
		if code != http.StatusOK {
			t.Errorf("%s turned on: %d %s", key, code, body)
		}
	}
	for next().Items["k_script"].At == 0 { // turned on, it shows something again
	}
}

// The page "From a template" has a switched-off key of each kind of 72.3.
func TestPageFromATemplate(t *testing.T) {
	m, _, _ := mayServers(t, model.FullControl())
	var kinds []string
	for id, key := range m.keys {
		if strings.HasPrefix(id, "k_off_") {
			if !key.Off {
				t.Errorf("%s is on", id)
			}
			kinds = append(kinds, key.Kind)
		}
	}
	slices.Sort(kinds)
	want := []string{model.ActApp, model.ActClaudeNew, model.ActClaudePrompt, model.ActClipboard,
		model.ActMacro, model.ActShortcut, model.ActURL, model.ActWidgetScript}
	slices.Sort(want)
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds %v, want %v", kinds, want)
	}
}
