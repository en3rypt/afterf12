package main

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// Both routes of templates answer as the program's: the file of the mock's
// pages, what such a file holds, and the refusals.
func TestTemplatesOfTheMock(t *testing.T) {
	// The home folder and the user's name are made up.
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	for _, v := range []string{"USER", "LOGNAME", "USERNAME"} {
		t.Setenv(v, "tester")
	}
	_, _, a := mayServers(t, model.FullControl())
	post := func(path, body string, status int, into any) {
		t.Helper()
		req, err := http.NewRequest("POST", a.URL+"/admin/template/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer mock")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s: %d, want %d", path, resp.StatusCode, status)
		}
		if err := model.DecodeStrict(resp.Body, into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	reading := func(text string) string {
		body, err := json.Marshal(templateText{text})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}

	var file model.TemplateFile
	post("export", `{"profile":"meeting","pages":["template"],"name":"Mock","note":""}`, http.StatusOK, &file)
	var parts model.TemplateParts
	post("read", reading(file.Text), http.StatusOK, &parts)
	if len(parts.Pages) != 1 || len(parts.Pages[0].Keys) != 8 || len(parts.Macros) != 1 || len(parts.Prompts) != 1 {
		t.Errorf("parts: %+v", parts)
	}

	var refused model.ErrorResponse
	post("read", reading("{}"), http.StatusBadRequest, &refused)
	want := model.ErrorResponse{Error: model.ErrInvalid, Message: "This isn't a template.", Checks: []bool{true, false}}
	if !reflect.DeepEqual(refused, want) {
		t.Errorf("not a template: %+v", refused)
	}
	// Longer than the limit of the other routes.
	post("read", reading(file.Text+strings.Repeat(" ", 2<<20)), http.StatusBadRequest, &refused)
	if refused.Message != "This file is too large for a template." {
		t.Errorf("too large: %+v", refused)
	}
	post("export", `{"profile":"main","pages":["gone"],"name":"Mock","note":""}`, http.StatusUnprocessableEntity, &refused)
	if refused.Path != "pages[0]" || refused.Message != "No longer exists" {
		t.Errorf("a gone page: %+v", refused)
	}
}
