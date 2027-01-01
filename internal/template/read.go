package template

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/store"
)

// What a file is looked at for, in this order.
const (
	checkRead     = iota // it can be read
	checkTemplate        // it is a template
	checkNewer           // it is not from a newer version
	checkDamage          // it is not damaged
	checkHidden          // it holds no hidden characters
)

// readError is why a file is refused: the sentence for the page, and the first
// thing that was not right.
type readError struct {
	message string
	failed  int
}

func (e *readError) Error() string { return e.message }

func refusal(failed int, message string) error { return &readError{message, failed} }

// Why a file is refused (72.4, "Reading a file").
var (
	errTooLarge   = refusal(checkRead, "This file is too large for a template.")
	errUnreadable = refusal(checkRead, msgNotOne)
	errNotOne     = refusal(checkTemplate, msgNotOne)
	errNewer      = refusal(checkNewer, "This template needs a newer version of "+brand.Name+".")
	errDamaged    = refusal(checkDamage, "This template is damaged.")
	errHidden     = refusal(checkHidden, "This template holds hidden characters, so it isn't opened.")
)

const msgNotOne = "This isn't a template."

// damagedAt refuses a file whose place breaks a rule of the configuration.
func damagedAt(place string) error {
	return refusal(checkDamage, "This template is damaged: "+place)
}

// object is a JSON object whose names have not been judged.
type object = map[string]json.RawMessage

// item is one object of a list of the file.
type item struct {
	raw    json.RawMessage
	fields object
}

type page struct {
	item
	keys []item
}

// document is a file taken apart, before anything in it is understood.
type document struct {
	format                    int
	top                       object
	apps                      map[string]string
	projects, prompts, macros []item
	macroSteps                map[int][]item // by the index of the macro
	pages                     []page
}

// Checks says of a file that Read refused what was found right: that it can be
// read, is a template, is not from a newer version, is not damaged and holds no
// hidden characters, in this order, up to the first false. It is nil for any
// other error.
func Checks(err error) []bool {
	refused, ok := errors.AsType[*readError](err)
	if !ok {
		return nil
	}
	checks := make([]bool, refused.failed+1)
	for i := range refused.failed {
		checks[i] = true
	}
	return checks
}

// Read reads the file of a template and returns what the editor adds: with new
// IDs, and with everything switched off that can run, open or send. A file that
// is not right is refused with a reason.
func Read(text []byte) (model.TemplateParts, error) {
	var none model.TemplateParts
	d, err := open(text)
	if err != nil {
		return none, err
	}
	// A file is looked at for damage before hidden characters, and against all
	// rules of the deck, so that it is not said to be undamaged before that was
	// looked at.
	_, hidden := d.firstHidden()
	parts, err := d.parts(hidden)
	if err != nil {
		return none, err
	}
	// Nothing of parts leaves this function for such a file.
	if hidden {
		return none, errHidden
	}
	return parts, nil
}

// open checks the size, the kind and the format of a file and takes it apart.
// An unknown field at the top, in projects, prompts or a page is refused.
func open(text []byte) (*document, error) {
	if len(text) > maxBytes {
		return nil, errTooLarge
	}
	var top object
	if !utf8.Valid(text) || !json.Valid(text) {
		return nil, errUnreadable
	}
	if json.Unmarshal(text, &top) != nil {
		return nil, errNotOne
	}
	if kind, ok := str(top["kind"]); !ok || kind != fileKind {
		return nil, errNotOne
	}
	// A newer format may hold anything, so it is told apart first.
	format, err := strconv.ParseFloat(string(top["format"]), 64)
	switch {
	case format > fileFormat:
		return nil, errNewer
	case err != nil || format != fileFormat && format != oldFormat:
		return nil, errDamaged
	}
	// Of two fields of one name a reader sees the first and the program takes
	// the last.
	if twice(json.NewDecoder(bytes.NewReader(text))) || !known(top, topNames) {
		return nil, errDamaged
	}

	d := &document{format: int(format), top: top, apps: map[string]string{}, macroSteps: map[int][]item{}}
	if raw, has := top["apps"]; has && json.Unmarshal(raw, &d.apps) != nil {
		return nil, damagedAt("apps")
	}
	for _, list := range []struct {
		name  string
		into  *[]item
		names map[string]bool
	}{{"projects", &d.projects, projectNames}, {"prompts", &d.prompts, promptNames}} {
		if *list.into, err = items(top[list.name], list.name); err != nil {
			return nil, err
		}
		for _, it := range *list.into {
			if !known(it.fields, list.names) {
				return nil, errDamaged
			}
		}
	}
	if d.macros, err = items(top["macros"], "macros"); err != nil {
		return nil, err
	}
	for i, m := range d.macros {
		// The steps of a macro with a field that is not known are not looked
		// into, only searched for hidden characters if they are a list.
		steps, err := items(m.fields["steps"], fmt.Sprintf("macros[%d].steps", i))
		if err != nil && known(m.fields, macroNames) {
			return nil, err
		}
		d.macroSteps[i] = steps
	}
	pages, err := items(top["pages"], "pages")
	if err != nil {
		return nil, err
	}
	for i, p := range pages {
		if !known(p.fields, pageNames) {
			return nil, errDamaged
		}
		keys, err := items(p.fields["keys"], fmt.Sprintf("pages[%d].keys", i))
		if err != nil {
			return nil, err
		}
		d.pages = append(d.pages, page{item: p, keys: keys})
	}
	return d, nil
}

// twice reports whether an object of the next value of dec has a name twice. The
// value must be valid JSON.
func twice(dec *json.Decoder) bool {
	dec.UseNumber() // a number of any size is one token
	var walk func() bool
	walk = func() bool {
		token, err := dec.Token()
		if err != nil {
			return true
		}
		switch token {
		case json.Delim('{'):
			seen := map[any]bool{}
			for dec.More() {
				name, err := dec.Token()
				if err != nil || seen[name] {
					return true
				}
				seen[name] = true
				if walk() {
					return true
				}
			}
		case json.Delim('['):
			for dec.More() {
				if walk() {
					return true
				}
			}
		default:
			return false
		}
		_, err = dec.Token() // the closing delimiter
		return err != nil
	}
	return walk()
}

// items returns the objects of a list. One that is left out is empty.
func items(raw json.RawMessage, place string) ([]item, error) {
	if raw == nil {
		return nil, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil, damagedAt(place)
	}
	out := make([]item, len(list))
	for i, r := range list {
		out[i].raw = r
		if json.Unmarshal(r, &out[i].fields) != nil || out[i].fields == nil {
			return nil, damagedAt(fmt.Sprintf("%s[%d]", place, i))
		}
	}
	return out, nil
}

// str returns the text of a value, "" for one that is left out, and false for
// one that is no text.
func str(raw json.RawMessage) (string, bool) {
	var s string
	if raw == nil {
		return "", true
	}
	err := json.Unmarshal(raw, &s)
	return s, err == nil
}

func known(fields object, names map[string]bool) bool {
	for name := range fields {
		if !names[name] {
			return false
		}
	}
	return true
}

// knownIcon reports whether this program knows an icon: its fields, its type and
// its symbol. An empty type or symbol and what is no object are judged later.
func knownIcon(raw json.RawMessage) bool {
	var fields object
	if json.Unmarshal(raw, &fields) != nil {
		return true
	}
	if !known(fields, iconNames) {
		return false
	}
	kind, ok := str(fields["type"])
	if !ok || kind == "" {
		return true
	}
	if !knownIcons[kind] {
		return false
	}
	symbol, ok := str(fields["value"])
	return kind != model.IconSymbol || !ok || symbol == "" || slices.Contains(model.Symbols, symbol)
}

// knownOp reports whether the operation of a key or step is one that this program
// knows, or none. What is no text is judged later.
func knownOp(fields object) bool {
	op, ok := str(fields["op"])
	return !ok || op == "" || knownOps[op]
}

// decodable returns an object without its icon if that one is not known, so that
// a field of a new form in it does not stand in the way.
func decodable(it item) json.RawMessage {
	if knownIcon(it.fields["icon"]) {
		return it.raw
	}
	fields := maps.Clone(it.fields)
	delete(fields, "icon")
	raw, err := json.Marshal(fields)
	if err != nil {
		return it.raw
	}
	return raw
}

// decode reads an object whose names have been checked.
func decode(raw json.RawMessage, into any, place string) error {
	err := json.Unmarshal(raw, into)
	var wrong *json.UnmarshalTypeError
	if errors.As(err, &wrong) && wrong.Field != "" {
		return damagedAt(place + "." + wrong.Field)
	}
	if err != nil {
		return damagedAt(place)
	}
	return nil
}

// where names an item of a document: of the prompts or macros the one at i, or
// of the keys the one at j on the page at i.
type where struct {
	list string // "apps" | "prompts" | "macros" | "keys"
	i, j int
}

// firstHidden returns the first item in which something that can run or be sent
// holds a hidden character, also in a key that is left out. The names of the
// apps come last: each is also found where it is used.
func (d *document) firstHidden() (where, bool) {
	in := func(fields object, names ...string) bool {
		return slices.ContainsFunc(names, func(name string) bool {
			s, _ := str(fields[name])
			return hasHidden(s)
		})
	}
	appIcon := func(raw json.RawMessage) bool {
		var icon object
		if json.Unmarshal(raw, &icon) != nil {
			return false
		}
		kind, _ := str(icon["type"])
		return kind == model.IconApp && in(icon, "value")
	}
	for i, p := range d.prompts {
		if in(p.fields, "text") {
			return where{list: "prompts", i: i}, true
		}
	}
	for i, m := range d.macros {
		if appIcon(m.fields["icon"]) || slices.ContainsFunc(d.macroSteps[i], func(s item) bool {
			return in(s.fields, "app", "path", "url", "script", "cwd", "text", "name", "prompt")
		}) {
			return where{list: "macros", i: i}, true
		}
	}
	for i, p := range d.pages {
		for j, k := range p.keys {
			var action object
			if json.Unmarshal(k.fields["action"], &action) == nil &&
				in(action, "app", "url", "text", "name", "script", "prompt", "keys") ||
				appIcon(k.fields["icon"]) {
				return where{list: "keys", i: i, j: j}, true
			}
		}
	}
	for id, name := range d.apps {
		if hasHidden(id) || hasHidden(name) {
			return where{list: "apps"}, true
		}
	}
	return where{}, false
}

// unhidden returns c with a letter in the place of every hidden character.
func unhidden(c model.Config) model.Config {
	var walk func(any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			if !hasHidden(v) {
				return v
			}
			return strings.Map(func(r rune) rune {
				if hasHidden(string(r)) {
					return 'a'
				}
				return r
			}, v)
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		case map[string]any:
			for name := range v {
				v[name] = walk(v[name])
			}
		}
		return v
	}
	var tree any
	var out model.Config
	data, err := json.Marshal(c)
	if err != nil || json.Unmarshal(data, &tree) != nil {
		return c
	}
	if data, err = json.Marshal(walk(tree)); err != nil || json.Unmarshal(data, &out) != nil {
		return c
	}
	return out
}

// newIDs checks the IDs of a list and returns a new one for each.
func newIDs(list []item, place, prefix string) (map[string]string, []string, error) {
	byOld, inOrder := map[string]string{}, make([]string, len(list))
	for i, it := range list {
		old, ok := str(it.fields["id"])
		if !ok || !model.ValidID(old) || byOld[old] != "" {
			return nil, nil, damagedAt(fmt.Sprintf("%s[%d].id", place, i))
		}
		inOrder[i] = model.NewID(prefix)
		byOld[old] = inOrder[i]
	}
	return byOld, inOrder, nil
}

// reading is what is known while the parts are made.
type reading struct {
	d                              *document
	projects, prompts, pages       map[string]string            // ID of the file to new ID
	projectIDs, promptIDs, pageIDs []string                     // the new IDs, in file order
	macros                         map[string]string            // of the macros that are taken
	commands                       map[string]bool              // new IDs of macros with a command
	used, needed                   map[string]bool              // new IDs of projects
	apps                           map[string]string            // of what is taken
	missing                        model.List[model.MissingKey] // the keys that are left out
	symbols                        int                          // icons of what is taken that are not known
}

// parts makes what the editor adds. hidden says that the file holds a hidden
// character; the deck's rules are then looked at with a letter in its place,
// because one that a rule rejects is not damage.
func (d *document) parts(hidden bool) (model.TemplateParts, error) {
	var none model.TemplateParts
	name, ok := str(d.top["name"])
	if n := utf8.RuneCountInString(strings.TrimSpace(name)); !ok || n == 0 || n > maxName {
		return none, damagedAt("name")
	}
	note, ok := str(d.top["note"])
	if !ok || utf8.RuneCountInString(note) > maxNote {
		return none, damagedAt("note")
	}

	r := &reading{
		d: d, macros: map[string]string{}, commands: map[string]bool{},
		used: map[string]bool{}, needed: map[string]bool{}, apps: map[string]string{},
		missing: model.List[model.MissingKey]{},
	}
	var err error
	if r.projects, r.projectIDs, err = newIDs(d.projects, "projects", "pj"); err != nil {
		return none, err
	}
	if r.prompts, r.promptIDs, err = newIDs(d.prompts, "prompts", "pr"); err != nil {
		return none, err
	}
	heads := make([]item, len(d.pages))
	for i, p := range d.pages {
		heads[i] = p.item
	}
	if r.pages, r.pageIDs, err = newIDs(heads, "pages", "pg"); err != nil {
		return none, err
	}

	// What the configuration is checked with: a project is any folder.
	projects := model.List[model.Project]{}
	for i, it := range d.projects {
		var p fileProject
		if err := decode(it.raw, &p, fmt.Sprintf("projects[%d]", i)); err != nil {
			return none, err
		}
		projects = append(projects, model.Project{ID: r.projectIDs[i], Name: p.Name, Path: "/"})
	}
	prompts := model.List[model.Prompt]{}
	for i, it := range d.prompts {
		var p filePrompt
		if err := decode(it.raw, &p, fmt.Sprintf("prompts[%d]", i)); err != nil {
			return none, err
		}
		prompts = append(prompts, model.Prompt{ID: r.promptIDs[i], Name: p.Name, Text: p.Text, Off: true})
	}
	macros, macroAt, err := r.macroList()
	if err != nil {
		return none, err
	}
	pages, keyAt, err := r.pageList()
	if err != nil {
		return none, err
	}
	pageAt := make([]int, len(pages)) // the page of the file each comes from
	for i := range pageAt {
		pageAt[i] = i
	}
	if d.format == oldFormat {
		pages, pageAt, keyAt = eighteen(pages, keyAt)
	}

	c := store.DefaultConfig(nil, false)
	c.Projects, c.Prompts, c.Macros = projects, prompts, macros
	c.Profiles = model.List[model.Profile]{{ID: "template", Name: "Template", Apps: model.List[string]{}, Pages: pages}}
	if hidden {
		c = unhidden(c)
	}
	if invalid := store.Validate(c); invalid != nil {
		return none, damagedAt(filePlace(invalid.Path, macroAt, pageAt, keyAt))
	}

	parts := model.TemplateParts{
		Name: name, Note: note, Pages: pages, Macros: macros, Prompts: prompts,
		Projects: model.List[model.Hole]{}, Apps: r.apps, LeftOut: model.List[string]{},
		Missing: r.missing,
	}
	for _, p := range projects {
		if r.used[p.ID] {
			parts.Projects = append(parts.Projects, model.Hole{ID: p.ID, Name: p.Name, Needed: r.needed[p.ID]})
		}
	}
	switch n := len(r.missing); {
	case n == 1:
		parts.LeftOut = append(parts.LeftOut, "1 key needs a newer version and is left out.")
	case n > 1:
		parts.LeftOut = append(parts.LeftOut, fmt.Sprintf("%d keys need a newer version and are left out.", n))
	}
	switch {
	case r.symbols == 1:
		parts.LeftOut = append(parts.LeftOut, "1 symbol isn't known here. The usual one is shown instead.")
	case r.symbols > 1:
		parts.LeftOut = append(parts.LeftOut, fmt.Sprintf("%d symbols aren't known here. The usual ones are shown instead.", r.symbols))
	}
	return parts, nil
}

// macroList returns the macros that are taken, and for each its index in the
// file. A macro with a step, a field or an operation that is not known, or with a
// project that the file has not, is left out, and with it the keys that run it.
func (r *reading) macroList() (model.List[model.Macro], []int, error) {
	_, inOrder, err := newIDs(r.d.macros, "macros", "m")
	if err != nil {
		return nil, nil, err
	}
	macros, at := model.List[model.Macro]{}, []int{}
next:
	for i, it := range r.d.macros {
		place := fmt.Sprintf("macros[%d]", i)
		if !known(it.fields, macroNames) {
			continue
		}
		unknown := false
		for j, s := range r.d.macroSteps[i] {
			kind, ok := str(s.fields["type"])
			if !ok || kind == "" {
				return nil, nil, damagedAt(fmt.Sprintf("%s.steps[%d].type", place, j))
			}
			unknown = unknown || !knownSteps[kind] || !known(s.fields, stepNames) || !knownOp(s.fields)
		}
		if unknown {
			continue
		}
		// The steps one by one first, so that a place names the step.
		for j, s := range r.d.macroSteps[i] {
			if err := decode(s.raw, &fileStep{}, fmt.Sprintf("%s.steps[%d]", place, j)); err != nil {
				return nil, nil, err
			}
		}
		var m fileMacro
		if err := decode(decodable(it), &m, place); err != nil {
			return nil, nil, err
		}
		if m.Project != "" && r.projects[m.Project] == "" {
			continue
		}
		for _, s := range m.Steps {
			if s.Project != "" && r.projects[s.Project] == "" {
				continue next
			}
		}

		out := model.Macro{
			ID: inOrder[i], Name: m.Name, Project: r.project(m.Project, true),
			Icon: r.icon(m.Icon, it.fields["icon"]), Steps: model.List[model.Step]{}, Off: true,
		}
		for _, s := range m.Steps {
			r.app(s.App)
			r.commands[out.ID] = r.commands[out.ID] || s.Type == model.StepShell
			out.Steps = append(out.Steps, model.Step{
				Type: s.Type, Label: s.Label, TimeoutMs: s.TimeoutMs, OnError: s.OnError,
				App: s.App, Wait: s.Wait, Path: s.Path, URL: s.URL, Script: s.Script,
				Cwd: s.Cwd, Detach: s.Detach, UnlessPort: s.UnlessPort, Port: s.Port,
				Ms: s.Ms, Text: s.Text, Name: s.Name, Op: s.Op, Value: s.Value,
				Project: r.project(s.Project, true), Prompt: s.Prompt, Mode: s.Mode,
			})
		}
		macros, at = append(macros, out), append(at, i)
		old, _ := str(it.fields["id"])
		r.macros[old] = out.ID // the keys of no other macro are taken
	}
	return macros, at, nil
}

// pageList returns the pages with the keys that are taken, and for each key its
// index in the file.
func (r *reading) pageList() (model.List[model.Page], [][]int, error) {
	pages, at := model.List[model.Page]{}, [][]int{}
	for i, p := range r.d.pages {
		var head struct{ Name, Kind string }
		for _, f := range []struct {
			name string
			into *string
		}{{"name", &head.Name}, {"kind", &head.Kind}} {
			s, ok := str(p.fields[f.name])
			if !ok {
				return nil, nil, damagedAt(fmt.Sprintf("pages[%d].%s", i, f.name))
			}
			*f.into = s
		}
		out := model.Page{ID: r.pageIDs[i], Name: head.Name, Kind: head.Kind, Keys: model.List[model.Key]{}}
		indexes := []int{}
		for j, it := range p.keys {
			key, why, err := r.key(it, fmt.Sprintf("pages[%d].keys[%d]", i, j))
			if err != nil {
				return nil, nil, err
			}
			if why != "" {
				r.missing = append(r.missing, missingKey(head.Name, it, why))
				continue
			}
			out.Keys, indexes = append(out.Keys, key), append(indexes, j)
		}
		pages, at = append(pages, out), append(at, indexes)
	}
	return pages, at, nil
}

// eighteen takes the pages of a file of format 1, with 24 places, to pages of
// today, as the settings of version 12 are changed. It returns with each page the
// page of the file it comes from, and for each key its index in that page. A
// page with a size that no key has is left as it is, for Validate to refuse.
func eighteen(pages model.List[model.Page], keyAt [][]int) (model.List[model.Page], []int, [][]int) {
	used := map[string]bool{}
	for _, p := range pages {
		used[p.ID] = true
	}
	out, pageAt, at := model.List[model.Page]{}, []int{}, [][]int{}
next:
	for i, p := range pages {
		bySlot := make([]int, len(p.Keys))
		for j, k := range p.Keys {
			if p.Kind != model.PageKeys || k.W < 1 || k.W > model.MaxSpan || k.H < 1 || k.H > model.MaxSpan {
				out, pageAt, at = append(out, p), append(pageAt, i), append(at, keyAt[i])
				continue next
			}
			bySlot[j] = j
		}
		slices.SortStableFunc(bySlot, func(a, b int) int { return cmp.Compare(p.Keys[a].Slot, p.Keys[b].Slot) })
		sizes := make([]model.Size, len(bySlot))
		for n, j := range bySlot {
			sizes[n] = model.Size{W: p.Keys[j].W, H: p.Keys[j].H}
		}
		pageOf, cell := model.Rearrange(sizes)

		// The page itself keeps the order of the file; what moves is in the
		// order of the places.
		parts, indexes := []model.Page{p}, [][]int{{}}
		parts[0].Keys = model.List[model.Key]{}
		onPage, slot := make([]int, len(p.Keys)), make([]int, len(p.Keys))
		for n, j := range bySlot {
			onPage[j], slot[j] = pageOf[n], cell[n]
		}
		put := func(j int) {
			k := p.Keys[j]
			k.Slot = slot[j]
			n := onPage[j]
			parts[n].Keys, indexes[n] = append(parts[n].Keys, k), append(indexes[n], keyAt[i][j])
		}
		for j := range p.Keys {
			if onPage[j] == 0 {
				put(j)
			}
		}
		for _, j := range bySlot {
			if onPage[j] == 0 {
				continue
			}
			if onPage[j] == len(parts) {
				id, name := model.MovedPage(p.ID, p.Name, len(parts)+1, used)
				parts = append(parts, model.Page{ID: id, Name: name, Kind: p.Kind, Keys: model.List[model.Key]{}, Moved: p.ID})
				indexes = append(indexes, []int{})
			}
			put(j)
		}
		for n, part := range parts {
			out, pageAt, at = append(out, part), append(pageAt, i), append(at, indexes[n])
		}
	}
	return out, pageAt, at
}

// Why a key is left out.
const (
	whyKind   = "kind"   // its action or operation is not known
	whyField  = "field"  // it has a field that is not known
	whyMacro  = "macro"  // its macro is not taken
	whyTarget = "target" // what else it leads to is not in the file
)

// missingKey names a key that is left out of the page. A name with hidden
// characters is not shown, because it could pass for another.
func missingKey(page string, it item, why string) model.MissingKey {
	shown := func(s string) string {
		if hasHidden(s) {
			return ""
		}
		return s
	}
	label, _ := str(it.fields["label"])
	return model.MissingKey{Page: shown(page), Label: shown(label), Why: why}
}

// key returns one key, or why it is left out: by its kind or a field that is not
// known, or because what it needs is not in the file.
func (r *reading) key(it item, place string) (model.Key, string, error) {
	var none model.Key
	if !known(it.fields, keyNames) {
		return none, whyField, nil
	}
	var action object
	if json.Unmarshal(it.fields["action"], &action) != nil || action == nil {
		return none, "", damagedAt(place + ".action")
	}
	kind, ok := str(action["type"])
	if !ok || kind == "" {
		return none, "", damagedAt(place + ".action.type")
	}
	switch {
	// A template holds no profile, so the one a key leads to is never there.
	case kind == model.ActProfile:
		return none, whyTarget, nil
	// A new kind comes with new fields, so the kind is told first.
	case !knownActions[kind]:
		return none, whyKind, nil
	case !known(action, actionNames):
		return none, whyField, nil
	case !knownOp(action):
		return none, whyKind, nil
	}
	var k fileKey
	if err := decode(decodable(it), &k, place); err != nil {
		return none, "", err
	}

	a := k.Action
	out := model.Action{
		Type: a.Type, App: a.App, URL: a.URL, Macro: a.Macro, Op: a.Op, Text: a.Text,
		Name: a.Name, Page: a.Page, Project: a.Project, Prompt: a.Prompt, Mode: a.Mode,
		Agent: a.Agent, Script: a.Script, Every: a.Every, Keys: a.Keys, Enter: a.Enter,
	}
	// there replaces an ID of the file by its new one, and reports false for one
	// that the file has not. An empty one is for Validate.
	there := func(id *string, known map[string]string) bool {
		if *id == "" {
			return true
		}
		*id = known[*id]
		return *id != ""
	}
	found := true
	switch a.Type {
	case model.ActApp:
		_, found = r.d.apps[a.App]
		found = found || a.App == ""
	case model.ActInputKeys, model.ActInputText:
		_, found = r.d.apps[a.App]
		found = found || a.App == "" || a.App == model.AnyApp
	case model.ActMacro:
		found = there(&out.Macro, r.macros)
	case model.ActClaudePrompt:
		found = there(&out.Prompt, r.prompts)
	case model.ActPage:
		found = there(&out.Page, r.pages)
	case model.ActClaudeNew, model.ActWidgetGit, model.ActWidgetScript:
		found = a.Project == "" || r.projects[a.Project] != ""
	}
	switch {
	case found:
	case a.Type == model.ActMacro:
		return none, whyMacro, nil
	default:
		return none, whyTarget, nil
	}
	// The status of Git runs nothing and can do without a project.
	out.Project = r.project(a.Project, a.Type != model.ActWidgetGit)
	r.app(a.App)

	return model.Key{
		ID: model.NewID("k"), Slot: k.Slot, W: k.W, H: k.H, Label: k.Label,
		Icon: r.icon(k.Icon, it.fields["icon"]), Colour: k.Colour, Action: out,
		// A command is held, whatever the file says (72.4), and so is a text
		// that presses Return.
		Hold: k.Hold || a.Type == model.ActMacro && r.commands[out.Macro] || a.Type == model.ActInputText && a.Enter,
		Off:  !noOwnSwitch[a.Type],
	}, "", nil
}

// project returns the new ID of a project of the file and notes that it is used.
// An ID that the file has not stays as it is, for Validate to refuse.
func (r *reading) project(old string, needed bool) string {
	id := r.projects[old]
	if id == "" {
		return old
	}
	r.used[id] = true
	r.needed[id] = r.needed[id] || needed
	return id
}

// icon returns the icon of a key or macro that is taken. One that is not known
// only decorates, so the usual one is shown in its place.
func (r *reading) icon(i fileIcon, raw json.RawMessage) model.Icon {
	if !knownIcon(raw) {
		r.symbols++
		return model.Icon{Type: model.IconAuto}
	}
	if i.Type == model.IconApp {
		r.app(i.Value)
	}
	return model.Icon{Type: i.Type, Value: i.Value}
}

// app notes an app that is used, by its name in the file or else by its ID.
func (r *reading) app(id string) {
	if id == "" || id == model.AnyApp {
		return
	}
	name := r.d.apps[id]
	if name == "" {
		name = id
	}
	r.apps[id] = name
}

var (
	macroPlace = regexp.MustCompile(`^macros\[([0-9]+)\]`)
	pagePlace  = regexp.MustCompile(`^pages\[([0-9]+)\](\.keys\[([0-9]+)\])?`)
)

// filePlace turns a path of the configuration that was checked into the place in
// the file, whose lists still have what was left out and whose pages may hold
// more keys.
func filePlace(path string, macroAt, pageAt []int, keyAt [][]int) string {
	path = strings.TrimPrefix(path, "profiles[0].")
	number := func(s string) int {
		n, _ := strconv.Atoi(s)
		return n
	}
	if m := macroPlace.FindStringSubmatch(path); m != nil {
		return fmt.Sprintf("macros[%d]", macroAt[number(m[1])]) + path[len(m[0]):]
	}
	if m := pagePlace.FindStringSubmatch(path); m != nil {
		page := number(m[1])
		place := fmt.Sprintf("pages[%d]", pageAt[page])
		if m[2] != "" {
			place += fmt.Sprintf(".keys[%d]", keyAt[page][number(m[3])])
		}
		return place + path[len(m[0]):]
	}
	return path
}
