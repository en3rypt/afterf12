package store

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"deck/internal/model"
	"deck/internal/style"
)

// The messages of a ValidationError.
const (
	msgBadID              = "Not a valid ID"
	msgUsedTwice          = "Used twice"
	msgNoName             = "Enter a name"
	msgLong               = "Use at most 40 characters"
	msgPortRange          = "Choose a port from 1024 to 65535"
	msgPortsDiffer        = "Ports must differ"
	msgUnknownValue       = "Unknown value"
	msgBadHost            = "Not a valid host name"
	msgFullPath           = "Enter a full path"
	msgNoPrompt           = "Enter the prompt"
	msgTooLong            = "Too long"
	msgDash               = "Can't start with a dash"
	msgTooMany            = "Too many"
	msgNoProfile          = "Add at least one profile"
	msgNoPage             = "Add at least one page"
	msgSlotTaken          = "Slot is taken"
	msgBadSlot            = "Not a valid slot"
	msgSessionsPage       = "This page fills itself"
	msgBadIcon            = "Unknown icon"
	msgBadAction          = "Unknown action"
	msgLater              = "Not available in this version"
	msgMissing            = "Missing"
	msgNotUsed            = "Not used here"
	msgGone               = "No longer exists"
	msgNoAddress          = "Enter a full address"
	msgBadAddress         = "This kind of address isn't allowed"
	msgNoScript           = "Enter a script"
	msgBadPort            = "Not a valid port"
	msgNoProject          = "Choose a project for this macro"
	msgUnknownPlaceholder = "Unknown placeholder"
	msgNoText             = "Enter the text"
	msgBadSize            = "Not a valid size"
	msgNoFit              = "The key doesn't fit there"
	msgSliderHeight       = "A slider is two keys high"
	msgOneLine            = "Use one line"
	msgTooManyScripts     = "Too many script keys"
	msgBadShortcut        = "Not a valid shortcut"
	msgNeedsModifier      = "A character needs cmd, alt or ctrl"
	msgHidden             = "Holds hidden characters"
	msgLineBreak          = "A line break presses Return. Turn on 'Press Return at the end' to allow it."
	msgKept               = "This place is kept for requests"
)

const (
	maxName      = 40
	maxShortcut  = 200
	maxLabel     = 40
	maxPrompt    = 5000
	maxReason    = 200
	maxScript    = 10000
	maxClipboard = 100000
	maxTyped     = 2000
	maxHosts     = 10
	maxIconText  = 3
	maxDelayMs   = 60000
	maxTimeoutMs = 3600000
	minPort      = 1024
	maxPortNum   = 65535
	// The grid of a page, which the slots count row by row.
	columns = model.Columns
	rows    = model.Rows
)

var (
	placeholder = regexp.MustCompile(`\$\{([^}]*)\}`)
	hostLabel   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	allDigits   = regexp.MustCompile(`^[0-9]+$`)
)

// namedKeys are the keys of a shortcut that have a name, not a character.
var namedKeys = []string{
	"return", "tab", "space", "delete", "forwarddelete", "escape", "left", "right", "up", "down",
	"home", "end", "pageup", "pagedown",
	"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10",
	"f11", "f12", "f13", "f14", "f15", "f16", "f17", "f18", "f19", "f20",
}

type ids map[string]bool

// validator holds what the references and the uniqueness rules need.
type validator struct {
	projects, prompts, profiles, macros ids
	styles                              ids
	keys                                ids // seen so far, across the configuration
	scripts                             int // script keys seen so far
}

// Validate returns the first problem of c in file order, or nil.
func Validate(c model.Config) *ValidationError {
	if c.Version != model.ConfigVersion {
		return invalid("version", msgUnknownValue)
	}
	v := validator{projects: ids{}, prompts: ids{}, profiles: ids{}, macros: ids{}, styles: ids{}, keys: ids{}}
	for _, p := range c.Projects {
		v.projects[p.ID] = true
	}
	for _, p := range c.Prompts {
		v.prompts[p.ID] = true
	}
	for _, p := range c.Profiles {
		v.profiles[p.ID] = true
	}
	for _, m := range c.Macros {
		v.macros[m.ID] = true
	}
	for _, s := range c.Styles {
		v.styles[s.ID] = true
	}
	for _, check := range []func(model.Config) *ValidationError{
		v.settings, v.projectList, v.promptList, v.reasonList, v.profileList, v.macroList, v.styleList,
	} {
		if err := check(c); err != nil {
			return err
		}
	}
	return nil
}

func invalid(path, message string) *ValidationError {
	return &ValidationError{Path: path, Message: message}
}

// at returns the error for path if message is not empty.
func at(path, message string) *ValidationError {
	if message == "" {
		return nil
	}
	return invalid(path, message)
}

func (v *validator) settings(c model.Config) *ValidationError {
	s := c.Settings
	if s.Port < minPort || s.Port > maxPortNum {
		return invalid("settings.port", msgPortRange)
	}
	if s.AdminPort < minPort || s.AdminPort > maxPortNum {
		return invalid("settings.adminPort", msgPortRange)
	}
	if s.Port == s.AdminPort {
		return invalid("settings.adminPort", msgPortsDiffer)
	}
	if len(s.ExtraHosts) > maxHosts {
		return invalid("settings.extraHosts", msgTooMany)
	}
	for i, h := range s.ExtraHosts {
		if !validHost(h) {
			return invalid(fmt.Sprintf("settings.extraHosts[%d]", i), msgBadHost)
		}
	}
	if s.Claude.Hold != model.HoldRace && s.Claude.Hold != model.HoldHandoff {
		return invalid("settings.claude.hold", msgUnknownValue)
	}
	if err := at("settings.look.style", oneOf(s.Look.Style,
		model.StyleMatte, model.StyleSoft, model.StyleGlass, model.StyleContrast)); err != nil {
		return err
	}
	if err := at("settings.look.theme", oneOf(s.Look.Theme, themes...)); err != nil {
		return err
	}
	if s.Look.Wear != "" {
		if err := at("settings.look.wear", refProblem(s.Look.Wear, v.styles)); err != nil {
			return err
		}
	}
	return at("settings.clock", oneOf(s.Clock, "", model.Clock12, model.Clock24))
}

// themes are the looks of the program.
var themes = []string{
	model.ThemeTide, model.ThemeMono, model.ThemeGraphite, model.ThemeMidnight, model.ThemeMoss, model.ThemePaper,
}

// styleList checks the words and the bounds of the styles. Whether one can be
// drawn is never asked here: the settings load all the same, and the deck wears
// Tide in its place.
func (v *validator) styleList(c model.Config) *ValidationError {
	if len(c.Styles) > model.MaxStyles {
		return invalid("styles", msgTooMany)
	}
	seen := ids{}
	for i, s := range c.Styles {
		path := fmt.Sprintf("styles[%d]", i)
		if !strings.HasPrefix(s.ID, "st_") {
			return invalid(path+".id", msgBadID)
		}
		if err := checkID(path, s.ID, seen); err != nil {
			return err
		}
		if err := styleName(path, s.Name); err != nil {
			return err
		}
		if s.From != "" {
			if err := at(path+".from", oneOf(s.From, themes...)); err != nil {
				return err
			}
		}
		if err := CheckStyleSettings(path, s); err != nil {
			return err
		}
	}
	return nil
}

func styleName(path, name string) *ValidationError {
	if err := at(path+".name", nameProblem(name)); err != nil {
		return err
	}
	if model.HasHidden(name) {
		return invalid(path+".name", msgHidden)
	}
	return nil
}

// CheckStyleSettings says which of the twelve settings of the style at path has a
// value that doesn't exist, or nil.
func CheckStyleSettings(path string, s model.DeckStyle) *ValidationError {
	if setting := style.Problem(s); setting != "" {
		return invalid(path+"."+setting, msgUnknownValue)
	}
	return nil
}

// CheckStyleFile checks what goes into the file of a style: its name and its
// settings.
func CheckStyleFile(path string, s model.DeckStyle) *ValidationError {
	if err := at(path+".name", nameProblem(s.Name)); err != nil {
		return err
	}
	return CheckStyleSettings(path, s)
}

// validHost reports whether h is a host name or an IP address without a port.
func validHost(h string) bool {
	if addr, err := netip.ParseAddr(h); err == nil {
		return addr.Zone() == ""
	}
	if h == "" || len(h) > 253 {
		return false
	}
	labels := strings.Split(h, ".")
	for _, l := range labels {
		if !hostLabel.MatchString(l) {
			return false
		}
	}
	// A numeric last label would be a mistyped IP address.
	return !allDigits.MatchString(labels[len(labels)-1])
}

// checkID checks the id of the item at path and adds it to seen.
func checkID(path, id string, seen ids) *ValidationError {
	if !model.ValidID(id) {
		return invalid(path+".id", msgBadID)
	}
	if seen[id] {
		return invalid(path+".id", msgUsedTwice)
	}
	seen[id] = true
	return nil
}

func nameProblem(name string) string {
	switch n := utf8.RuneCountInString(strings.TrimSpace(name)); {
	case n == 0:
		return msgNoName
	case n > maxName:
		return msgLong
	}
	return ""
}

// shortcutProblem checks the name of a shortcut. It is saved as written, because
// it must match the shortcut exactly.
func shortcutProblem(name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return msgNoName
	case utf8.RuneCountInString(name) > maxShortcut:
		return msgTooLong
	case strings.HasPrefix(name, "-"):
		return msgDash
	}
	return ""
}

// checkHead checks the id and the name that most items start with.
func checkHead(path, id, name string, seen ids) *ValidationError {
	if err := checkID(path, id, seen); err != nil {
		return err
	}
	return at(path+".name", nameProblem(name))
}

// promptProblem checks the length and the start of a prompt. An empty prompt
// passes.
func promptProblem(text string) string {
	switch {
	case utf8.RuneCountInString(text) > maxPrompt:
		return msgTooLong
	case strings.HasPrefix(text, "-"):
		return msgDash
	}
	return ""
}

func pathProblem(path string) string {
	for _, prefix := range []string{"/", "~/", "${project.path}"} {
		if strings.HasPrefix(path, prefix) {
			return ""
		}
	}
	return msgFullPath
}

// urlProblem checks an address. Placeholders are filled with a dummy first, so
// none of them can supply the scheme.
func urlProblem(address string, httpOnly bool) string {
	scheme, _, _ := strings.Cut(address, ":")
	if strings.Contains(scheme, "${") {
		return msgNoAddress
	}
	u, err := url.Parse(placeholder.ReplaceAllLiteralString(address, "x"))
	if err != nil || u.Scheme == "" {
		return msgNoAddress
	}
	switch {
	case u.Scheme == "file" || u.Scheme == "javascript" || u.Scheme == "data":
		return msgBadAddress
	case httpOnly && u.Scheme != "http" && u.Scheme != "https":
		return msgBadAddress
	}
	return ""
}

// placeholderProblem checks every ${…} of a macro step.
func placeholderProblem(s string, hasProject bool) string {
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		if m[1] != "project.path" && m[1] != "project.name" {
			return msgUnknownPlaceholder
		}
		if !hasProject {
			return msgNoProject
		}
	}
	return ""
}

// scriptProblem checks the length of a script, of a shell step or of a key. An
// empty one passes.
func scriptProblem(script string) string {
	if utf8.RuneCountInString(script) > maxScript {
		return msgNoScript
	}
	return ""
}

// everyProblem checks how often a script key runs by itself, in seconds. 0, only
// on a tap, is left out and not checked here.
func everyProblem(seconds int) string {
	switch seconds {
	case 30, 60, 300, 900, 3600:
		return ""
	}
	return msgUnknownValue
}

func clipboardProblem(text string) string {
	if n := utf8.RuneCountInString(text); n < 1 || n > maxClipboard {
		return msgNoText
	}
	return ""
}

// keysProblem checks a shortcut: any of cmd, shift, alt and ctrl in this order,
// then one key, all joined by "+". The key is a named one, or a visible
// character in lower case, which shift alone does not make a shortcut of.
func keysProblem(keys string) string {
	key, command := keys, false
	for _, modifier := range []string{"cmd", "shift", "alt", "ctrl"} {
		if rest, held := strings.CutPrefix(key, modifier+"+"); held {
			key, command = rest, command || modifier != "shift"
		}
	}
	if slices.Contains(namedKeys, key) {
		return ""
	}
	r, size := utf8.DecodeRuneInString(key)
	switch {
	case size == 0 || size != len(key) || !utf8.ValidString(key),
		!unicode.IsGraphic(r) || unicode.IsSpace(r) || model.HasHidden(key) || r != unicode.ToLower(r):
		return msgBadShortcut
	case !command:
		return msgNeedsModifier
	}
	return ""
}

// typedProblem checks the text that a key types. A line break presses Return, so
// it needs enter, which says that the key may do so. An empty text passes.
func typedProblem(text string, enter bool) string {
	switch {
	case utf8.RuneCountInString(text) > maxTyped:
		return msgTooLong
	case model.HasHidden(text):
		return msgHidden
	case !enter && strings.Contains(text, "\n"):
		return msgLineBreak
	}
	return ""
}

func oneOf(value string, known ...string) string {
	if slices.Contains(known, value) {
		return ""
	}
	return msgUnknownValue
}

func refProblem(id string, known ids) string {
	if known[id] {
		return ""
	}
	return msgGone
}

func opProblem(op string) string {
	return oneOf(op, model.OpVolumeUp, model.OpVolumeDown, model.OpVolumeMute, model.OpMicMute, model.OpLock,
		model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack)
}

func modeProblem(mode string) string {
	return oneOf(mode, model.ModeTerminal, model.ModeBackground)
}

func (v *validator) projectList(c model.Config) *ValidationError {
	seen := ids{}
	for i, p := range c.Projects {
		path := fmt.Sprintf("projects[%d]", i)
		if err := checkHead(path, p.ID, p.Name, seen); err != nil {
			return err
		}
		if err := at(path+".path", pathProblem(p.Path)); err != nil {
			return err
		}
	}
	return nil
}

func (v *validator) promptList(c model.Config) *ValidationError {
	seen := ids{}
	for i, p := range c.Prompts {
		path := fmt.Sprintf("prompts[%d]", i)
		if err := checkHead(path, p.ID, p.Name, seen); err != nil {
			return err
		}
		if p.Text == "" {
			return invalid(path+".text", msgNoPrompt)
		}
		if err := at(path+".text", promptProblem(p.Text)); err != nil {
			return err
		}
	}
	return nil
}

func (v *validator) reasonList(c model.Config) *ValidationError {
	if len(c.Reasons) > model.MaxReasons {
		return invalid("reasons", msgTooMany)
	}
	seen := ids{}
	for i, r := range c.Reasons {
		path := fmt.Sprintf("reasons[%d]", i)
		if err := checkID(path, r.ID, seen); err != nil {
			return err
		}
		if err := at(path+".text", reasonProblem(r.Text)); err != nil {
			return err
		}
	}
	return nil
}

// reasonProblem checks the text of a reason. One of only blanks says nothing and
// counts as none.
func reasonProblem(text string) string {
	switch {
	case strings.TrimSpace(text) == "":
		return msgNoText
	case utf8.RuneCountInString(text) > maxReason:
		return msgTooLong
	case strings.ContainsAny(text, "\n\r"):
		return msgOneLine
	}
	return ""
}

func (v *validator) profileList(c model.Config) *ValidationError {
	switch {
	case len(c.Profiles) == 0:
		return invalid("profiles", msgNoProfile)
	case len(c.Profiles) > model.MaxProfiles:
		return invalid("profiles", msgTooMany)
	}
	seen := ids{}
	for i, p := range c.Profiles {
		path := fmt.Sprintf("profiles[%d]", i)
		if err := checkHead(path, p.ID, p.Name, seen); err != nil {
			return err
		}
		if err := v.pageList(path, p.Pages); err != nil {
			return err
		}
	}
	return nil
}

func (v *validator) pageList(profile string, pages []model.Page) *ValidationError {
	switch {
	case len(pages) == 0:
		return invalid(profile+".pages", msgNoPage)
	case len(pages) > model.MaxPages:
		return invalid(profile+".pages", msgTooMany)
	}
	// A key may point at a later page of its profile.
	targets := ids{}
	for _, p := range pages {
		targets[p.ID] = true
	}
	seen := ids{}
	for i, p := range pages {
		path := fmt.Sprintf("%s.pages[%d]", profile, i)
		if err := checkHead(path, p.ID, p.Name, seen); err != nil {
			return err
		}
		if err := at(path+".kind", oneOf(p.Kind, model.PageKeys, model.PageSessions)); err != nil {
			return err
		}
		if p.Moved != "" && !model.ValidID(p.Moved) {
			return invalid(path+".moved", msgBadID)
		}
		taken := map[int]bool{} // the cells that earlier keys cover
		for j, k := range p.Keys {
			key := fmt.Sprintf("%s.keys[%d]", path, j)
			if err := checkID(key, k.ID, v.keys); err != nil {
				return err
			}
			if p.Kind == model.PageSessions {
				return invalid(key+".slot", msgSessionsPage)
			}
			if err := place(key, k, taken); err != nil {
				return err
			}
			if utf8.RuneCountInString(k.Label) > maxLabel {
				return invalid(key+".label", msgLong)
			}
			if err := checkIcon(key+".icon", k.Icon); err != nil {
				return err
			}
			if k.Colour != "" {
				if err := at(key+".colour", oneOf(k.Colour, model.Colours...)); err != nil {
					return err
				}
			}
			lacks, err := v.action(key+".action", k.Action, targets, k.Draft)
			if err != nil {
				return err
			}
			// A finished key can't be hidden as an unfinished one.
			if k.Draft && !lacks {
				return invalid(key+".draft", msgNotUsed)
			}
		}
	}
	return nil
}

// place checks where the key at path is and how large it is, and adds its cells
// to taken.
func place(path string, k model.Key, taken map[int]bool) *ValidationError {
	switch {
	case k.Slot < 0 || k.Slot >= model.SlotsPerPage:
		return invalid(path+".slot", msgBadSlot)
	case k.W < 1 || k.W > model.MaxSpan:
		return invalid(path+".w", msgBadSize)
	case k.H < 1 || k.H > model.MaxSpan:
		return invalid(path+".h", msgBadSize)
	case k.Slot%columns+k.W > columns || k.Slot/columns+k.H > rows:
		return invalid(path+".slot", msgNoFit)
	}
	for y := range k.H {
		for x := range k.W {
			if model.CardCovers(columns, k.Slot+y*columns+x) {
				return invalid(path+".slot", msgKept)
			}
		}
	}
	for y := range k.H {
		for x := range k.W {
			cell := k.Slot + y*columns + x
			if taken[cell] {
				return invalid(path+".slot", msgSlotTaken)
			}
			taken[cell] = true
		}
	}
	if k.Action.Type == model.ActSliderVolume && k.H != model.MaxSpan {
		return invalid(path+".h", msgSliderHeight)
	}
	return nil
}

func checkIcon(path string, icon model.Icon) *ValidationError {
	var ok bool
	switch icon.Type {
	case model.IconAuto:
		ok = icon.Value == ""
	case model.IconApp:
		ok = icon.Value != ""
	case model.IconSymbol:
		ok = slices.Contains(model.Symbols, icon.Value)
	case model.IconText:
		n := utf8.RuneCountInString(icon.Value)
		ok = n >= 1 && n <= maxIconText
	}
	if !ok {
		return invalid(path, msgBadIcon)
	}
	return nil
}

// presence says whether a type of action or step takes a field.
type presence int

const (
	unused presence = iota
	optional
	required
)

// field is one field of an action or a step.
type field struct {
	name    string
	set     bool
	missing string        // message when a required field is not set
	check   func() string // nil if any value will do
}

// checkFields checks that exactly the fields of takes are set, then their
// values, in the order of fields.
func checkFields(path string, fields []field, takes map[string]presence) *ValidationError {
	for _, f := range fields {
		var message string
		switch {
		case !f.set:
			if takes[f.name] == required {
				message = f.missing
			}
		case takes[f.name] == unused:
			message = msgNotUsed
		case f.check != nil:
			message = f.check()
		}
		if message != "" {
			return invalid(path+"."+f.name, message)
		}
	}
	return nil
}

// actionFields returns the fields a type of action takes.
func actionFields(typ string) (map[string]presence, bool) {
	switch typ {
	case model.ActApp:
		return map[string]presence{"app": required}, true
	case model.ActURL:
		return map[string]presence{"url": required}, true
	case model.ActMacro:
		return map[string]presence{"macro": required}, true
	case model.ActSystem:
		return map[string]presence{"op": required}, true
	case model.ActClipboard:
		return map[string]presence{"text": required}, true
	case model.ActShortcut:
		return map[string]presence{"name": required}, true
	case model.ActPage:
		return map[string]presence{"page": required}, true
	case model.ActProfile:
		return map[string]presence{"profile": required}, true
	case model.ActClaudeApprovals:
		return map[string]presence{}, true
	case model.ActClaudeNew:
		return map[string]presence{"project": required, "prompt": optional, "mode": required}, true
	case model.ActClaudePrompt:
		return map[string]presence{"prompt": required}, true
	case model.ActSliderVolume, model.ActWidgetSessions, model.ActWidgetClock:
		return map[string]presence{}, true
	case model.ActWidgetGit:
		return map[string]presence{"project": optional}, true
	case model.ActWidgetUsage:
		return map[string]presence{"agent": required}, true
	case model.ActWidgetScript:
		return map[string]presence{"project": optional, "script": required, "every": optional}, true
	case model.ActInputKeys:
		return map[string]presence{"keys": required, "app": optional}, true
	case model.ActInputText:
		return map[string]presence{"text": required, "enter": optional, "app": required}, true
	}
	return nil, false
}

// action checks what a key does. A draft may lack what its type needs; what it
// has is checked all the same. lacks says that a draft does lack something.
func (v *validator) action(path string, a model.Action, pages ids, draft bool) (lacks bool, _ *ValidationError) {
	takes, known := actionFields(a.Type)
	if !known {
		return false, invalid(path+".type", msgBadAction)
	}
	if a.Type == model.ActWidgetScript {
		if v.scripts++; v.scripts > model.MaxScriptKeys {
			return false, invalid(path+".type", msgTooManyScripts)
		}
	}
	needsPrompt := a.Type == model.ActClaudeNew && a.Mode == model.ModeBackground
	noPrompt := msgMissing
	if needsPrompt {
		takes["prompt"], noPrompt = required, msgNoPrompt
	}
	fields := []field{
		{"app", a.App != "", msgMissing, nil},
		{"url", a.URL != "", msgNoAddress, func() string { return urlProblem(a.URL, false) }},
		{"macro", a.Macro != "", msgMissing, func() string { return refProblem(a.Macro, v.macros) }},
		{"op", a.Op != "", msgMissing, func() string { return opProblem(a.Op) }},
		{"text", a.Text != "", msgNoText, func() string {
			if a.Type == model.ActInputText {
				return typedProblem(a.Text, a.Enter)
			}
			return clipboardProblem(a.Text)
		}},
		{"name", a.Name != "", msgNoName, func() string { return shortcutProblem(a.Name) }},
		{"page", a.Page != "", msgMissing, func() string { return refProblem(a.Page, pages) }},
		{"profile", a.Profile != "", msgMissing, func() string { return refProblem(a.Profile, v.profiles) }},
		{"project", a.Project != "", msgMissing, func() string { return refProblem(a.Project, v.projects) }},
		{"prompt", a.Prompt != "", noPrompt, func() string {
			if a.Type == model.ActClaudePrompt {
				return refProblem(a.Prompt, v.prompts)
			}
			if needsPrompt && strings.TrimSpace(a.Prompt) == "" {
				return msgNoPrompt
			}
			return promptProblem(a.Prompt)
		}},
		{"mode", a.Mode != "", msgMissing, func() string { return modeProblem(a.Mode) }},
		{"agent", a.Agent != "", msgMissing, func() string {
			return oneOf(a.Agent, model.SourceClaude, model.SourceCodex)
		}},
		{"script", a.Script != "", msgNoScript, func() string { return scriptProblem(a.Script) }},
		{"every", a.Every != 0, msgMissing, func() string { return everyProblem(a.Every) }},
		{"keys", a.Keys != "", msgMissing, func() string { return keysProblem(a.Keys) }},
		{"enter", a.Enter, msgMissing, nil},
	}
	if draft {
		for _, f := range fields {
			if takes[f.name] == required && !f.set {
				takes[f.name], lacks = optional, true
			}
		}
	}
	return lacks, checkFields(path, fields, takes)
}

func (v *validator) macroList(c model.Config) *ValidationError {
	if len(c.Macros) > model.MaxMacros {
		return invalid("macros", msgTooMany)
	}
	seen := ids{}
	for i, m := range c.Macros {
		path := fmt.Sprintf("macros[%d]", i)
		if err := checkHead(path, m.ID, m.Name, seen); err != nil {
			return err
		}
		if m.Project != "" {
			if err := at(path+".project", refProblem(m.Project, v.projects)); err != nil {
				return err
			}
		}
		if err := checkIcon(path+".icon", m.Icon); err != nil {
			return err
		}
		if len(m.Steps) > model.MaxSteps {
			return invalid(path+".steps", msgTooMany)
		}
		for j, s := range m.Steps {
			if err := v.step(fmt.Sprintf("%s.steps[%d]", path, j), s, m.Project != ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// stepFields returns the fields a type of step takes, apart from the common
// ones.
func stepFields(s model.Step) (map[string]presence, bool) {
	switch s.Type {
	case model.StepAppOpen:
		return map[string]presence{"app": required, "wait": optional}, true
	case model.StepPathOpen:
		return map[string]presence{"path": required, "app": optional}, true
	case model.StepURLOpen:
		return map[string]presence{"url": required}, true
	case model.StepShell:
		return map[string]presence{"script": required, "cwd": optional, "detach": optional, "unlessPort": optional}, true
	case model.StepWaitPort:
		return map[string]presence{"port": required}, true
	case model.StepWaitHTTP:
		return map[string]presence{"url": required}, true
	case model.StepWaitApp:
		return map[string]presence{"app": required}, true
	case model.StepDelay:
		return map[string]presence{"ms": required}, true
	case model.StepClipboard:
		return map[string]presence{"text": required}, true
	case model.StepShortcut:
		return map[string]presence{"name": required}, true
	case model.StepSystem:
		takes := map[string]presence{"op": required}
		if s.Op == model.OpMicMute {
			takes["value"] = optional
		}
		return takes, true
	case model.StepClaudeNew:
		return map[string]presence{"project": required, "prompt": optional, "mode": required}, true
	}
	return nil, false
}

func (v *validator) step(path string, s model.Step, hasProject bool) *ValidationError {
	// Typing is not a step of a macro: it would need only the right for macros.
	if s.Type == model.ActInputKeys || s.Type == model.ActInputText {
		return invalid(path+".type", msgLater)
	}
	takes, known := stepFields(s)
	if !known {
		return invalid(path+".type", msgBadAction)
	}
	needsPrompt := s.Type == model.StepClaudeNew && s.Mode == model.ModeBackground
	noPrompt := msgMissing
	if needsPrompt {
		takes["prompt"], noPrompt = required, msgNoPrompt
	}
	if utf8.RuneCountInString(s.Label) > maxLabel {
		return invalid(path+".label", msgLong)
	}
	if s.TimeoutMs < 0 || s.TimeoutMs > maxTimeoutMs {
		return invalid(path+".timeoutMs", msgTooLong)
	}
	if s.OnError != "" {
		if err := at(path+".onError", oneOf(s.OnError, model.OnErrorStop, model.OnErrorContinue)); err != nil {
			return err
		}
	}

	holders := func(value string) string { return placeholderProblem(value, hasProject) }
	// then returns the first problem of the value rule and the placeholders.
	then := func(problem, value string) string {
		if problem != "" {
			return problem
		}
		return holders(value)
	}
	portProblem := func(port int) string {
		if port < 1 || port > maxPortNum {
			return msgBadPort
		}
		return ""
	}
	return checkFields(path, []field{
		{"app", s.App != "", msgMissing, nil},
		{"wait", s.Wait != "", msgMissing, func() string {
			return oneOf(s.Wait, model.WaitNone, model.WaitRunning, model.WaitFront)
		}},
		{"path", s.Path != "", msgFullPath, func() string { return then(pathProblem(s.Path), s.Path) }},
		{"url", s.URL != "", msgNoAddress, func() string {
			return then(urlProblem(s.URL, s.Type == model.StepWaitHTTP), s.URL)
		}},
		{"script", s.Script != "", msgNoScript, func() string { return scriptProblem(s.Script) }},
		{"cwd", s.Cwd != "", msgMissing, func() string { return then(pathProblem(s.Cwd), s.Cwd) }},
		{"detach", s.Detach, msgMissing, nil},
		{"unlessPort", s.UnlessPort != 0, msgMissing, func() string { return portProblem(s.UnlessPort) }},
		{"port", s.Port != 0, msgMissing, func() string { return portProblem(s.Port) }},
		{"ms", s.Ms != 0, msgMissing, func() string {
			if s.Ms < 1 || s.Ms > maxDelayMs {
				return msgTooLong
			}
			return ""
		}},
		{"text", s.Text != "", msgNoText, func() string { return then(clipboardProblem(s.Text), s.Text) }},
		{"name", s.Name != "", msgNoName, func() string { return shortcutProblem(s.Name) }},
		{"op", s.Op != "", msgMissing, func() string { return opProblem(s.Op) }},
		{"value", s.Value != nil, msgMissing, nil},
		{"project", s.Project != "", msgMissing, func() string { return refProblem(s.Project, v.projects) }},
		{"prompt", s.Prompt != "", noPrompt, func() string {
			if needsPrompt && strings.TrimSpace(s.Prompt) == "" {
				return msgNoPrompt
			}
			return then(promptProblem(s.Prompt), s.Prompt)
		}},
		{"mode", s.Mode != "", msgMissing, func() string { return modeProblem(s.Mode) }},
	}, takes)
}
