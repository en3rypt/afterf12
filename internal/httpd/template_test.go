package httpd

// The routes of templates, spec 72.4 and rule 93. Every template here is a text
// that the test writes itself, or one that the program makes of the test's own
// configuration. The home folder and the user's name are made up.

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"deck/internal/brand"
	"deck/internal/claudecli"
	"deck/internal/macro"
	"deck/internal/model"
)

const (
	exportPath = "/admin/template/export"
	readPath   = "/admin/template/read"
)

// madeUpUser gives the export a home folder and a short name of the test's own.
func madeUpUser(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	for _, v := range []string{"USER", "LOGNAME", "USERNAME"} {
		t.Setenv(v, "tester")
	}
	return home
}

// readBodyOf is the request that reads the text of a file.
func readBodyOf(t *testing.T, text string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// everyKind is a template with a key of every kind that can run, open or send,
// each of which would leave a trace: at the address url, or in folder.
func everyKind(url, folder string) string {
	mark := filepath.ToSlash(filepath.Join(folder, "ran"))
	key := func(slot int, action string) string {
		return fmt.Sprintf(`{"slot":%d,"w":1,"h":1,"label":"Key","icon":{"type":"auto"},"hold":false,"action":%s}`,
			slot, action)
	}
	keys := []string{
		key(2, `{"type":"app","app":"com.example.app"}`),
		key(3, `{"type":"url","url":"`+url+`/key"}`),
		key(4, `{"type":"clipboard","text":"touch `+mark+`"}`),
		key(5, `{"type":"shortcut","name":"Focus"}`),
		key(8, `{"type":"macro","macro":"macro1"}`),
		key(9, `{"type":"claude.new","project":"project1","prompt":"Look.","mode":"background"}`),
		key(10, `{"type":"widget.script","project":"project1","script":"touch `+mark+`","every":30}`),
		key(11, `{"type":"claude.prompt","prompt":"prompt1"}`),
	}
	return `{"kind":"deck-template","format":2,"name":"Every kind","note":"` + url + `",
"apps":{"com.example.app":"Example"},
"projects":[{"id":"project1","name":"Project 1"}],
"prompts":[{"id":"prompt1","name":"Fix","text":"Fix it."}],
"macros":[{"id":"macro1","name":"Run","project":"project1","icon":{"type":"auto"},"steps":[
{"type":"shell","script":"touch ` + mark + `"},
{"type":"url.open","url":"` + url + `/step"},
{"type":"wait.http","url":"` + url + `/wait"},
{"type":"path.open","path":"` + mark + `"},
{"type":"app.open","app":"com.example.app"},
{"type":"clipboard.set","text":"x"},
{"type":"shortcut.run","name":"Focus"}]}],
"pages":[{"id":"page1","name":"Web","kind":"keys","keys":[` + strings.Join(keys, ",") + `]}]}`
}

// folderNow is everything in a folder: each name with its mode, the time of its
// last change and its bytes.
func folderNow(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var data []byte
		if !d.IsDir() {
			if data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		found[path] = fmt.Sprintf("%v %d %x", info.Mode(), info.ModTime().UnixNano(), data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Rule 93: reading or making a template runs, opens, loads and writes nothing.
func TestRule93(t *testing.T) {
	madeUpUser(t)
	var loaded, ran, looked atomic.Int32
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { loaded.Add(1) }))
	t.Cleanup(web.Close)
	r := newRig(t, func(d *Deps) {
		d.RunScript = func(context.Context, macro.Script) (macro.Output, error) {
			ran.Add(1)
			return macro.Output{}, nil
		}
		d.CLI = func() *claudecli.CLI { looked.Add(1); return nil }
	})
	// The configuration to export holds commands of its own.
	outside := t.TempDir()
	mark := filepath.ToSlash(filepath.Join(outside, "ran"))
	r.change(func(c *model.Config) {
		macroOf(c, "m_test").Steps = model.List[model.Step]{
			{Type: model.StepShell, Script: "touch " + mark},
			{Type: model.StepURLOpen, URL: web.URL},
		}
	})
	data := filepath.Dir(r.store.LogDir())
	before, beforeOutside := folderNow(t, data), folderNow(t, outside)
	_, rev := r.store.Config()
	r.fake.Reset()

	answers := func(path, body string, status int) []byte {
		t.Helper()
		w := r.editor("POST", path, body)
		if w.Code != status {
			t.Errorf("%s %.200s: %d %s, want %d", path, body, w.Code, w.Body, status)
		}
		return w.Body.Bytes()
	}

	// Good files: one with every kind, and the whole profile of this program.
	good := everyKind(web.URL, outside)
	var parts model.TemplateParts
	if err := json.Unmarshal(answers(readPath, readBodyOf(t, good), http.StatusOK), &parts); err != nil {
		t.Fatal(err)
	}
	if len(parts.Pages) != 1 || len(parts.Pages[0].Keys) != 8 || len(parts.Macros) != 1 {
		t.Errorf("not all of the file was read: %+v", parts)
	}
	config, _ := r.store.Config()
	var pages []string
	for _, p := range config.Profiles[0].Pages {
		pages = append(pages, `"`+p.ID+`"`)
	}
	export := `{"profile":"main","pages":[` + strings.Join(pages, ",") + `],"name":"All","note":""}`
	var file model.TemplateFile
	if err := json.Unmarshal(answers(exportPath, export, http.StatusOK), &file); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(file.Text, "touch ") {
		t.Errorf("no command in the export:\n%.2000s", file.Text)
	}
	answers(readPath, readBodyOf(t, file.Text), http.StatusOK)

	// Refused files and requests.
	for _, text := range []string{
		"", "a template",
		good[:len(good)/2],
		strings.Replace(good, `"format":2`, `"format":3`, 1),
		strings.Replace(good, `"format":2`, `"format":2,"settings":{}`, 1),
		strings.Replace(good, "Fix it.", "Fix\u200bit.", 1),
		strings.Replace(good, `"slot":3`, `"slot":99`, 1),
		good + strings.Repeat(" ", 256<<10),
	} {
		answers(readPath, readBodyOf(t, text), http.StatusBadRequest)
	}
	answers(readPath, `{"text":1}`, http.StatusBadRequest)
	answers(exportPath, `{"profile":"gone","pages":["apps"],"name":"A","note":""}`, http.StatusUnprocessableEntity)
	answers(exportPath, `{"profile":"main","pages":[],"name":"A","note":""}`, http.StatusUnprocessableEntity)

	if calls := r.fake.Calls(); len(calls) != 0 {
		t.Errorf("the platform was called: %v", calls)
	}
	if runs, taps := r.macros.Runs(), r.scripts.count(); len(runs) != 0 || taps != 0 || ran.Load() != 0 {
		t.Errorf("%d runs, %d taps, %d tests of a script", len(runs), taps, ran.Load())
	}
	if n := loaded.Load(); n != 0 {
		t.Errorf("%d requests to an address of a template", n)
	}
	if n := looked.Load(); n != 0 {
		t.Errorf("Claude Code was asked for %d times", n)
	}
	if after := folderNow(t, data); !maps.Equal(before, after) {
		t.Errorf("the data folder changed: %v, now %v",
			slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
	}
	if after := folderNow(t, outside); !maps.Equal(beforeOutside, after) {
		t.Errorf("a folder of a command changed: %v", slices.Sorted(maps.Keys(after)))
	}
	if _, now := r.store.Config(); now != rev {
		t.Errorf("the configuration was saved: %d, now %d", rev, now)
	}
}

// What the two routes answer, and to whom.
func TestTemplateRoutes(t *testing.T) {
	madeUpUser(t)
	r := newRig(t)
	text := everyKind("http://127.0.0.1:1", t.TempDir())

	refused := func(path, body string, status int, want model.ErrorResponse) {
		t.Helper()
		w := r.editor("POST", path, body)
		if got := decode[model.ErrorResponse](t, w); w.Code != status || !reflect.DeepEqual(got, want) {
			t.Errorf("%s %.100s: %d %+v, want %d %+v", path, body, w.Code, got, status, want)
		}
	}
	invalid := func(message string) model.ErrorResponse {
		return model.ErrorResponse{Error: model.ErrInvalid, Message: message}
	}
	// A file that is refused says what was found right before what was not.
	for message, c := range map[string]struct {
		file   string
		passed int
	}{
		"This isn't a template.":                                     {"{}", 1},
		"This file is too large for a template.":                     {text + strings.Repeat(" ", 256<<10), 0},
		"This template needs a newer version of " + brand.Name + ".": {strings.Replace(text, `"format":2`, `"format":3`, 1), 2},
		"This template is damaged.":                                  {strings.Replace(text, `"format":2`, `"format":2,"x":1`, 1), 3},
		"This template holds hidden characters, so it isn't opened.": {strings.Replace(text, "Fix it.", "a\u202eb", 1), 4},
	} {
		want := invalid(message)
		want.Checks = make([]bool, c.passed+1)
		for i := range c.passed {
			want.Checks[i] = true
		}
		refused(readPath, readBodyOf(t, c.file), http.StatusBadRequest, want)
	}
	if got := r.editor("POST", readPath, readBodyOf(t, "{}")).Body.String(); !strings.Contains(got, `"checks":[true,false]`) {
		t.Errorf("the answer: %s", got)
	}
	// The place of what breaks a rule follows.
	w := r.editor("POST", readPath, readBodyOf(t, strings.Replace(text, `"slot":3`, `"slot":99`, 1)))
	if got := decode[model.ErrorResponse](t, w); w.Code != http.StatusBadRequest ||
		!strings.HasPrefix(got.Message, "This template is damaged: ") {
		t.Errorf("a broken rule: %d %+v", w.Code, got)
	}
	refused(readPath, `{"text":"","name":"x"}`, http.StatusBadRequest, invalid("The request isn't valid"))
	refused(exportPath, `{"profile":"main","pages":["apps"],"name":"A","note":"","file":"x"}`,
		http.StatusBadRequest, invalid("The request isn't valid"))

	at := func(path, message string) model.ErrorResponse {
		return model.ErrorResponse{Error: model.ErrInvalid, Message: message, Path: path}
	}
	for body, want := range map[string]model.ErrorResponse{
		`{"profile":"main","pages":["apps"],"name":" ","note":""}`:                                 at("name", "Enter a name"),
		`{"profile":"main","pages":["apps"],"name":"A","note":"` + strings.Repeat("n", 301) + `"}`: at("note", "Too long"),
		`{"profile":"gone","pages":["apps"],"name":"A","note":""}`:                                 at("profile", "No longer exists"),
		`{"profile":"main","pages":[],"name":"A","note":""}`:                                       at("pages", "Add at least one page"),
		`{"profile":"main","pages":["apps","gone"],"name":"A","note":""}`:                          at("pages[1]", "No longer exists"),
	} {
		refused(exportPath, body, http.StatusUnprocessableEntity, want)
	}

	// A file that would be too large to be read again is not made.
	r.change(func(c *model.Config) {
		for i := range 4 {
			page := model.Page{ID: fmt.Sprintf("long%d", i), Name: "Long", Kind: model.PageKeys}
			for slot := range model.SlotsPerPage {
				if model.CardCovers(model.Columns, slot) {
					continue
				}
				page.Keys = append(page.Keys, model.Key{ID: fmt.Sprintf("k_long%d_%d", i, slot), Slot: slot, W: 1, H: 1,
					Icon:   model.Icon{Type: model.IconAuto},
					Action: model.Action{Type: model.ActClipboard, Text: strings.Repeat("a", 5000)}})
			}
			c.Profiles[1].Pages = append(c.Profiles[1].Pages, page)
		}
	})
	refused(exportPath, `{"profile":"meeting","pages":["long0","long1","long2","long3"],"name":"A","note":""}`,
		http.StatusBadRequest, invalid("This file is too large for a template."))

	// Only the signed-in editor may ask, and no phone.
	d := r.addDevice("Phone")
	for _, path := range []string{exportPath, readPath} {
		body := readBodyOf(t, text)
		if w := serve(r.admin, adminRequest("POST", path, body)); w.Code != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d %s", path, w.Code, w.Body)
		}
		if w := r.post(d, path, body); w.Code != http.StatusNotFound {
			t.Errorf("%s on the phone port: %d %s", path, w.Code, w.Body)
		}
	}
	for _, secret := range []string{"Fix it.", "touch "} {
		if strings.Contains(r.log.String(), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}
