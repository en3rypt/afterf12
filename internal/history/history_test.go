package history

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

var start = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// base is a configuration with a page of three keys, a second page, a second
// profile and one of each stored thing. It need not pass Validate: history only
// compares.
func base() model.Config {
	auto := model.Icon{Type: model.IconAuto}
	key := func(id string, slot int, label string, a model.Action) model.Key {
		return model.Key{ID: id, Slot: slot, W: 1, H: 1, Label: label, Icon: auto, Action: a}
	}
	return model.Config{
		Version: model.ConfigVersion,
		Settings: model.Settings{Port: 47800, AdminPort: 47801,
			Look: model.LookSettings{Style: model.StyleMatte, Theme: model.ThemeGraphite}},
		Projects: model.List[model.Project]{{ID: "pj", Name: "Web", Path: "/w"}},
		Prompts:  model.List[model.Prompt]{{ID: "pr", Name: "Fix", Text: "Fix it"}},
		Reasons:  model.List[model.Reason]{{ID: "rs", Text: "Not now"}},
		Macros:   model.List[model.Macro]{{ID: "m", Name: "Start web", Icon: auto, Steps: model.List[model.Step]{}}},
		Profiles: model.List[model.Profile]{
			{ID: "main", Name: "Main", Pages: model.List[model.Page]{
				{ID: "apps", Name: "Apps", Kind: model.PageKeys, Keys: model.List[model.Key]{
					key("k1", 0, "Local site", model.Action{Type: model.ActURL, URL: "http://localhost:1"}),
					key("k2", 1, "Push", model.Action{Type: model.ActMacro, Macro: "m"}),
					key("k3", 2, "", model.Action{Type: model.ActSystem, Op: model.OpLock}),
				}},
				{ID: "music", Name: "Music", Kind: model.PageKeys, Keys: model.List[model.Key]{}},
			}},
			{ID: "work", Name: "Work", Apps: model.List[string]{"com.example.a"}, Pages: model.List[model.Page]{
				{ID: "w1", Name: "First", Kind: model.PageKeys, Keys: model.List[model.Key]{}},
			}},
		},
	}
}

// clone returns a copy that shares nothing.
func clone(c model.Config) model.Config {
	data, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	var out model.Config
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

// changed returns base with f applied.
func changed(f func(*model.Config)) model.Config {
	c := clone(base())
	f(&c)
	return c
}

func keyOf(c *model.Config, i int) *model.Key { return &c.Profiles[0].Pages[0].Keys[i] }

func pageNames(pages []Before) string {
	var names []string
	for _, p := range pages {
		made := ""
		if p.Was == nil {
			made = " (made)"
		}
		names = append(names, p.Profile+"/"+p.Page+" "+p.Name+made)
	}
	return strings.Join(names, ", ")
}

func TestSay(t *testing.T) {
	const apps = "main/apps Apps"
	newKey := model.Key{ID: "k9", Slot: 5, W: 1, H: 1, Label: "Local site", Icon: model.Icon{Type: model.IconAuto},
		Action: model.Action{Type: model.ActClipboard, Text: "x"}}
	for _, c := range []struct {
		name  string
		f     func(*model.Config)
		want  string // the sentences, joined by "; "
		only  string
		pages string
	}{
		{"nothing", func(*model.Config) {}, "", "", ""},
		{"keys listed in another order", func(c *model.Config) { slices.Reverse(c.Profiles[0].Pages[0].Keys) }, "", "", ""},
		{"key added", func(c *model.Config) {
			c.Profiles[0].Pages[0].Keys = append(c.Profiles[0].Pages[0].Keys, newKey)
		}, "Local site added", "key:k9", apps},
		{"key removed", func(c *model.Config) {
			c.Profiles[0].Pages[0].Keys = c.Profiles[0].Pages[0].Keys[1:]
		}, "Local site removed", "key:k1", apps},
		{"key moved", func(c *model.Config) { keyOf(c, 1).Slot = 9 }, "Push moved", "key:k2", apps},
		{"key to another page", func(c *model.Config) {
			pages := c.Profiles[0].Pages
			moved := pages[0].Keys[1]
			moved.Slot = 7
			pages[0].Keys = slices.Delete(pages[0].Keys, 1, 2)
			pages[1].Keys = append(pages[1].Keys, moved)
		}, "Push moved to the page Music", "key:k2", apps + ", main/music Music"},
		{"label", func(c *model.Config) { keyOf(c, 0).Label = "Docs" }, "Local site is now called Docs", "key:k1", apps},
		{"label taken away", func(c *model.Config) { keyOf(c, 0).Label = "" },
			"Local site is now called Open address", "key:k1", apps},
		{"label given", func(c *model.Config) { keyOf(c, 2).Label = "Bye" }, "System is now called Bye", "key:k3", apps},
		{"hold on", func(c *model.Config) { keyOf(c, 0).Hold = true }, "Local site now needs a hold", "key:k1", apps},
		{"wide", func(c *model.Config) { keyOf(c, 0).W = 2 }, "Local site made two wide", "key:k1", apps},
		{"high", func(c *model.Config) { keyOf(c, 0).H = 2 }, "Local site made two high", "key:k1", apps},
		{"square", func(c *model.Config) { keyOf(c, 0).W, keyOf(c, 0).H = 2, 2 }, "Local site made two by two", "key:k1", apps},
		{"off", func(c *model.Config) { keyOf(c, 0).Off = true }, "Local site was turned off", "key:k1", apps},
		{"icon", func(c *model.Config) { keyOf(c, 0).Icon = model.Icon{Type: model.IconText, Value: "a"} },
			"The icon of Local site was changed", "key:k1", apps},
		{"colour", func(c *model.Config) { keyOf(c, 0).Colour = "teal" },
			"The colour of Local site was changed", "key:k1", apps},
		{"address", func(c *model.Config) { keyOf(c, 0).Action.URL = "http://localhost:2" },
			"What Local site does was changed", "key:k1", apps},
		{"several of one key", func(c *model.Config) { keyOf(c, 0).Hold, keyOf(c, 0).Label = true, "Docs" },
			"Docs was changed", "key:k1", apps},
		{"two keys", func(c *model.Config) { keyOf(c, 0).Slot, keyOf(c, 1).Slot = 1, 0 },
			"Local site moved; Push moved", "", apps},

		{"page added with a key", func(c *model.Config) {
			c.Profiles[0].Pages = append(c.Profiles[0].Pages, model.Page{ID: "p9", Name: "Sound", Kind: model.PageKeys,
				Keys: model.List[model.Key]{newKey}})
		}, "The page Sound added", "page:p9", "main/p9 Sound (made)"},
		{"page removed with its keys", func(c *model.Config) { c.Profiles[0].Pages = c.Profiles[0].Pages[1:] },
			"The page Apps removed", "page:apps", apps},
		{"page renamed", func(c *model.Config) { c.Profiles[0].Pages[1].Name = "Sound" },
			"Music is now called Sound", "page:music", "main/music Music"},
		{"page order", func(c *model.Config) { slices.Reverse(c.Profiles[0].Pages) },
			"The order of the pages was changed", "profile:main", ""},

		{"profile added", func(c *model.Config) {
			c.Profiles = append(c.Profiles, model.Profile{ID: "pf9", Name: "Home", Pages: model.List[model.Page]{
				{ID: "h1", Name: "One", Kind: model.PageKeys, Keys: model.List[model.Key]{newKey}}}})
		}, "The profile Home added", "profile:pf9", "pf9/h1 One (made)"},
		{"profile removed", func(c *model.Config) { c.Profiles = c.Profiles[:1] },
			"The profile Work removed", "profile:work", "work/w1 First"},
		{"profile renamed", func(c *model.Config) { c.Profiles[1].Name = "Job" },
			"The profile Work is now called Job", "profile:work", ""},
		{"profile order", func(c *model.Config) { slices.Reverse(c.Profiles) },
			"The order of the profiles was changed", "", ""},
		{"apps", func(c *model.Config) { c.Profiles[1].Apps = nil }, "The apps of Work were changed", "profile:work", ""},

		{"macro added", func(c *model.Config) {
			c.Macros = append(c.Macros, model.Macro{ID: "m9", Name: "Day"})
		}, "The macro Day added", "macro:m9", ""},
		{"macro removed", func(c *model.Config) { c.Macros = nil }, "The macro Start web removed", "macro:m", ""},
		{"macro changed", func(c *model.Config) { c.Macros[0].Off = true }, "The macro Start web changed", "macro:m", ""},
		{"macro renamed", func(c *model.Config) { c.Macros[0].Name = "Go" },
			"The macro Start web is now called Go", "macro:m", ""},
		{"macro renamed and changed", func(c *model.Config) { c.Macros[0].Name, c.Macros[0].Off = "Go", true },
			"The macro Go changed", "macro:m", ""},
		{"prompt changed", func(c *model.Config) { c.Prompts[0].Text = "Other" }, "The prompt Fix changed", "prompt:pr", ""},
		{"project renamed", func(c *model.Config) { c.Projects[0].Name = "Site" },
			"The project Web is now called Site", "project:pj", ""},
		{"macro order", func(c *model.Config) {
			c.Macros = model.List[model.Macro]{{ID: "m0", Name: "Day"}, c.Macros[0]}
		}, "The macro Day added", "macro:m0", ""},
		{"reasons", func(c *model.Config) { c.Reasons[0].Text = "Later" },
			"The reasons for denying were changed", "reason:rs", ""},
		{"look", func(c *model.Config) {
			c.Settings.Look = model.LookSettings{Style: model.StyleGlass, Theme: model.ThemeMoss}
		}, "Style: Moss", "look", ""},
		{"tide", func(c *model.Config) { c.Settings.Look.Theme = model.ThemeTide },
			"Style: Tide", "look", ""},
		{"mono", func(c *model.Config) { c.Settings.Look.Theme = model.ThemeMono },
			"Style: Mono", "look", ""},

		{"a style added and worn", func(c *model.Config) {
			c.Styles = model.List[model.DeckStyle]{{ID: "st_1", Name: "Night shift", Hue: 10}}
			c.Settings.Look.Wear = "st_1"
		}, "The style Night shift added; Style: Night shift", "", ""},
		{"clock 12", func(c *model.Config) { c.Settings.Clock = model.Clock12 }, "Clock: 12-hour", "clock", ""},
		{"clock 24", func(c *model.Config) { c.Settings.Clock = model.Clock24 }, "Clock: 24-hour", "clock", ""},

		{"follow", func(c *model.Config) { c.Settings.FollowApp = true },
			"Follow the front app switched on", "settings", ""},
		{"awake", func(c *model.Config) { c.Settings.KeepAwake = true },
			"Keep the phone awake switched on", "settings", ""},
		{"git", func(c *model.Config) { c.Settings.Git.Show = true },
			"Show the Git status of sessions' folders switched on", "settings", ""},
		{"github", func(c *model.Config) { c.Settings.Git.GitHub = true },
			"Ask GitHub about pull requests switched on", "settings", ""},
		{"input", func(c *model.Config) { c.Settings.Input.On = true },
			"Let keys type and press shortcuts switched on", "settings", ""},
		{"two switches and a path", func(c *model.Config) {
			c.Settings.KeepAwake, c.Settings.FollowApp, c.Settings.Claude.ClaudePath = true, true, "/x"
		}, "Follow the front app switched on; Keep the phone awake switched on; Settings changed", "settings", ""},
		{"a port", func(c *model.Config) { c.Settings.Port = 5000 }, "Settings changed", "settings", ""},

		{"more than four", func(c *model.Config) {
			c.Macros, c.Prompts, c.Projects, c.Reasons = nil, nil, nil, nil
			c.Settings.FollowApp, c.Settings.KeepAwake = true, true
			c.Settings.Look.Theme = model.ThemePaper
		}, "The macro Start web removed; The prompt Fix removed; The project Web removed; " +
			"The reasons for denying were changed; and 3 more changes", "", ""},
		{"a long name", func(c *model.Config) { c.Macros[0].Name = strings.Repeat("é", 45) },
			"The macro Start web is now called " + strings.Repeat("é", 40), "macro:m", ""},
	} {
		what, pages, only := Changes(base(), changed(c.f))
		if got := strings.Join(what, "; "); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if only != c.only {
			t.Errorf("%s: about %q, want %q", c.name, only, c.only)
		}
		if got := pageNames(pages); got != c.pages {
			t.Errorf("%s: pages %q, want %q", c.name, got, c.pages)
		}
	}

	// A page whose moved went says nothing: its reader has only seen where its
	// keys came from.
	seen := changed(func(c *model.Config) { c.Profiles[0].Pages[1].Moved = "apps" })
	if what, pages, only := Changes(seen, base()); len(what) != 0 || len(pages) != 0 || only != "" {
		t.Errorf("moved: %q about %q, pages %q", what, only, pageNames(pages))
	}

	// The order of what is stored, and a hold that goes.
	two := changed(func(c *model.Config) {
		c.Macros = append(c.Macros, model.Macro{ID: "m9", Name: "Day"})
		c.Prompts = append(c.Prompts, model.Prompt{ID: "pr9", Name: "Test"})
		c.Projects = append(c.Projects, model.Project{ID: "pj9", Name: "Api"})
		keyOf(c, 0).Hold = true
	})
	swapped := clone(two)
	slices.Reverse(swapped.Macros)
	slices.Reverse(swapped.Prompts)
	slices.Reverse(swapped.Projects)
	what, _, only := Changes(two, swapped)
	want := "The order of the macros was changed; The order of the prompts was changed; The order of the projects was changed"
	if got := strings.Join(what, "; "); got != want || only != "" {
		t.Errorf("orders: %q about %q", got, only)
	}
	without := clone(two)
	keyOf(&without, 0).Hold = false
	if what, _, _ := Changes(two, without); strings.Join(what, "; ") != "Local site now runs with a tap" {
		t.Errorf("hold off: %q", what)
	}
}

func what(l Log) string {
	var out []string
	for _, e := range l.Entries {
		out = append(out, strings.Join(e.What, "; "))
	}
	return strings.Join(out, " | ")
}

func TestHistoryJoins(t *testing.T) {
	label := func(c model.Config, s string) model.Config {
		c = clone(c)
		keyOf(&c, 0).Label = s
		return c
	}

	// A label typed in ten saves is one entry.
	var l Log
	c := base()
	for i := range 10 {
		next := label(c, "Documentat"[:i+1])
		l.Note(c, next, "", start.Add(time.Duration(i)*time.Second))
		c = next
	}
	if len(l.Entries) != 1 || what(l) != "Local site is now called Documentat" {
		t.Fatalf("ten saves: %d entries, %q", len(l.Entries), what(l))
	}
	e := l.Entries[0]
	if e.From != model.Ms(start) || e.At != model.Ms(start.Add(9*time.Second)) || !strings.HasPrefix(e.ID, "h_") {
		t.Errorf("from %d to %d, ID %q", e.From, e.At, e.ID)
	}
	if l.Version != 1 || l.Config != model.ConfigVersion || len(e.Pages) != 1 || e.Pages[0].Was.Keys[0].Label != "Local site" {
		t.Errorf("version %d, config %d, pages %+v", l.Version, l.Config, e.Pages)
	}
	var previous model.Config
	if err := json.Unmarshal(l.Previous, &previous); err != nil || previous.Profiles[0].Pages[0].Keys[0].Label != "Local site" {
		t.Errorf("previous: %v, %s", err, l.Previous)
	}

	// An undone change is none, and its Previous goes with it.
	l.Note(c, base(), "", start.Add(10*time.Second))
	if len(l.Entries) != 0 || l.Previous != nil {
		t.Fatalf("undone: %q, previous %s", what(l), l.Previous)
	}

	// Two keys are two entries, and so is one key after a minute.
	l = Log{}
	one := label(base(), "One")
	two := clone(one)
	keyOf(&two, 1).Label = "Two"
	l.Note(base(), one, "", start)
	l.Note(one, two, "", start.Add(time.Second))
	if len(l.Entries) != 2 {
		t.Fatalf("two keys: %q", what(l))
	}
	later := clone(two)
	keyOf(&later, 1).Label = "Three"
	l.Note(two, later, "", start.Add(time.Second+time.Minute))
	if len(l.Entries) != 3 {
		t.Fatalf("after a minute: %q", what(l))
	}

	// Undone after older entries: those stay, without a Previous, and nothing
	// joins them.
	l.Note(later, two, "", start.Add(2*time.Minute))
	if len(l.Entries) != 2 || l.Previous != nil {
		t.Fatalf("undone after others: %q, previous %v", what(l), l.Previous != nil)
	}
	soon := clone(two)
	keyOf(&soon, 1).Label = "Four"
	l.Note(two, soon, "", start.Add(time.Minute))
	if len(l.Entries) != 3 {
		t.Errorf("joined an entry without its Previous: %q", what(l))
	}

	// What is named is not joined, and nothing joins it.
	l = Log{}
	l.Note(base(), one, "", start)
	l.Note(one, label(base(), "Back"), "Went back one change", start.Add(time.Second))
	l.Note(label(base(), "Back"), label(base(), "Again"), "", start.Add(2*time.Second))
	if want := "Local site is now called Back"; len(l.Entries) != 3 || string(l.Entries[1].What[0]) != "Went back one change" {
		t.Errorf("named: %q, %s", what(l), want)
	}

	// A save that changes nothing leaves the log as it was.
	before := fmt.Sprintf("%+v", l)
	l.Note(base(), base(), "Restored", start.Add(time.Hour))
	if fmt.Sprintf("%+v", l) != before {
		t.Errorf("an entry for nothing: %q", what(l))
	}
}

func TestHistoryLimits(t *testing.T) {
	// note adds the entry number i at the time at.
	note := func(l *Log, i int, at time.Time) {
		c := base()
		next := clone(c)
		keyOf(&next, 0).Label = fmt.Sprintf("n%d", i)
		l.Note(c, next, fmt.Sprintf("change %d", i), at)
	}

	var l Log
	note(&l, 0, start)
	note(&l, 1, start.Add(24*time.Hour))
	note(&l, 2, start.Add(31*24*time.Hour))
	if got := what(l); got != "change 2 | change 1" {
		t.Errorf("31 days: %q", got)
	}
	l.Trim(start.Add(62 * 24 * time.Hour))
	if len(l.Entries) != 0 || l.Previous != nil {
		t.Errorf("all too old: %q, previous %v", what(l), l.Previous != nil)
	}

	l = Log{}
	for i := range 201 {
		note(&l, i, start.Add(time.Duration(i)*time.Second))
	}
	if len(l.Entries) != 200 || l.Entries[0].What[0] != "change 200" || l.Entries[199].What[0] != "change 1" {
		t.Errorf("201 entries: %d", len(l.Entries))
	}

	// Pages of about 100 kB each: 2 MB of JSON holds fewer than 30 of them.
	big := base()
	for i := range 3 {
		keyOf(&big, i).Action = model.Action{Type: model.ActClipboard, Text: strings.Repeat("x", 33000)}
	}
	l = Log{}
	for i := range 30 {
		next := clone(big)
		keyOf(&next, 0).Label = fmt.Sprint(i)
		l.Note(big, next, fmt.Sprintf("change %d", i), start.Add(time.Duration(i)*time.Second))
	}
	data, err := json.Marshal(l)
	if err != nil || len(data) > 2<<20 || len(l.Entries) < 10 || len(l.Entries) > 25 || l.Previous == nil {
		t.Errorf("2 MB: %d bytes, %d entries, %v", len(data), len(l.Entries), err)
	}
	if l.Entries[0].What[0] != "change 29" {
		t.Errorf("not the oldest went first: %q", l.Entries[0].What)
	}

	// A configuration over 1 MB gets no history.
	huge := base()
	keyOf(&huge, 0).Action = model.Action{Type: model.ActClipboard, Text: strings.Repeat("x", 1<<20)}
	for _, pair := range [][2]model.Config{{base(), huge}, {huge, base()}} {
		l = Log{}
		note(&l, 0, start)
		l.Note(pair[0], pair[1], "", start.Add(time.Second))
		if len(l.Entries) != 0 || l.Previous != nil {
			t.Errorf("over 1 MB: %q", what(l))
		}
	}
}

// A style is named, its settings are not; the clock and the worn style are told.
func TestSayStyles(t *testing.T) {
	night := model.DeckStyle{ID: "st_1", Name: "Night shift", Hue: 10}
	with := func(styles ...model.DeckStyle) model.Config {
		return model.Config{Styles: styles, Settings: model.Settings{
			Look: model.LookSettings{Style: model.StyleGlass, Theme: model.ThemeTide},
		}}
	}
	worn := with(night)
	worn.Settings.Look.Wear = "st_1"
	changedStyle, renamed := night, night
	changedStyle.Hue, changedStyle.Gap = 20, 9
	renamed.Name = "Day shift"
	both := with(night, model.DeckStyle{ID: "st_2", Name: "Paper mint"})
	turned := with(both.Styles[1], both.Styles[0])
	clock := with(night)
	clock.Settings.Clock = model.Clock24
	for name, c := range map[string]struct {
		before, after model.Config
		want, only    string
	}{
		"added":        {with(), with(night), "The style Night shift added", "style:st_1"},
		"removed":      {with(night), with(), "The style Night shift removed", "style:st_1"},
		"changed":      {with(night), with(changedStyle), "The style Night shift changed", "style:st_1"},
		"renamed":      {with(night), with(renamed), "The style Night shift is now called Day shift", "style:st_1"},
		"order":        {both, turned, "The order of the styles was changed", ""},
		"worn":         {with(night), worn, "Style: Night shift", "look"},
		"taken off":    {worn, with(night), "Style: Tide", "look"},
		"worn removed": {worn, with(), "The style Night shift removed; Style: Tide", ""},
		"clock back":   {clock, with(night), "Clock: as the phone", "clock"},
	} {
		what, pages, only := Changes(c.before, c.after)
		if got := strings.Join(what, "; "); got != c.want || only != c.only || len(pages) != 0 {
			t.Errorf("%s: %q about %q, want %q about %q", name, got, only, c.want, c.only)
		}
	}
}
