package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deck/internal/store"
	"deck/internal/style"
)

// -look made and the worked-out looks send their colours in /style.css, -styles
// sets how many styles there are and -clock how times are written.
func TestStyleFlags(t *testing.T) {
	sheet := func(phone *httptest.Server) (int, string) {
		t.Helper()
		resp, err := http.Get(phone.URL + "/style.css?x")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	for _, c := range []struct {
		look          string
		count         int
		clock         string
		styles        int
		theme, worn   string
		light, served bool
	}{
		{look: "", count: 0, styles: 0, theme: "tide"},
		{look: "mono", count: 2, styles: 2, theme: "mono"},
		{look: "made", count: 0, clock: "12", styles: 1, theme: "made", worn: "st_night", served: true},
		{look: "made", count: 12, clock: "24", styles: 12, theme: "made", worn: "st_night", served: true},
		{look: "midnight", theme: "made", served: true},
		{look: "moss", theme: "made", served: true},
		{look: "paper", theme: "made", light: true, served: true},
	} {
		m, phone := startedWith(t, withStart("", "", c.look), withStyles(c.count, c.clock, dataDir))
		config := m.config.Config
		if err := store.Validate(config); err != nil {
			t.Fatalf("-look %q -styles %d: %v", c.look, c.count, err)
		}
		for _, s := range config.Styles {
			if _, err := style.Resolve(s); err != nil {
				t.Errorf("%s: %v", s.ID, err)
			}
		}
		layout := heard(t, phone).layout
		if len(config.Styles) != c.styles || config.Settings.Look.Wear != c.worn || layout.Clock != c.clock ||
			layout.Look.Theme != c.theme || layout.Look.Light != c.light {
			t.Errorf("-look %q -styles %d: %d styles, worn %q, layout %+v, clock %q",
				c.look, c.count, len(config.Styles), config.Settings.Look.Wear, layout.Look, layout.Clock)
		}
		code, body := sheet(phone)
		if (code == http.StatusOK) != c.served || c.served && !strings.HasPrefix(body, `.dk[data-look="made"]{`) {
			t.Errorf("-look %q: /style.css %d %s", c.look, code, body)
		}
	}
	for name, option := range map[string]func(*mock) error{
		"-styles 3": withStyles(3, "", dataDir),
		"-clock 13": withStyles(0, "13", dataDir),
	} {
		if option(&mock{}) == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

// The mock answers the editor's routes of styles with the program's packages.
func TestStyleRoutesOfTheMock(t *testing.T) {
	m, _ := startedWith(t)
	s := httptest.NewServer(m.adminHandler())
	defer s.Close()
	ask := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer mock")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data)
	}
	const mine = `{"style":{"name":"x","hue":1,"tint":1,"contrast":"normal","surface":"matte","corners":1,"gap":4,"weight":500,"mark":"plate","hold":"ring"}}`
	for _, c := range []struct {
		method, path, body string
		status             int
		holds              string
	}{
		{"GET", "/admin/style", "", 200, `"max":12`},
		{"POST", "/admin/style/resolve", mine, 200, `"--ground"`},
		{"POST", "/admin/style/resolve", `{"style":{}}`, 422, `"path":"style.contrast"`},
		{"POST", "/admin/style/export", mine, 200, `"name":"x.style.json"`},
		{"POST", "/admin/style/read", `{"text":"x"}`, 400, "This isn't a style."},
		{"POST", "/admin/style/read", `{"text":"{\"kind\":\"afterf12-style\",\"format\":2}"}`, 400, "newer version"},
	} {
		code, body := ask(c.method, c.path, c.body)
		if code != c.status || !strings.Contains(body, c.holds) {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, body)
		}
	}
}
