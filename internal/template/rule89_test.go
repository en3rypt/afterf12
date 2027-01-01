package template

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
	"deck/internal/style"
)

// What of each type of the configuration goes into a template. A new field fails
// TestRule89 until it is put on one side.
var decided = []struct {
	value   any
	in, out []string
}{
	{model.Action{},
		[]string{"Type", "App", "URL", "Macro", "Op", "Text", "Name", "Page", "Project", "Prompt", "Mode", "Agent", "Script", "Every",
			"Keys", "Enter"},
		[]string{"Profile"}},
	{model.Step{},
		[]string{"Type", "Label", "TimeoutMs", "OnError", "App", "Wait", "Path", "URL", "Script", "Cwd", "Detach",
			"UnlessPort", "Port", "Ms", "Text", "Name", "Op", "Value", "Project", "Prompt", "Mode"},
		nil},
	{model.Key{}, []string{"Slot", "W", "H", "Label", "Icon", "Colour", "Hold", "Action"}, []string{"ID", "Off", "Draft"}},
	{model.Icon{}, []string{"Type", "Value"}, nil},
	{model.Macro{}, []string{"Name", "Project", "Icon", "Steps"}, []string{"ID", "Off"}},
	{model.Prompt{}, []string{"Name", "Text"}, []string{"ID", "Off"}},
	{model.Page{}, []string{"Name", "Kind", "Keys"}, []string{"ID", "Moved"}},
	{model.Project{}, nil, []string{"ID", "Name", "Path"}},
	{model.Profile{}, []string{"Pages"}, []string{"ID", "Name", "Apps"}},
	{model.Config{}, []string{"Prompts", "Profiles", "Macros"}, []string{"Version", "Settings", "Projects", "Reasons", "Styles"}},
}

// marked sets every field of the struct at v that can hold something, each to a
// value of its own, and returns what the file must show for each.
func marked(t *testing.T, v any) map[string]string {
	t.Helper()
	s := reflect.ValueOf(v).Elem()
	want := map[string]string{}
	for i := range s.NumField() {
		f, name := s.Field(i), s.Type().Field(i).Name
		switch {
		case f.Kind() == reflect.String:
			f.SetString("value-of-" + name)
			want[name] = `"value-of-` + name + `"`
		case f.Kind() == reflect.Int:
			f.SetInt(int64(7000 + i))
			data, _ := json.Marshal(7000 + i)
			want[name] = string(data)
		case f.Kind() == reflect.Bool:
			f.SetBool(true)
			want[name] = "true"
		case f.Type() == reflect.TypeFor[*bool]():
			yes := true
			f.Set(reflect.ValueOf(&yes))
			want[name] = "true"
		default:
			t.Fatalf("%T: what the field %s holds must be looked at", v, name)
		}
	}
	return want
}

// hasAll fails unless the object holds what want says, under the JSON names of
// the type, and nothing of the fields that stay.
func hasAll(t *testing.T, got map[string]any, typ reflect.Type, want map[string]string, in, out []string) {
	t.Helper()
	for _, name := range in {
		field, _ := typ.FieldByName(name)
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		data, _ := json.Marshal(got[tag])
		if string(data) != want[name] {
			t.Errorf("%s.%s: the file has %s, want %s", typ.Name(), name, data, want[name])
		}
	}
	for _, name := range out {
		field, _ := typ.FieldByName(name)
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if _, has := got[tag]; has {
			t.Errorf("%s.%s is in the file", typ.Name(), name)
		}
	}
}

func decodeFile(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func objects(v any) []map[string]any {
	var out []map[string]any
	for _, o := range v.([]any) {
		out = append(out, o.(map[string]any))
	}
	return out
}

func TestRule89(t *testing.T) {
	for _, d := range decided {
		typ := reflect.TypeOf(d.value)
		var fields []string
		for _, f := range reflect.VisibleFields(typ) {
			fields = append(fields, f.Name)
		}
		both := slices.Concat(d.in, d.out)
		slices.Sort(fields)
		slices.Sort(both)
		if !slices.Equal(fields, both) {
			t.Errorf("%s has the fields %v, decided are %v", typ.Name(), fields, both)
		}
	}

	t.Run("every field of a step and of an action", func(t *testing.T) {
		var step model.Step
		wantStep := marked(t, &step)
		var action model.Action
		wantAction := marked(t, &action)
		c := store.DefaultConfig(nil, false)
		// Export copies what is there; it does not judge it.
		c.Projects = model.List[model.Project]{{ID: step.Project, Name: "Secret", Path: "/secret"}} // the action's too
		c.Macros = model.List[model.Macro]{{ID: "m", Name: "M", Steps: model.List[model.Step]{step}}}
		action.Type = model.ActClaudeNew
		c.Profiles[0].Pages = model.List[model.Page]{keysPage("p",
			key("k1", 0, "", action),
			key("k2", 1, "", model.Action{Type: model.ActMacro, Macro: "m"}),
		)}
		text := mustExport(t, c, "p").Text
		doc := decodeFile(t, text)

		wantStep["Project"] = `"project1"`
		hasAll(t, objects(objects(doc["macros"])[0]["steps"])[0], reflect.TypeFor[model.Step](), wantStep, decided[1].in, decided[1].out)

		// Macro and page are references: their own keys show them below.
		wantAction["Type"], wantAction["Project"] = `"claude.new"`, `"project1"`
		in := slices.DeleteFunc(slices.Clone(decided[0].in), func(n string) bool { return n == "Macro" || n == "Page" })
		out := append(slices.Clone(decided[0].out), "Macro", "Page")
		got := objects(objects(doc["pages"])[0]["keys"])[0]["action"].(map[string]any)
		hasAll(t, got, reflect.TypeFor[model.Action](), wantAction, in, out)
		if strings.Contains(text, "value-of-Profile") {
			t.Error("the profile of a key is in the file")
		}
	})

	t.Run("nothing else", func(t *testing.T) {
		project := model.Project{ID: "mark-pj", Name: "MARK project", Path: testHome + "/MARK-folder"}
		c := store.DefaultConfig(nil, false)
		c.Settings.ExtraHosts = model.List[string]{"mark-host"}
		c.Settings.Claude.ClaudePath = "/MARK-claude"
		c.Projects = model.List[model.Project]{project, {ID: "mark-pj2", Name: "MARK unused", Path: "/MARK-unused"}}
		c.Prompts = model.List[model.Prompt]{
			{ID: "mark-pr", Name: "Fix", Text: "Fix it", Off: true},
			{ID: "mark-pr2", Name: "MARK prompt", Text: "MARK unused prompt"},
		}
		c.Reasons = model.List[model.Reason]{{ID: "mark-rs", Text: "MARK reason"}}
		mine := style.Looks()[0].Style // a style is no part of a template
		mine.ID, mine.Name = "st_mark", "MARK style"
		c.Styles, c.Settings.Look.Wear = model.List[model.DeckStyle]{mine}, mine.ID
		c.Macros = model.List[model.Macro]{
			{ID: "mark-m", Name: "Open", Project: "mark-pj", Icon: model.Icon{Type: model.IconAuto}, Off: true,
				Steps: model.List[model.Step]{
					{Type: model.StepPathOpen, Path: testHome + "/notes.txt"},
					{Type: model.StepPathOpen, Path: testHome},
					{Type: model.StepShell, Script: "make", Cwd: testHome + "/work"},
					{Type: model.StepClaudeNew, Project: "mark-pj", Mode: model.ModeTerminal},
				}},
			{ID: "mark-m2", Name: "MARK macro", Icon: model.Icon{Type: model.IconAuto},
				Steps: model.List[model.Step]{{Type: model.StepShell, Script: "echo MARK"}}},
		}
		off := func(k model.Key) model.Key { k.Off = true; return k }
		c.Profiles = model.List[model.Profile]{
			{ID: "mark-pf", Name: "MARK profile", Apps: model.List[string]{"com.mark.follow"}, Pages: model.List[model.Page]{
				keysPage("mark-page",
					off(key("mark-k1", 0, "Run", model.Action{Type: model.ActMacro, Macro: "mark-m"})),
					off(key("mark-k2", 1, "Ask", model.Action{Type: model.ActClaudePrompt, Prompt: "mark-pr"})),
					off(key("mark-k3", 2, "Git", model.Action{Type: model.ActWidgetGit, Project: "mark-pj"})),
					key("mark-k4", 3, "MARK leads to a page", model.Action{Type: model.ActPage, Page: "mark-other"}),
					key("mark-k5", 4, "MARK leads to a profile", model.Action{Type: model.ActProfile, Profile: "mark-pf2"}),
				),
				keysPage("mark-other", key("mark-k6", 0, "MARK", model.Action{Type: model.ActURL, URL: "https://mark.example"})),
			}},
			{ID: "mark-pf2", Name: "MARK profile", Pages: model.List[model.Page]{
				keysPage("mark-page3", key("mark-k7", 0, "MARK", model.Action{Type: model.ActURL, URL: "https://mark.example"})),
			}},
		}
		// The pages have their IDs for names, which do go.
		c.Profiles[0].Pages[0].Name = "Shown"
		c.Profiles[0].Pages[0].Moved = "mark-other"
		c.Profiles[0].Pages[0].Keys[0].Colour = "violet"
		if err := store.Validate(c); err != nil {
			t.Fatal(err)
		}
		before, _ := json.Marshal(c)
		text := mustExport(t, c, "mark-page").Text
		if after, _ := json.Marshal(c); string(after) != string(before) {
			t.Error("the configuration was changed")
		}

		for _, never := range []string{"mark", testHome, testUser, `"off"`, `"version"`, `"settings"`, `"moved"`, "secret"} {
			if strings.Contains(strings.ToLower(text), strings.ToLower(never)) {
				t.Errorf("%q is in the file:\n%s", never, text)
			}
		}
		for _, has := range []string{`"~/notes.txt"`, `"~/"`, `"cwd": "~/work"`, `"Project 1"`, `"colour": "violet"`} {
			if !strings.Contains(text, has) {
				t.Errorf("%s is not in the file:\n%s", has, text)
			}
		}

		// Every object of the file has the fields of 72.2 and no other.
		doc := decodeFile(t, text)
		only := func(what string, o map[string]any, names ...string) {
			t.Helper()
			for _, name := range slices.Sorted(maps.Keys(o)) {
				if !slices.Contains(names, name) {
					t.Errorf("%s has %q", what, name)
				}
			}
		}
		only("the file", doc, "kind", "format", "name", "note", "apps", "projects", "prompts", "macros", "pages")
		for _, p := range objects(doc["projects"]) {
			only("a project", p, "id", "name")
		}
		for _, p := range objects(doc["prompts"]) {
			only("a prompt", p, "id", "name", "text")
		}
		for _, m := range objects(doc["macros"]) {
			only("a macro", m, "id", "name", "project", "icon", "steps")
		}
		for _, p := range objects(doc["pages"]) {
			only("a page", p, "id", "name", "kind", "keys")
			for _, k := range objects(p["keys"]) {
				only("a key", k, "slot", "w", "h", "label", "icon", "colour", "hold", "action")
			}
		}
	})
}
