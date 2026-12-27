package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

// widgetsStream opens a stream of the mock and returns what reads its next
// widgets event.
func widgetsStream(t *testing.T, ctx context.Context, url string) func() model.Widgets {
	t.Helper()
	resp := request(t, ctx, "GET", url+"/api/events", "")
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	return func() model.Widgets {
		t.Helper()
		name := ""
		for lines.Scan() {
			if v, found := strings.CutPrefix(lines.Text(), "event: "); found {
				name = v
			} else if data, found := strings.CutPrefix(lines.Text(), "data: "); found && name == model.EvWidgets {
				var w model.Widgets
				if err := model.DecodeStrict(strings.NewReader(data), &w); err != nil {
					t.Fatal(err)
				}
				return w
			}
		}
		t.Fatalf("no widgets event: %v", lines.Err())
		return model.Widgets{}
	}
}

// The page "Scripts" has a key of every size, and what each state shows.
func TestScriptStates(t *testing.T) {
	ids := []string{"k_script", "k_script_big", "k_script_high", "k_script_hold", "k_script_wide"}
	for _, state := range scriptStates {
		t.Run(state, func(t *testing.T) {
			m := flagged(t, withScript(state))
			sizes := map[[2]int]bool{}
			for _, id := range ids {
				key := m.keys[id]
				if key.Kind != model.ActWidgetScript || key.Need != model.MayMacros {
					t.Fatalf("%s: %+v", id, key)
				}
				sizes[[2]int{key.W, key.H}] = true
			}
			if len(sizes) != 4 {
				t.Errorf("sizes: %v", sizes)
			}
			s := httptest.NewServer(m.phoneHandler())
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			t.Cleanup(func() { cancel(); s.Close() })
			w := widgetsStream(t, ctx, s.URL)()
			if len(w.Items) != len(ids)+1 { // and the switched-off one of "From a template"
				t.Fatalf("items = %+v", w.Items)
			}
			v := w.Items["k_script_big"]
			age := time.Since(time.UnixMilli(v.At))
			switch state {
			case "ok", "slow":
				if v.Lines[0] != "42%" || v.State != "ok" || v.Value == nil || v.Error != "" || age > time.Minute {
					t.Errorf("view = %+v", v)
				}
			case "bad":
				if v.State != "bad" || v.Error != "" {
					t.Errorf("view = %+v", v)
				}
			case "old":
				if age < 2*time.Hour || v.Error != "" {
					t.Errorf("view = %+v", v)
				}
			case "failed":
				if v.Error != "Exit code 1" || v.Lines[0] != "42%" || v.At == 0 {
					t.Errorf("view = %+v", v)
				}
			case "long":
				if len(v.Lines) != 6 || len(v.Lines[1]) != 80 || strings.Contains(v.Lines[1], " ") {
					t.Errorf("view = %+v", v)
				}
			case "empty":
				if len(v.Lines) != 0 || v.At != 0 {
					t.Errorf("view = %+v", v)
				}
			}
		})
	}
	if err := withScript("none")(flagged(t)); err == nil {
		t.Error("-script none was taken")
	}
}

// A tap runs for a while and changes the content; the right and the hold are
// asked as by the program.
func TestScriptTap(t *testing.T) {
	m := flagged(t)
	m.tapRun = 2 * time.Second
	s := httptest.NewServer(m.phoneHandler())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(func() { cancel(); s.Close() })
	next := widgetsStream(t, ctx, s.URL)
	next()
	press := func(body string) (int, string) {
		t.Helper()
		resp := request(t, ctx, "POST", s.URL+"/api/press", body)
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, strings.TrimSpace(string(data))
	}
	if code, body := press(`{"rid":"1","keyId":"k_script_hold","held":false}`); code != http.StatusConflict {
		t.Errorf("not held: %d %s", code, body)
	}
	if code, body := press(`{"rid":"2","keyId":"k_script","held":false}`); code != http.StatusOK ||
		body != `{"status":"started"}` {
		t.Errorf("tap: %d %s", code, body)
	}
	if _, body := press(`{"rid":"3","keyId":"k_script","held":false}`); body != `{"status":"busy"}` {
		t.Errorf("second tap: %s", body)
	}
	if v := next().Items["k_script"]; !v.Running || v.Lines[0] != "42%" {
		t.Errorf("while it runs: %+v", v)
	}
	if v := next().Items["k_script"]; v.Running || v.Lines[0] != "43%" {
		t.Errorf("after it: %+v", v)
	}
	// A reset forgets what the taps changed.
	m.trigger("0")
	if v := next().Items["k_script"]; v.Running || v.Lines[0] != "42%" {
		t.Errorf("after a reset: %+v", v)
	}
}

// Without macros a phone gets no items.
func TestScriptRight(t *testing.T) {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	m.mayStart = model.List[string]{model.MayKeys}
	m.reset()
	s := httptest.NewServer(m.phoneHandler())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(func() { cancel(); s.Close() })
	if w := widgetsStream(t, ctx, s.URL)(); w.Items == nil || len(w.Items) != 0 {
		t.Errorf("items = %+v", w.Items)
	}
	resp := request(t, ctx, "POST", s.URL+"/api/press", `{"rid":"1","keyId":"k_script","held":false}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("press: %d", resp.StatusCode)
	}
}

// The editor's test answers with prepared outputs, one at a time.
func TestScriptTestOfTheMock(t *testing.T) {
	for _, state := range scriptStates {
		m := flagged(t, withScript(state))
		m.slowRun = time.Millisecond
		s := httptest.NewServer(m.adminHandler())
		req, err := http.NewRequest("POST", s.URL+"/admin/script/test", strings.NewReader(`{"script":"date"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer mock")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var got scriptTested
		err = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		s.Close()
		if err != nil || resp.StatusCode != http.StatusOK || got.ExitCode == nil {
			t.Fatalf("%s: %d %+v %v", state, resp.StatusCode, got, err)
		}
		switch state {
		case "failed":
			if *got.ExitCode != 1 || got.View.Error != "Exit code 1" || len(got.Err) == 0 {
				t.Errorf("%s: %+v", state, got)
			}
		case "empty":
			if !slices.Equal(got.View.Lines, model.List[string]{"Done"}) || len(got.Out) != 0 {
				t.Errorf("%s: %+v", state, got)
			}
		default:
			if *got.ExitCode != 0 || got.View.Error != "" || got.View.At == 0 || len(got.Out) == 0 {
				t.Errorf("%s: %+v", state, got)
			}
		}
	}

	m := flagged(t)
	m.script.testing = true
	for body, want := range map[string]string{
		`{"script":"date"}`:                  "A test is still running",
		`{"script":""}`:                      "Enter a script",
		`{"script":"date","project":"nope"}`: "This project no longer exists",
	} {
		var req scriptTest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		got, isError := m.testScript(nil, req).body.(model.ErrorResponse)
		if !isError || got.Message != want {
			t.Errorf("%s: %+v", body, got)
		}
	}
}
