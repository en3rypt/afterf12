package template

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"deck/internal/model"
	"deck/internal/store"
)

// Export makes the file of a template from the chosen pages of one profile of c,
// with what to look at before passing it on.
//
// The home folder and the short name of the user are those of the environment.
// An error is a *store.ValidationError, but for one that says that the file
// would be too large to be read again.
func Export(c model.Config, o model.TemplateExport) (model.TemplateFile, error) {
	var none model.TemplateFile
	pages, err := chosen(c, o)
	if err != nil {
		return none, err
	}

	home := homeDir()
	b := &builder{
		c: c, home: home,
		pages:    map[string]string{},
		macros:   map[string]string{},
		prompts:  map[string]string{},
		projects: map[string]string{},
		appNames: map[string]string{},
		out: file{
			Kind: fileKind, Format: fileFormat, Name: o.Name, Note: o.Note,
			Apps: map[string]string{}, Projects: []fileProject{}, Prompts: []filePrompt{},
			Macros: []fileMacro{}, Pages: []filePage{},
		},
	}
	for i, p := range pages {
		b.pages[p.ID] = fmt.Sprintf("page%d", i+1)
	}
	// The name of an app is what a key that opens it says.
	for _, p := range pages {
		for _, k := range p.Keys {
			id := k.Action.App
			if k.Action.Type == model.ActApp && b.appNames[id] == "" &&
				strings.TrimSpace(k.Label) != "" && !hasHidden(k.Label) {
				b.appNames[id] = k.Label
			}
		}
	}
	for _, p := range pages {
		page := filePage{ID: b.pages[p.ID], Name: p.Name, Kind: p.Kind, Keys: []fileKey{}}
		for _, k := range p.Keys {
			if key, ok := b.key(k); ok {
				page.Keys = append(page.Keys, key)
			}
		}
		b.out.Pages = append(b.out.Pages, page)
	}

	var text bytes.Buffer
	enc := json.NewEncoder(&text)
	enc.SetEscapeHTML(false) // the file is read by people
	enc.SetIndent("", "  ")
	if err := enc.Encode(b.out); err != nil {
		return none, err
	}
	if text.Len() > maxBytes {
		return none, errTooLarge
	}
	return model.TemplateFile{Text: text.String(), Notes: notes(text.String(), shortName(home))}, nil
}

// chosen checks o and returns its pages in the order of the profile.
func chosen(c model.Config, o model.TemplateExport) ([]model.Page, error) {
	refuse := func(path, message string) ([]model.Page, error) {
		return nil, &store.ValidationError{Path: path, Message: message}
	}
	switch {
	case strings.TrimSpace(o.Name) == "":
		return refuse("name", "Enter a name")
	case utf8.RuneCountInString(strings.TrimSpace(o.Name)) > maxName:
		return refuse("name", "Use at most 40 characters")
	case utf8.RuneCountInString(o.Note) > maxNote:
		return refuse("note", "Too long")
	}
	i := slices.IndexFunc(c.Profiles, func(p model.Profile) bool { return p.ID == o.Profile })
	if i < 0 {
		return refuse("profile", "No longer exists")
	}
	if len(o.Pages) == 0 {
		return refuse("pages", "Add at least one page")
	}
	all := c.Profiles[i].Pages
	wanted := map[string]bool{}
	for j, id := range o.Pages {
		path := fmt.Sprintf("pages[%d]", j)
		if wanted[id] {
			return refuse(path, "Used twice")
		}
		if !slices.ContainsFunc(all, func(p model.Page) bool { return p.ID == id }) {
			return refuse(path, "No longer exists")
		}
		wanted[id] = true
	}
	var pages []model.Page
	for _, p := range all {
		if wanted[p.ID] {
			pages = append(pages, p)
		}
	}
	return pages, nil
}

// builder collects the file. The maps say which ID of the configuration has
// which ID in the file.
type builder struct {
	c                                model.Config
	home                             string
	pages, macros, prompts, projects map[string]string
	appNames                         map[string]string
	out                              file
}

// key returns the key of the file, and false for a key that leads to something
// that is not in the template.
func (b *builder) key(k model.Key) (fileKey, bool) {
	a := k.Action
	out := fileKey{
		Slot: k.Slot, W: k.W, H: k.H, Label: k.Label, Hold: k.Hold,
		Action: fileAction{
			Type: a.Type, App: a.App, URL: a.URL, Op: a.Op, Text: a.Text, Name: a.Name,
			Mode: a.Mode, Agent: a.Agent, Script: a.Script, Every: a.Every,
		},
	}
	switch a.Type {
	case model.ActProfile:
		return out, false // no profile is exported
	case model.ActPage:
		if out.Action.Page = b.pages[a.Page]; out.Action.Page == "" {
			return out, false
		}
	case model.ActMacro:
		id, ok := b.macro(a.Macro)
		if !ok {
			return out, false
		}
		out.Action.Macro = id
	case model.ActClaudePrompt:
		id, ok := b.prompt(a.Prompt)
		if !ok {
			return out, false
		}
		out.Action.Prompt = id
	default:
		out.Action.Prompt = a.Prompt // claude.new: the text itself
	}
	if a.Project != "" {
		if !b.hasProject(a.Project) {
			return out, false
		}
		out.Action.Project = b.project(a.Project)
	}
	b.app(a.App)
	out.Icon = b.icon(k.Icon)
	return out, true
}

func (b *builder) icon(i model.Icon) fileIcon {
	if i.Type == model.IconApp {
		b.app(i.Value)
	}
	return fileIcon{Type: i.Type, Value: i.Value}
}

func (b *builder) app(id string) {
	if id == "" {
		return
	}
	name := b.appNames[id]
	if name == "" {
		name = id
	}
	b.out.Apps[id] = name
}

func (b *builder) hasProject(id string) bool {
	return slices.ContainsFunc(b.c.Projects, func(p model.Project) bool { return p.ID == id })
}

// project numbers a project of the configuration in the order of its first use.
func (b *builder) project(id string) string {
	if id == "" {
		return ""
	}
	if b.projects[id] == "" {
		n := len(b.out.Projects) + 1
		b.projects[id] = fmt.Sprintf("project%d", n)
		b.out.Projects = append(b.out.Projects, fileProject{ID: b.projects[id], Name: fmt.Sprintf("Project %d", n)})
	}
	return b.projects[id]
}

func (b *builder) prompt(id string) (string, bool) {
	if done := b.prompts[id]; done != "" {
		return done, true
	}
	i := slices.IndexFunc(b.c.Prompts, func(p model.Prompt) bool { return p.ID == id })
	if i < 0 {
		return "", false
	}
	p := b.c.Prompts[i]
	b.prompts[id] = fmt.Sprintf("prompt%d", len(b.out.Prompts)+1)
	b.out.Prompts = append(b.out.Prompts, filePrompt{ID: b.prompts[id], Name: p.Name, Text: p.Text})
	return b.prompts[id], true
}

func (b *builder) macro(id string) (string, bool) {
	if done := b.macros[id]; done != "" {
		return done, true
	}
	i := slices.IndexFunc(b.c.Macros, func(m model.Macro) bool { return m.ID == id })
	if i < 0 {
		return "", false
	}
	m := b.c.Macros[i]
	if m.Project != "" && !b.hasProject(m.Project) ||
		slices.ContainsFunc(m.Steps, func(s model.Step) bool { return s.Project != "" && !b.hasProject(s.Project) }) {
		return "", false
	}
	out := fileMacro{
		ID: fmt.Sprintf("macro%d", len(b.out.Macros)+1), Name: m.Name,
		Project: b.project(m.Project), Icon: b.icon(m.Icon), Steps: []fileStep{},
	}
	for _, s := range m.Steps {
		b.app(s.App)
		out.Steps = append(out.Steps, fileStep{
			Type: s.Type, Label: s.Label, TimeoutMs: s.TimeoutMs, OnError: s.OnError,
			App: s.App, Wait: s.Wait, Path: tilde(s.Path, b.home), URL: s.URL,
			Script: s.Script, Cwd: tilde(s.Cwd, b.home), Detach: s.Detach,
			UnlessPort: s.UnlessPort, Port: s.Port, Ms: s.Ms, Text: s.Text, Name: s.Name,
			Op: s.Op, Value: s.Value, Project: b.project(s.Project), Prompt: s.Prompt, Mode: s.Mode,
		})
	}
	b.macros[id] = out.ID
	b.out.Macros = append(b.out.Macros, out)
	return out.ID, true
}

// homeDir returns the home folder of the user, or "" if it is not known.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return strings.TrimRight(home, `/\`)
}

// shortName returns the user's short name, or "" if it is not known.
func shortName(home string) string {
	for _, variable := range []string{"USER", "LOGNAME", "USERNAME"} {
		if name := os.Getenv(variable); name != "" {
			return name
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Base(home)
}

// tilde writes a path in the home folder as one that starts with ~/.
func tilde(path, home string) string {
	if home == "" {
		return path
	}
	if path == home {
		return "~/"
	}
	if rest, in := strings.CutPrefix(path, home+"/"); in {
		return "~/" + rest
	}
	return path
}
