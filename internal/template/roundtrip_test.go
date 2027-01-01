package template

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/internal/model"
	"deck/internal/store"
)

// meaning writes pages out with what their keys lead to in place of the IDs, so
// that two sets of pages can be compared without IDs, projects and off. Projects
// are numbered as they come.
func meaning(t *testing.T, pages []model.Page, macros []model.Macro, prompts []model.Prompt) string {
	t.Helper()
	projects := map[string]string{}
	project := func(id *string) {
		if *id == "" {
			return
		}
		if projects[*id] == "" {
			projects[*id] = "#" + strconv.Itoa(len(projects)+1)
		}
		*id = projects[*id]
	}
	type key struct {
		model.Key
		Macro  *model.Macro
		Prompt *model.Prompt
	}
	type page struct {
		Name, Kind string
		Keys       []key
	}
	var out []page
	for _, p := range pages {
		to := page{Name: p.Name, Kind: p.Kind}
		for _, k := range p.Keys {
			k.ID, k.Off = "", false
			project(&k.Action.Project)
			e := key{Key: k}
			switch k.Action.Type {
			case model.ActPage:
				i := slices.IndexFunc(pages, func(p model.Page) bool { return p.ID == k.Action.Page })
				if i < 0 {
					t.Fatalf("a key to no page: %+v", k)
				}
				e.Action.Page = strconv.Itoa(i)
			case model.ActMacro:
				i := slices.IndexFunc(macros, func(m model.Macro) bool { return m.ID == k.Action.Macro })
				if i < 0 {
					t.Fatalf("a key to no macro: %+v", k)
				}
				m := macros[i]
				m.ID, m.Off = "", false
				project(&m.Project)
				m.Steps = slices.Clone(m.Steps)
				for j := range m.Steps {
					project(&m.Steps[j].Project)
				}
				e.Macro, e.Action.Macro = &m, ""
			case model.ActClaudePrompt:
				i := slices.IndexFunc(prompts, func(p model.Prompt) bool { return p.ID == k.Action.Prompt })
				if i < 0 {
					t.Fatalf("a key to no prompt: %+v", k)
				}
				p := prompts[i]
				p.ID, p.Off = "", false
				e.Prompt, e.Action.Prompt = &p, ""
			}
			to.Keys = append(to.Keys, e)
		}
		out = append(out, to)
	}
	data, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func all(t *testing.T) model.Config {
	t.Helper()
	yes := true
	var steps model.List[model.Step]
	for _, kind := range slices.Sorted(maps.Keys(stepKinds)) {
		var s model.Step
		if err := json.Unmarshal([]byte(stepKinds[kind]), &s); err != nil {
			t.Fatal(err)
		}
		if s.Project != "" {
			s.Project = "pj2"
		}
		steps = append(steps, s)
	}
	steps = append(steps,
		model.Step{Type: model.StepShell, Label: "all of it", TimeoutMs: 5000, OnError: model.OnErrorContinue,
			Script: "echo '<a> & \"b\"'\n\techo ${x}", Cwd: "${project.path}/sub", Detach: true, UnlessPort: 3000},
		model.Step{Type: model.StepSystem, Op: model.OpMicMute, Value: &yes},
		model.Step{Type: model.StepPathOpen, Path: "/opt/x", App: "com.example.editor"},
	)
	sized := func(k model.Key, slot, w, h int) model.Key { k.Slot, k.W, k.H = slot, w, h; return k }
	chrome := key("a", 0, "Chrome", model.Action{Type: model.ActApp, App: "com.google.Chrome"})
	chrome.Icon = model.Icon{Type: model.IconApp, Value: "com.example.iconed"}
	held := key("b", 1, "Macro ⚙️", model.Action{Type: model.ActMacro, Macro: "m1"})
	held.Hold = true
	again := held
	again.ID, again.Slot, again.Icon = "c", free(2), model.Icon{Type: model.IconText, Value: "ab"}
	again.Colour = "teal"
	quiet := key("d", 3, "", model.Action{Type: model.ActMacro, Macro: "m2"})
	quiet.Icon = model.Icon{Type: model.IconSymbol, Value: "mic"}

	c := store.DefaultConfig(nil, false)
	c.Projects = model.List[model.Project]{
		{ID: "pj1", Name: "One", Path: "/one"}, {ID: "pj2", Name: "Two", Path: "/two"},
	}
	c.Prompts = model.List[model.Prompt]{{ID: "pr1", Name: "Fix", Text: "Fix it\nplease"}}
	c.Macros = model.List[model.Macro]{
		{ID: "m1", Name: "All", Project: "pj1", Icon: model.Icon{Type: model.IconApp, Value: "com.example.macro"}, Steps: steps},
		{ID: "m2", Name: "No command", Icon: model.Icon{Type: model.IconAuto},
			Steps: model.List[model.Step]{{Type: model.StepDelay, Ms: 1}}},
	}
	c.Profiles[0].Pages = model.List[model.Page]{
		{ID: "one", Name: "One", Kind: model.PageKeys, Keys: model.List[model.Key]{
			chrome, held, again, quiet,
			key("e", 4, "u", model.Action{Type: model.ActURL, URL: "https://example.com/?a=1&b=2"}),
			key("f", 5, "s", model.Action{Type: model.ActSystem, Op: model.OpLock}),
			key("g", 6, "c", model.Action{Type: model.ActClipboard, Text: "text"}),
			key("h", 7, "sh", model.Action{Type: model.ActShortcut, Name: "Do it"}),
			key("i", 8, "to two", model.Action{Type: model.ActPage, Page: "two"}),
			key("j", 9, "a", model.Action{Type: model.ActClaudeApprovals}),
			key("k", 10, "new", model.Action{Type: model.ActClaudeNew, Project: "pj2", Mode: model.ModeBackground, Prompt: "go"}),
			key("l", 11, "p", model.Action{Type: model.ActClaudePrompt, Prompt: "pr1"}),
			key("q", 12, "use", model.Action{Type: model.ActWidgetUsage, Agent: model.SourceCodex}),
			key("r", 13, "script", model.Action{Type: model.ActWidgetScript, Script: "date", Every: 3600, Project: "pj2"}),
		}},
		{ID: "wide", Name: "Wide", Kind: model.PageKeys, Keys: model.List[model.Key]{
			sized(key("m", 0, "vol", model.Action{Type: model.ActSliderVolume}), 2, 1, 2),
			sized(key("n", 0, "sessions", model.Action{Type: model.ActWidgetSessions}), 3, 2, 2),
			sized(key("o", 0, "git", model.Action{Type: model.ActWidgetGit, Project: "pj1"}), 5, 1, 2),
			sized(key("p", 0, "clock", model.Action{Type: model.ActWidgetClock}), 12, 2, 1),
		}},
		{ID: "two", Name: "Two", Kind: model.PageKeys, Keys: model.List[model.Key]{
			key("s", 0, "back", model.Action{Type: model.ActPage, Page: "one"}),
			key("t", 1, "", model.Action{Type: model.ActWidgetGit}),
		}},
		{ID: "three", Name: "Sessions", Kind: model.PageSessions},
	}
	if err := store.Validate(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExportAndImportAgain(t *testing.T) {
	c := all(t)
	// The pages come in the order of the profile, however they are chosen.
	f := mustExport(t, c, "three", "wide", "one", "two")
	if !strings.HasSuffix(f.Text, "}\n") || !strings.Contains(f.Text, "\n  \"kind\": \"deck-template\",\n  \"format\": 2,") {
		t.Errorf("not indented by two:\n%s", f.Text)
	}
	if !strings.Contains(f.Text, `echo '<a> & \"b\"'`) {
		t.Errorf("a command is not readable:\n%s", f.Text)
	}
	parts := mustRead(t, f.Text)
	want := meaning(t, c.Profiles[0].Pages, c.Macros, c.Prompts)
	if got := meaning(t, parts.Pages, parts.Macros, parts.Prompts); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if parts.Name != "T" || parts.Note != "" || len(parts.LeftOut) != 0 || len(parts.Macros) != 2 || len(parts.Prompts) != 1 {
		t.Errorf("%+v", parts)
	}
	wantApps := map[string]string{
		"com.google.Chrome":  "Chrome", // the label of the key that opens it
		"com.example.iconed": "com.example.iconed", "com.example.macro": "com.example.macro",
		"com.example.app": "com.example.app", "com.example.editor": "com.example.editor",
	}
	if !maps.Equal(parts.Apps, wantApps) {
		t.Errorf("apps %v", parts.Apps)
	}

	// Every ID is new, and none of the file's or of the configuration's.
	var ids []string
	for _, p := range parts.Pages {
		ids = append(ids, p.ID)
		for _, k := range p.Keys {
			ids = append(ids, k.ID)
		}
	}
	for _, m := range parts.Macros {
		ids = append(ids, m.ID)
	}
	for _, p := range parts.Prompts {
		ids = append(ids, p.ID)
	}
	for _, p := range parts.Projects {
		ids = append(ids, p.ID)
	}
	again := mustRead(t, f.Text)
	for _, id := range ids {
		if len(id) < 17 || !model.ValidID(id) || again.Pages[0].ID == id {
			t.Errorf("the ID %q", id)
		}
	}
	slices.Sort(ids)
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		t.Errorf("IDs used twice: %v", ids)
	}

	want2 := []model.Hole{{Name: "Project 1", Needed: true}, {Name: "Project 2", Needed: true}}
	for i := range parts.Projects {
		parts.Projects[i].ID = ""
	}
	if !slices.Equal(parts.Projects, want2) {
		t.Errorf("projects %+v", parts.Projects)
	}

	// Added as the editor adds them, the result holds.
	parts = mustRead(t, f.Text)
	for _, newProfile := range []bool{true, false} {
		if err := store.Validate(added(parts, newProfile, true)); err != nil {
			t.Error(err)
		}
	}
}

func TestExample(t *testing.T) {
	parts := mustRead(t, example)
	keys := parts.Pages[0].Keys
	if parts.Name != "Web work" || len(keys) != 4 || len(parts.LeftOut) != 0 {
		t.Fatalf("%+v", parts)
	}
	if parts.Apps["com.google.Chrome"] != "Google Chrome" || len(parts.Apps) != 1 {
		t.Errorf("apps %v", parts.Apps)
	}
	hole := parts.Projects[0]
	if len(parts.Projects) != 1 || hole.Name != "Project 1" || !hole.Needed ||
		parts.Macros[0].Project != hole.ID || keys[2].Action.Project != hole.ID || keys[3].Action.Project != hole.ID {
		t.Errorf("projects %+v", parts.Projects)
	}
	if err := store.Validate(added(parts, true, true)); err != nil {
		t.Error(err)
	}
}

// A place is needed where a macro or a command runs in it, and not for the
// status of Git alone.
func TestNeeded(t *testing.T) {
	for _, c := range []struct {
		action string
		needed bool
	}{
		{`{"type":"widget.git","project":"project1"}`, false},
		{`{"type":"widget.script","project":"project1","script":"date"}`, true},
		{`{"type":"claude.new","project":"project1","mode":"terminal"}`, true},
	} {
		parts := mustRead(t, file1(key1(0, c.action), "", ""))
		if len(parts.Projects) != 1 || parts.Projects[0].Needed != c.needed {
			t.Errorf("%s: %+v", c.action, parts.Projects)
		}
		if err := store.Validate(added(parts, true, false)); err != nil {
			t.Errorf("%s: %v", c.action, err)
		}
	}
	// Needed by one key is needed.
	parts := mustRead(t, file1(key1(0, `{"type":"widget.script","project":"project1","script":"date"}`)+","+
		key1(1, `{"type":"widget.git","project":"project1"}`), "", ""))
	if !parts.Projects[0].Needed {
		t.Errorf("%+v", parts.Projects)
	}
	// A project that nothing uses is not asked for.
	if parts := mustRead(t, file1("", "", "")); len(parts.Projects) != 0 {
		t.Errorf("%+v", parts.Projects)
	}
}

// A macro with a command sets "Hold to run" on its keys, whatever the file says;
// no other key is changed.
func TestHoldForCommands(t *testing.T) {
	for _, c := range []struct {
		step string
		hold bool
	}{
		{stepKinds[model.StepShell], true},
		{stepKinds[model.StepDelay], false},
		{stepKinds[model.StepShortcut], false},
	} {
		parts := mustRead(t, file1(key1(0, `{"type":"macro","macro":"macro1"}`)+","+
			key1(1, `{"type":"widget.script","script":"date"}`), "", macro1(c.step)))
		keys := parts.Pages[0].Keys
		if keys[0].Hold != c.hold || keys[1].Hold {
			t.Errorf("%s: hold %v and %v", c.step, keys[0].Hold, keys[1].Hold)
		}
	}
}

// Keys that lead to a page or a profile that is not exported are left out of the
// file, and with them what only they use.
func TestExportLeavesOut(t *testing.T) {
	c := config(t, []model.Macro{{ID: "m", Name: "M", Icon: model.Icon{Type: model.IconAuto}}},
		keysPage("one",
			key("k1", 0, "other page", model.Action{Type: model.ActPage, Page: "two"}),
			key("k2", 1, "profile", model.Action{Type: model.ActProfile, Profile: "main"}),
			key("k3", 2, "stays", model.Action{Type: model.ActSystem, Op: model.OpLock}),
		),
		keysPage("two",
			key("k4", 0, "not chosen", model.Action{Type: model.ActMacro, Macro: "m"}),
			key("k5", 1, "not chosen", model.Action{Type: model.ActClaudePrompt, Prompt: "pr"}),
			key("k6", 2, "not chosen", model.Action{Type: model.ActApp, App: "com.example.other"}),
		))
	f := mustExport(t, c, "one")
	parts := mustRead(t, f.Text)
	if len(parts.Pages) != 1 || len(parts.Pages[0].Keys) != 1 || parts.Pages[0].Keys[0].Label != "stays" ||
		len(parts.Macros) != 0 || len(parts.Prompts) != 0 || len(parts.Apps) != 0 || len(parts.LeftOut) != 0 {
		t.Errorf("%s", f.Text)
	}
	for _, empty := range []string{`"apps": {}`, `"projects": []`, `"prompts": []`, `"macros": []`} {
		if !strings.Contains(f.Text, empty) {
			t.Errorf("no %s in\n%s", empty, f.Text)
		}
	}
}

// An app's name is not taken from a label that a template couldn't be opened
// with.
func TestAppNames(t *testing.T) {
	c := config(t, nil, keysPage("p",
		key("k1", 0, "a\u200db", model.Action{Type: model.ActApp, App: "com.example.a"}),
		key("k2", 1, "", model.Action{Type: model.ActApp, App: "com.example.b"}),
		key("k3", 2, "Bee", model.Action{Type: model.ActApp, App: "com.example.b"}),
		key("k4", 3, "Later", model.Action{Type: model.ActApp, App: "com.example.b"}),
		key("k5", 4, "👨\u200d💻", model.Action{Type: model.ActApp, App: "com.example.c"}),
	))
	parts := mustRead(t, mustExport(t, c, "p").Text)
	want := map[string]string{"com.example.a": "com.example.a", "com.example.b": "Bee", "com.example.c": "👨\u200d💻"}
	if !maps.Equal(parts.Apps, want) {
		t.Errorf("%v", parts.Apps)
	}
	if label := parts.Pages[0].Keys[0].Label; label != "a\u200db" {
		t.Errorf("a label is changed: %q", label)
	}
}

func TestExportRefuses(t *testing.T) {
	c := config(t, nil, keysPage("p"), keysPage("q"))
	good := model.TemplateExport{Profile: "main", Pages: model.List[string]{"p"}, Name: strings.Repeat("é", 40), Note: strings.Repeat("é", 300)}
	if f, err := Export(c, good); err != nil {
		t.Errorf("%v %+v", err, f)
	} else {
		mustRead(t, f.Text)
	}
	for _, x := range []struct {
		change        func(*model.TemplateExport)
		path, message string
	}{
		{func(o *model.TemplateExport) { o.Name = "  " }, "name", "Enter a name"},
		{func(o *model.TemplateExport) { o.Name += "x" }, "name", "Use at most 40 characters"},
		{func(o *model.TemplateExport) { o.Note += "x" }, "note", "Too long"},
		{func(o *model.TemplateExport) { o.Profile = "nope" }, "profile", "No longer exists"},
		{func(o *model.TemplateExport) { o.Pages = nil }, "pages", "Add at least one page"},
		{func(o *model.TemplateExport) { o.Pages = model.List[string]{"p", "nope"} }, "pages[1]", "No longer exists"},
		{func(o *model.TemplateExport) { o.Pages = model.List[string]{"p", "p"} }, "pages[1]", "Used twice"},
	} {
		o := good
		x.change(&o)
		f, err := Export(c, o)
		var invalid *store.ValidationError
		if !errors.As(err, &invalid) || invalid.Path != x.path || invalid.Message != x.message || f.Text != "" {
			t.Errorf("%s %s: %v", x.path, x.message, err)
		}
	}

	// A file that couldn't be read again is not made.
	text := strings.Repeat("x", 100000)
	large := config(t, nil, keysPage("p",
		key("k1", 0, "", model.Action{Type: model.ActClipboard, Text: text}),
		key("k2", 1, "", model.Action{Type: model.ActClipboard, Text: text}),
		key("k3", 2, "", model.Action{Type: model.ActClipboard, Text: text}),
	))
	f, err := Export(large, model.TemplateExport{Profile: "main", Pages: model.List[string]{"p"}, Name: "T"})
	if err == nil || err.Error() != tooLarge || f.Text != "" {
		t.Errorf("%v, %d bytes", err, len(f.Text))
	}
}

// A key's colour goes into a file and comes back.
func TestColourOutAndIn(t *testing.T) {
	k := key("k1", 0, "Lock", model.Action{Type: model.ActSystem, Op: model.OpLock})
	k.Colour = "pink"
	f := mustExport(t, config(t, nil, keysPage("p", k)), "p")
	if !strings.Contains(f.Text, `"colour": "pink"`) {
		t.Errorf("the file:\n%s", f.Text)
	}
	if got := mustRead(t, f.Text).Pages[0].Keys[0].Colour; got != "pink" {
		t.Errorf("colour %q", got)
	}
}
