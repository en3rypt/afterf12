package template

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// The tests never see the home folder or the name of who runs them.
const (
	testHome = "/Users/standin"
	testUser = "standin"
)

func TestMain(m *testing.M) {
	for name, value := range map[string]string{
		"HOME": testHome, "USERPROFILE": testHome,
		"USER": testUser, "LOGNAME": testUser, "USERNAME": testUser,
	} {
		os.Setenv(name, value)
	}
	os.Exit(m.Run())
}

// example is a file in the form of section 72.2.
const example = `{
  "kind": "deck-template",
  "format": 2,
  "name": "Web work",
  "note": "Start, test and look after a web project.",
  "apps": {
    "com.google.Chrome": "Google Chrome"
  },
  "projects": [
    { "id": "project1", "name": "Project 1" }
  ],
  "prompts": [
    { "id": "prompt1", "name": "Fix tests", "text": "Run the test suite and fix what fails." }
  ],
  "macros": [
    {
      "id": "macro1",
      "name": "Run tests",
      "project": "project1",
      "icon": { "type": "symbol", "value": "test" },
      "steps": [
        { "type": "shell", "script": "npm test" }
      ]
    }
  ],
  "pages": [
    {
      "id": "page1",
      "name": "Web",
      "kind": "keys",
      "keys": [
        { "slot": 2, "w": 1, "h": 1, "label": "Chrome", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "app", "app": "com.google.Chrome" } },
        { "slot": 3, "w": 1, "h": 1, "label": "Tests", "icon": { "type": "auto" }, "hold": true,
          "action": { "type": "macro", "macro": "macro1" } },
        { "slot": 4, "w": 2, "h": 2, "label": "Git status", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "widget.git", "project": "project1" } },
        { "slot": 8, "w": 1, "h": 1, "label": "Commits", "icon": { "type": "auto" }, "hold": false,
          "action": { "type": "widget.script", "project": "project1", "every": 300,
            "script": "git log --since=midnight --oneline | wc -l\necho commits today" } }
      ]
    }
  ]
}`

// with returns the example with old replaced by new, once.
func with(t testing.TB, old, new string) string {
	t.Helper()
	if !strings.Contains(example, old) {
		t.Fatalf("the example has no %q", old)
	}
	return strings.Replace(example, old, new, 1)
}

// free is the nth place of a page, counted from 0, that is not the card's.
func free(n int) int {
	return []int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}[n]
}

// file1 writes a file of one page with the given keys, prompts and macros, each
// a list of objects without its brackets. The project "project1" and the app
// "com.example.app" are in it.
func file1(keys, prompts, macros string) string {
	return `{"kind":"deck-template","format":2,"name":"T","note":"",` +
		`"apps":{"com.example.app":"Example"},` +
		`"projects":[{"id":"project1","name":"Project 1"}],` +
		`"prompts":[` + prompts + `],"macros":[` + macros + `],` +
		`"pages":[{"id":"page1","name":"P","kind":"keys","keys":[` + keys + `]}]}`
}

// key1 writes a key of one cell with the given action, in the nth free place.
func key1(n int, action string) string {
	s, _ := json.Marshal(free(n))
	return `{"slot":` + string(s) + `,"w":1,"h":1,"label":"k","icon":{"type":"auto"},"hold":false,"action":` + action + `}`
}

func macro1(steps string) string {
	return `{"id":"macro1","name":"M","project":"project1","icon":{"type":"auto"},"steps":[` + steps + `]}`
}

// keyAt1 is a key of a file with a place and a size of its own.
func keyAt1(label string, slot, w, h int, action string) string {
	return fmt.Sprintf(`{"slot":%d,"w":%d,"h":%d,"label":"%s","icon":{"type":"auto"},"hold":false,"action":%s}`,
		slot, w, h, label, action)
}

// file1Pages writes a file of these pages and of nothing else.
func file1Pages(pages ...string) string {
	return `{"kind":"deck-template","format":2,"name":"T","note":"","pages":[` + strings.Join(pages, ",") + `]}`
}

// page1 writes a page of keys, each written already.
func page1(id, name string, keys ...string) string {
	return `{"id":"` + id + `","name":"` + name + `","kind":"keys","keys":[` + strings.Join(keys, ",") + `]}`
}

const prompt1 = `{"id":"prompt1","name":"P","text":"Do it"}`

func mustRead(t testing.TB, text string) model.TemplateParts {
	t.Helper()
	parts, err := Read([]byte(text))
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	return parts
}

func mustExport(t testing.TB, c model.Config, pages ...string) model.TemplateFile {
	t.Helper()
	f, err := Export(c, model.TemplateExport{Profile: c.Profiles[0].ID, Pages: pages, Name: "T"})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// config returns a valid configuration with one profile of these pages.
func config(t testing.TB, macros []model.Macro, pages ...model.Page) model.Config {
	t.Helper()
	c := store.DefaultConfig(nil, false)
	c.Projects = model.List[model.Project]{{ID: "pj", Name: "Secret", Path: testHome + "/work/secret"}}
	c.Prompts = model.List[model.Prompt]{{ID: "pr", Name: "Fix", Text: "Fix it"}}
	c.Macros = macros
	c.Profiles[0].Pages = pages
	if err := store.Validate(c); err != nil {
		t.Fatalf("the test's configuration: %v", err)
	}
	return c
}

// key returns a key of one cell in the nth free place.
func key(id string, n int, label string, a model.Action) model.Key {
	return model.Key{ID: id, Slot: free(n), W: 1, H: 1, Label: label, Icon: model.Icon{Type: model.IconAuto}, Action: a}
}

func keysPage(id string, keys ...model.Key) model.Page {
	return model.Page{ID: id, Name: id, Kind: model.PageKeys, Keys: keys}
}

// added returns an empty configuration with the parts added, as the editor adds
// them: a new profile, or pages of the one that is there, and a project of the
// user's for each place. A place that needs none is left empty if choose is
// false.
func added(parts model.TemplateParts, newProfile, choose bool) model.Config {
	c := store.DefaultConfig(nil, false)
	c.Profiles[0].Pages = model.List[model.Page]{keysPage("own")}

	projects := map[string]string{}
	for i, h := range parts.Projects {
		if !h.Needed && !choose {
			projects[h.ID] = ""
			continue
		}
		p := model.Project{ID: model.NewID("pj"), Name: h.Name, Path: "/tmp/p" + string(rune('a'+i%26))}
		projects[h.ID] = p.ID
		c.Projects = append(c.Projects, p)
	}
	put := func(id *string) {
		if *id != "" {
			*id = projects[*id]
		}
	}
	// A copy, so that parts stay as they were.
	data, err := json.Marshal(parts)
	if err != nil {
		panic(err)
	}
	var mine model.TemplateParts
	if err := json.Unmarshal(data, &mine); err != nil {
		panic(err)
	}
	for _, p := range mine.Pages {
		for i := range p.Keys {
			put(&p.Keys[i].Action.Project)
		}
	}
	for i := range mine.Macros {
		put(&mine.Macros[i].Project)
		for j := range mine.Macros[i].Steps {
			put(&mine.Macros[i].Steps[j].Project)
		}
	}
	c.Macros = append(c.Macros, mine.Macros...)
	c.Prompts = append(c.Prompts, mine.Prompts...)
	if newProfile {
		c.Profiles = append(c.Profiles, model.Profile{ID: model.NewID("pf"), Name: parts.Name, Pages: mine.Pages})
	} else {
		c.Profiles[0].Pages = append(c.Profiles[0].Pages, mine.Pages...)
	}
	return c
}
