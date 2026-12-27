package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// Each state of -input, as the editor is told it, and a press that answers as the
// program would.
func TestInput(t *testing.T) {
	const notAllowedHere = `{"error":"failed","message":"Not allowed on this Mac"}`
	const fine = `{"status":"ok"}`
	states := map[string]struct {
		want  model.InputStatus
		press string
	}{
		"off":      {model.InputStatus{Pane: "Accessibility", Stable: true, App: true}, notAllowedHere},
		"no":       {model.InputStatus{On: true, Pane: "Accessibility", Stable: true, App: true}, notAllowedHere},
		"asked":    {model.InputStatus{On: true, Asked: true, Pane: "Accessibility", Stable: true, App: true}, notAllowedHere},
		"ok":       {model.InputStatus{On: true, Allowed: true, Pane: "Accessibility", Stable: true, App: true}, fine},
		"adhoc":    {model.InputStatus{On: true, Allowed: true, Pane: "Accessibility", App: true}, fine},
		"terminal": {model.InputStatus{On: true, Pane: "Accessibility", Stable: true}, notAllowedHere},
	}
	if len(states) != len(inputStates) {
		t.Fatalf("states %q", inputStates)
	}
	for _, state := range inputStates {
		t.Run(state, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			tt := states[state]
			m, p, a := mayServers(t, model.Rights())
			m.mu.Lock()
			if err := withInput(state)(m); err != nil {
				t.Fatal(err)
			}
			m.privateStart = "on"
			m.reset()
			m.mu.Unlock()

			save := func(change func(*model.Config)) {
				t.Helper()
				m.mu.Lock()
				config := clone(m.config)
				m.mu.Unlock()
				change(&config.Config)
				body, err := json.Marshal(config)
				if err != nil {
					t.Fatal(err)
				}
				if code := adminRequest(t, "PUT", a.URL+"/admin/config", string(body), nil); code != http.StatusOK {
					t.Fatalf("save: %d", code)
				}
			}
			// Keys of the new kinds, saved as the editor does.
			save(func(c *model.Config) {
				key := func(id string, slot int, action model.Action) model.Key {
					return model.Key{ID: id, Slot: slot, W: 1, H: 1, Icon: model.Icon{Type: model.IconAuto}, Action: action}
				}
				c.Profiles[0].Pages[0].Keys = model.List[model.Key]{
					key("k_keys_in", 0, model.Action{Type: model.ActInputKeys, Keys: "cmd+p"}),
					key("k_text_in", 1, model.Action{Type: model.ActInputText, Text: "x", App: model.AnyApp}),
					key("k_play_in", 2, model.Action{Type: model.ActSystem, Op: model.OpMediaPlay}),
					key("k_far_in", 3, model.Action{Type: model.ActInputText, Text: "x", App: "com.apple.TextEdit"}),
					key("k_none_in", 4, model.Action{Type: model.ActInputKeys, Keys: "cmd+p", App: "com.example.none"}),
				}
			})
			press := func(key, want string) {
				t.Helper()
				resp := request(t, ctx, "POST", p.URL+"/api/press", `{"rid":"r","keyId":"`+key+`","held":false}`)
				data, err := io.ReadAll(resp.Body)
				if got := strings.TrimSpace(string(data)); err != nil || got != want {
					t.Errorf("%s: %d %s, want %s", key, resp.StatusCode, got, want)
				}
			}
			var status model.InputStatus
			get := func() model.InputStatus {
				t.Helper()
				if code := adminRequest(t, "GET", a.URL+"/admin/input", "", &status); code != http.StatusOK {
					t.Fatalf("GET: %d", code)
				}
				return status
			}
			if got := get(); got != tt.want {
				t.Errorf("status = %+v, want %+v", got, tt.want)
			}
			for _, key := range []string{"k_keys_in", "k_text_in", "k_play_in"} {
				press(key, tt.press)
			}
			if tt.press == fine {
				press("k_far_in", `{"error":"failed","message":"Only in TextEdit"}`)
				// An app the mock doesn't have is not named.
				press("k_none_in", `{"error":"failed","message":"App not found"}`)
			} else {
				press("k_far_in", notAllowedHere)
				press("k_none_in", notAllowedHere)
			}

			// The hello has the right to type only over an encrypted connection,
			// and there a press of such a key is refused for that.
			if hello, _, _ := stream(t, p.URL); !model.Allows(hello.Device.May, model.MayType) {
				t.Errorf("encrypted: hello has %v", hello.Device.May)
			}
			m.mu.Lock()
			m.private = "missing"
			m.mu.Unlock()
			if hello, _, _ := stream(t, p.URL); model.Allows(hello.Device.May, model.MayType) || len(hello.Device.May) != 5 {
				t.Errorf("plain: hello has %v", hello.Device.May)
			}
			press("k_keys_in", `{"error":"forbidden","message":"Needs an encrypted connection"}`)
			press("k_play_in", tt.press) // a media key needs none
			m.mu.Lock()
			m.devices[0].May = model.FullControl()
			m.mu.Unlock()
			press("k_text_in", `{"error":"forbidden","message":"Not allowed on this phone"}`)

			// The button: refused while the switch is off.
			code := adminRequest(t, "POST", a.URL+"/admin/input/ask", "", nil)
			switch {
			case state == "off" && (code != http.StatusConflict || get().Asked):
				t.Errorf("ask with the switch off: %d %+v", code, status)
			case state != "off" && (code != http.StatusOK || !get().Asked):
				t.Errorf("ask: %d %+v", code, status)
			}
			// The switch of the configuration is the one that is told.
			save(func(c *model.Config) { c.Settings.Input.On = !tt.want.On })
			if got := get(); got.On == tt.want.On {
				t.Errorf("after turning the switch: %+v", got)
			}
		})
	}

	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off", "full", "off",
		withInput("yes"))
	if err == nil || !strings.Contains(err.Error(), "-input must be") {
		t.Errorf("run = %v", err)
	}
}
