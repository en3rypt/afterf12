package history

// The sentences of the history. They name things by the names the user gave
// them. No sentence holds an address, a command, a text, a prompt, a reason or a
// folder.

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"deck/internal/model"
)

const (
	shownSentences = 4
	maxName        = 40 // letters of a name in a sentence
)

// kinds are what a key without a label is called: the names of the editor.
var kinds = map[string]string{
	model.ActApp:             "App",
	model.ActURL:             "Open address",
	model.ActMacro:           "Macro",
	model.ActSystem:          "System",
	model.ActInputKeys:       "Shortcut",
	model.ActInputText:       "Type text",
	model.ActClipboard:       "Copy text",
	model.ActShortcut:        "Run shortcut",
	model.ActPage:            "Go to page",
	model.ActProfile:         "Switch profile",
	model.ActClaudeApprovals: "Approvals",
	model.ActClaudeNew:       "New Claude session",
	model.ActClaudePrompt:    "Send prompt",
	model.ActSliderVolume:    "Volume slider",
	model.ActWidgetSessions:  "Sessions",
	model.ActWidgetGit:       "Git status",
	model.ActWidgetClock:     "Clock",
	model.ActWidgetUsage:     "Usage limits",
	model.ActWidgetScript:    "Script",
}

var themeNames = map[string]string{
	model.ThemeTide: "Tide", model.ThemeMono: "Mono", model.ThemeGraphite: "Graphite",
	model.ThemeMidnight: "Midnight", model.ThemeMoss: "Moss", model.ThemePaper: "Paper",
}

var clockNames = map[string]string{"": "as the phone", model.Clock12: "12-hour", model.Clock24: "24-hour"}

// switches are the switches of the Settings page, by the names it gives them.
var switches = []struct {
	name string
	of   func(*model.Settings) *bool
}{
	{"Follow the app in front", func(s *model.Settings) *bool { return &s.FollowApp }},
	{"Keep the phone awake", func(s *model.Settings) *bool { return &s.KeepAwake }},
	{"Show the Git status of sessions' folders", func(s *model.Settings) *bool { return &s.Git.Show }},
	{"Ask GitHub about pull requests", func(s *model.Settings) *bool { return &s.Git.GitHub }},
	{"Let keys type and press shortcuts", func(s *model.Settings) *bool { return &s.Input.On }},
}

// diff collects what differs between two configurations.
type diff struct {
	what []string
	// about holds the things that were changed, such as "key:<id>". "" stands for
	// a change that is never joined with another.
	about map[string]bool
	pages []Before
}

func (d *diff) say(about, format string, args ...any) {
	d.about[about] = true
	d.what = append(d.what, fmt.Sprintf(format, args...))
}

// Changes says what differs between two configurations: in sentences, at most
// four and then how many more; which pages differ, as they were in before; and
// the one thing it is all about, "" if it is about several.
func Changes(before, after model.Config) (what []string, pages []Before, only string) {
	d := &diff{about: map[string]bool{}}
	d.profiles(before, after)
	d.keys(before, after)
	stored(d, "macro", before.Macros, after.Macros,
		func(m model.Macro) (string, string) { return m.ID, m.Name },
		func(m model.Macro) any { m.Name = ""; return m })
	stored(d, "prompt", before.Prompts, after.Prompts,
		func(p model.Prompt) (string, string) { return p.ID, p.Name },
		func(p model.Prompt) any { p.Name = ""; return p })
	stored(d, "project", before.Projects, after.Projects,
		func(p model.Project) (string, string) { return p.ID, p.Name },
		func(p model.Project) any { p.Name = ""; return p })
	d.reasons(before.Reasons, after.Reasons)
	stored(d, "style", before.Styles, after.Styles,
		func(s model.DeckStyle) (string, string) { return s.ID, s.Name },
		func(s model.DeckStyle) any { s.Name = ""; return s })
	d.settings(before.Settings, after.Settings, after.Styles)

	if len(d.about) == 1 {
		for thing := range d.about {
			only = thing
		}
	}
	what = d.what
	if more := len(what) - shownSentences; more > 0 {
		last := "and 1 more change"
		if more > 1 {
			last = fmt.Sprintf("and %d more changes", more)
		}
		what = append(what[:shownSentences:shownSentences], last)
	}
	return what, d.pages, only
}

// short is a name as a sentence holds it.
func short(name string) string {
	r := []rune(strings.TrimSpace(name))
	return string(r[:min(len(r), maxName)])
}

// keyName is a key by its label or, without one, by its kind.
func keyName(k model.Key) string {
	if name := short(k.Label); name != "" {
		return name
	}
	if name := kinds[k.Action.Type]; name != "" {
		return name
	}
	return "Key"
}

// reordered reports whether the IDs that are in both lists come in another order.
func reordered(before, after []string) bool {
	common := func(list, other []string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(id string) bool { return !slices.Contains(other, id) })
	}
	return !slices.Equal(common(before, after), common(after, before))
}

// index returns the IDs of a list in its order, and the items by them.
func index[T any](list []T, id func(T) string) ([]string, map[string]T) {
	ids, byID := make([]string, len(list)), make(map[string]T, len(list))
	for i, item := range list {
		ids[i] = id(item)
		byID[ids[i]] = item
	}
	return ids, byID
}

// profiles says what became of the profiles and of their pages. What is in a
// profile or page that was added or removed is not listed.
func (d *diff) profiles(before, after model.Config) {
	id := func(p model.Profile) string { return p.ID }
	oldIDs, old := index(before.Profiles, id)
	newIDs, now := index(after.Profiles, id)
	for _, p := range after.Profiles {
		about := "profile:" + p.ID
		was, ok := old[p.ID]
		if !ok {
			d.say(about, "The profile %s added", short(p.Name))
			for _, page := range p.Pages {
				d.made(p.ID, page)
			}
			continue
		}
		if was.Name != p.Name {
			d.say(about, "The profile %s is now called %s", short(was.Name), short(p.Name))
		}
		if !slices.Equal(was.Apps, p.Apps) {
			d.say(about, "The apps of %s were changed", short(p.Name))
		}
		d.pagesOf(was, p)
	}
	for _, p := range before.Profiles {
		if _, ok := now[p.ID]; !ok {
			d.say("profile:"+p.ID, "The profile %s removed", short(p.Name))
			for _, page := range p.Pages {
				d.was(p.ID, page)
			}
		}
	}
	if reordered(oldIDs, newIDs) {
		d.say("", "The order of the profiles was changed")
	}
}

// pagesOf says what became of the pages of a profile that is in both.
func (d *diff) pagesOf(before, after model.Profile) {
	id := func(p model.Page) string { return p.ID }
	oldIDs, old := index(before.Pages, id)
	newIDs, now := index(after.Pages, id)
	for _, p := range after.Pages {
		about := "page:" + p.ID
		was, ok := old[p.ID]
		if !ok {
			d.say(about, "The page %s added", short(p.Name))
			d.made(after.ID, p)
			continue
		}
		if was.Name != p.Name {
			d.say(about, "%s is now called %s", short(was.Name), short(p.Name))
		}
		if was.Kind != p.Kind {
			d.say(about, "The page %s changed", short(p.Name))
		}
		if was.Name != p.Name || was.Kind != p.Kind || !sameKeys(was.Keys, p.Keys) {
			d.was(before.ID, was)
		}
	}
	for _, p := range before.Pages {
		if _, ok := now[p.ID]; !ok {
			d.say("page:"+p.ID, "The page %s removed", short(p.Name))
			d.was(before.ID, p)
		}
	}
	if reordered(oldIDs, newIDs) {
		d.say("profile:"+after.ID, "The order of the pages was changed")
	}
}

// was records a page as it was.
func (d *diff) was(profile string, p model.Page) {
	p.Keys = slices.Clone(p.Keys)
	d.pages = append(d.pages, Before{Profile: profile, Page: p.ID, Name: p.Name, Was: &p})
}

// made records a page that was not there.
func (d *diff) made(profile string, p model.Page) {
	d.pages = append(d.pages, Before{Profile: profile, Page: p.ID, Name: p.Name})
}

// sameKeys reports whether two pages have the same keys. The order in which they
// are listed shows nowhere.
func sameKeys(a, b []model.Key) bool {
	_, byID := index(a, func(k model.Key) string { return k.ID })
	return len(a) == len(b) && !slices.ContainsFunc(b, func(k model.Key) bool {
		was, ok := byID[k.ID]
		return !ok || was != k
	})
}

// placed is a key and the page it is on.
type placed struct {
	key           model.Key
	profile, page string
	pageName      string
}

// keysOf returns the keys of c in the order of the file, by their IDs, and the
// pages of c.
func keysOf(c model.Config) (list []placed, byID map[string]placed, pages map[[2]string]bool) {
	byID, pages = map[string]placed{}, map[[2]string]bool{}
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			pages[[2]string{profile.ID, page.ID}] = true
			for _, key := range page.Keys {
				p := placed{key, profile.ID, page.ID, page.Name}
				list, byID[key.ID] = append(list, p), p
			}
		}
	}
	return list, byID, pages
}

// keys says what became of the keys, one sentence for each.
func (d *diff) keys(before, after model.Config) {
	oldList, old, oldPages := keysOf(before)
	newList, now, newPages := keysOf(after)
	for _, k := range newList {
		about := "key:" + k.key.ID
		was, ok := old[k.key.ID]
		if !ok {
			if oldPages[[2]string{k.profile, k.page}] {
				d.say(about, "%s added", keyName(k.key))
			}
			continue
		}
		switch says := keyChanges(was, k); len(says) {
		case 0:
		case 1:
			d.say(about, "%s", says[0])
		default:
			d.say(about, "%s was changed", keyName(k.key))
		}
	}
	for _, k := range oldList {
		if _, ok := now[k.key.ID]; !ok && newPages[[2]string{k.profile, k.page}] {
			d.say("key:"+k.key.ID, "%s removed", keyName(k.key))
		}
	}
}

// keyChanges says each thing that became different about a key.
func keyChanges(was, is placed) []string {
	a, b := was.key, is.key
	name := keyName(b)
	var says []string
	say := func(format string, args ...any) { says = append(says, fmt.Sprintf(format, args...)) }
	switch {
	case was.profile != is.profile || was.page != is.page:
		say("%s moved to the page %s", name, short(is.pageName))
	case a.Slot != b.Slot:
		say("%s moved", name)
	}
	if a.Label != b.Label {
		say("%s is now called %s", keyName(a), name)
	}
	if a.Hold != b.Hold {
		if b.Hold {
			say("%s now needs a hold", name)
		} else {
			say("%s now runs with a tap", name)
		}
	}
	if a.W != b.W || a.H != b.H {
		size := "one place large"
		switch {
		case b.W > 1 && b.H > 1:
			size = "two by two"
		case b.W > 1:
			size = "two wide"
		case b.H > 1:
			size = "two high"
		}
		say("%s made %s", name, size)
	}
	if a.Off != b.Off {
		if b.Off {
			say("%s was turned off", name)
		} else {
			say("%s was turned on", name)
		}
	}
	if a.Icon != b.Icon {
		say("The icon of %s was changed", name)
	}
	if a.Colour != b.Colour {
		say("The colour of %s was changed", name)
	}
	if a.Action != b.Action || a.Draft != b.Draft {
		say("What %s does was changed", name)
	}
	return says
}

// stored says what became of the macros, prompts or projects. head gives the ID
// and the name of one, and rest all of it but the name.
func stored[T any](d *diff, kind string, before, after []T, head func(T) (id, name string), rest func(T) any) {
	id := func(item T) string { i, _ := head(item); return i }
	oldIDs, old := index(before, id)
	newIDs, _ := index(after, id)
	for _, item := range after {
		i, name := head(item)
		was, ok := old[i]
		if !ok {
			d.say(kind+":"+i, "The %s %s added", kind, short(name))
			continue
		}
		_, oldName := head(was)
		switch changed := !bytes.Equal(encode(rest(was)), encode(rest(item))); {
		case changed:
			d.say(kind+":"+i, "The %s %s changed", kind, short(name))
		case oldName != name:
			d.say(kind+":"+i, "The %s %s is now called %s", kind, short(oldName), short(name))
		}
	}
	for _, item := range before {
		if i, name := head(item); !slices.Contains(newIDs, i) {
			d.say(kind+":"+i, "The %s %s removed", kind, short(name))
		}
	}
	if reordered(oldIDs, newIDs) {
		d.say("", "The order of the %ss was changed", kind)
	}
}

// reasons says once that the reasons for a denial differ.
func (d *diff) reasons(before, after model.List[model.Reason]) {
	if bytes.Equal(encode(before), encode(after)) {
		return
	}
	id := func(r model.Reason) string { return r.ID }
	_, old := index(before, id)
	_, now := index(after, id)
	d.what = append(d.what, "The reasons for denying were changed")
	found := false
	for _, list := range []model.List[model.Reason]{before, after} {
		for _, r := range list {
			if old[r.ID] != now[r.ID] {
				d.about["reason:"+r.ID], found = true, true
			}
		}
	}
	if !found { // only their order
		d.about[""] = true
	}
}

// settings says what became of the look, of the clock, of the switches of the
// Settings page and of all the other settings. styles are those of after.
func (d *diff) settings(before, after model.Settings, styles []model.DeckStyle) {
	if before.Look != after.Look {
		name := themeNames[after.Look.Theme]
		if i := slices.IndexFunc(styles, func(s model.DeckStyle) bool { return s.ID == after.Look.Wear }); after.Look.Wear != "" && i >= 0 {
			name = short(styles[i].Name)
		}
		d.say("look", "Style: %s", name)
	}
	if before.Clock != after.Clock {
		d.say("clock", "Clock: %s", clockNames[after.Clock])
	}
	for _, s := range switches {
		if was, is := *s.of(&before), *s.of(&after); was != is {
			to := "off"
			if is {
				to = "on"
			}
			d.say("settings", "%s switched %s", s.name, to)
		}
	}
	// What is left once those are the same on both sides.
	before.Look, before.Clock = after.Look, after.Clock
	for _, s := range switches {
		*s.of(&before) = *s.of(&after)
	}
	if !bytes.Equal(encode(before), encode(after)) {
		d.say("settings", "Settings changed")
	}
}
