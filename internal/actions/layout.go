package actions

import (
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"deck/internal/model"
	"deck/internal/style"
)

// BuildLayout returns what the phone shows of a configuration, the keys of each
// page in the order of their slots and with their places sideways and upright. A
// switched-off key says so, as an unfinished one does, and a switched-off prompt
// is not listed. icon returns the address of an app's icon, or "" if there is
// none. Nothing that a key would run, open or copy goes into the result.
func BuildLayout(c model.Config, rev int, icon func(appID string) string) model.Layout {
	macros := map[string]model.Macro{}
	for _, m := range c.Macros {
		macros[m.ID] = m
	}
	projects := map[string]string{}
	for _, p := range c.Projects {
		projects[p.ID] = p.Name
	}
	layout := model.Layout{Rev: rev, FollowApp: c.Settings.FollowApp, Look: lookView(c), Clock: c.Settings.Clock}
	// Keys that would start the same session are listed once.
	prepared := map[model.Action]bool{}
	for _, profile := range c.Profiles {
		view := model.ProfileView{ID: profile.ID, Name: profile.Name, Apps: slices.Clone(profile.Apps)}
		for _, page := range profile.Pages {
			pageView := model.PageView{ID: page.ID, Name: page.Name, Kind: page.Kind}
			keys := slices.Clone(page.Keys)
			slices.SortStableFunc(keys, func(a, b model.Key) int { return a.Slot - b.Slot })
			var up []int
			if page.Kind != model.PageSessions { // which fills itself
				sizes := make([]model.Size, len(keys))
				for i, key := range keys {
					sizes[i] = model.Size{W: key.W, H: key.H}
				}
				up, pageView.Rows = model.Upright(sizes)
			}
			for i, key := range keys {
				// An unknown type gets none; a press of it is refused all the same.
				need, _ := model.NeedOf(key.Action.Type)
				shown := model.KeyView{
					ID:     key.ID,
					Slot:   key.Slot,
					W:      key.W,
					H:      key.H,
					Label:  key.Label,
					Icon:   iconView(key, macros, icon),
					Colour: key.Colour,
					Kind:   key.Action.Type,
					Ref:    ref(key.Action, projects),
					Hold:   key.Hold,
					Need:   need,
					Off:    switchedOff(c, key),
					Draft:  key.Draft,
				}
				if up != nil {
					shown.Up = up[i]
				}
				pageView.Keys = append(pageView.Keys, shown)
				act := key.Action
				same := model.Action{Project: act.Project, Mode: act.Mode, Prompt: act.Prompt}
				if act.Type == model.ActClaudeNew && !shown.Off && !prepared[same] {
					prepared[same] = true
					layout.Starts = append(layout.Starts, model.StartView{
						Key: key.ID, Name: key.Label, Project: projects[act.Project],
						Mode: act.Mode, Prompt: act.Prompt != "",
					})
				}
			}
			view.Pages = append(view.Pages, pageView)
		}
		layout.Profiles = append(layout.Profiles, view)
	}
	for _, p := range c.Prompts {
		if !p.Off {
			layout.Prompts = append(layout.Prompts, model.PromptView{ID: p.ID, Name: p.Name})
		}
	}
	return layout
}

// lookView says what the deck wears. A look that can't be drawn is not worn: the
// phones get Tide, and one line in the log says so, without the name of a style.
func lookView(c model.Config) model.LookView {
	view := model.LookView{Theme: c.Settings.Look.Theme}
	if _, made := style.Made(c); !made {
		return view
	}
	look, ok := style.Worn(c)
	if !ok {
		slog.Error("the style can't be drawn")
		view.Theme = model.ThemeTide
		return view
	}
	view.Theme = model.ThemeMade
	view.Sheet, view.Light, view.Mark, view.Hold = look.ID(), look.Light, look.Mark, look.Hold
	return view
}

// ref is the one thing about an action that the phone may know. projects are the
// names of the projects by their IDs.
func ref(a model.Action, projects map[string]string) string {
	switch a.Type {
	case model.ActApp:
		return a.App
	case model.ActMacro:
		return a.Macro
	case model.ActSystem:
		return a.Op
	case model.ActPage:
		return a.Page
	case model.ActProfile:
		return a.Profile
	case model.ActClaudePrompt:
		return a.Prompt
	case model.ActWidgetUsage:
		return a.Agent
	case model.ActWidgetGit:
		return projects[a.Project] // the name only, never the ID or the folder
	case model.ActWidgetScript:
		// How often it runs by itself, in seconds: nothing of the command or its
		// folder.
		if a.Every > 0 {
			return strconv.Itoa(a.Every)
		}
	}
	return ""
}

// iconView is the icon of a key. Exactly one of its fields is set.
func iconView(key model.Key, macros map[string]model.Macro, icon func(string) string) model.IconView {
	switch key.Icon.Type {
	case model.IconApp:
		return appIcon(key.Icon.Value, key.Label, icon)
	case model.IconSymbol:
		return model.IconView{Symbol: key.Icon.Value}
	case model.IconText:
		return model.IconView{Text: key.Icon.Value}
	}
	// Automatic.
	switch key.Action.Type {
	case model.ActApp:
		return appIcon(key.Action.App, key.Label, icon)
	case model.ActInputKeys:
		// A shortcut shows its signs, unless they are too wide for a key.
		signs, modifiers := shortcutSigns(key.Action.Keys)
		if signs != "" && modifiers <= maxModifiers && utf8.RuneCountInString(signs) <= maxSigns {
			return model.IconView{Text: signs}
		}
	case model.ActMacro:
		switch m := macros[key.Action.Macro]; m.Icon.Type {
		case model.IconSymbol:
			return model.IconView{Symbol: m.Icon.Value}
		case model.IconText:
			return model.IconView{Text: m.Icon.Value}
		case model.IconApp:
			return appIcon(m.Icon.Value, key.Label, icon)
		}
	}
	return model.IconView{Symbol: symbolOf(key.Action)}
}

// What fits on a key of a phone 360 wide: two modifiers and a key, whose name
// may have two or three characters, such as F12.
const (
	maxModifiers = 2
	maxSigns     = 4
)

// The signs of the modifiers, in the order in which a shortcut writes them, and
// those of the keys with a name. A function key and a character stand for
// themselves, in upper case.
var (
	modifierSigns = []struct{ name, sign string }{{"cmd", "⌘"}, {"shift", "⇧"}, {"alt", "⌥"}, {"ctrl", "⌃"}}
	keySigns      = map[string]string{
		"return": "↩", "tab": "⇥", "space": "␣", "delete": "⌫", "forwarddelete": "⌦", "escape": "⎋",
		"left": "←", "right": "→", "up": "↑", "down": "↓", "home": "↖", "end": "↘", "pageup": "⇞", "pagedown": "⇟",
	}
)

// shortcutSigns is a shortcut such as "cmd+shift+p" as its signs, "⌘⇧P", and how
// many of them are modifiers.
func shortcutSigns(keys string) (string, int) {
	var signs strings.Builder
	modifiers := 0
	for _, m := range modifierSigns {
		if rest, ok := strings.CutPrefix(keys, m.name+"+"); ok {
			signs.WriteString(m.sign)
			modifiers++
			keys = rest
		}
	}
	sign, named := keySigns[keys]
	if !named {
		sign = strings.ToUpper(keys)
	}
	signs.WriteString(sign)
	return signs.String(), modifiers
}

// symbolOf is the automatic symbol of an action that is not an app. A macro
// without an icon of its own gets "run".
func symbolOf(a model.Action) string {
	switch a.Type {
	case model.ActInputKeys, model.ActInputText:
		return "keyboard"
	case model.ActURL:
		return "link"
	case model.ActClipboard:
		return "clip"
	case model.ActPage:
		return "grid"
	case model.ActProfile, model.ActWidgetUsage:
		return "adjust"
	case model.ActClaudeApprovals:
		return "ask"
	case model.ActClaudeNew:
		return "plus"
	case model.ActClaudePrompt:
		return "terminal"
	case model.ActSliderVolume:
		return "volume"
	case model.ActWidgetSessions:
		return "terminal"
	case model.ActWidgetGit:
		return "branch"
	case model.ActWidgetClock:
		return "clock"
	case model.ActSystem:
		switch a.Op {
		case model.OpVolumeUp:
			return "vol-up"
		case model.OpVolumeDown:
			return "vol-down"
		case model.OpVolumeMute:
			return "vol-mute"
		case model.OpMicMute:
			return "mic"
		case model.OpLock:
			return "lock"
		case model.OpMediaPlay:
			return "play"
		case model.OpMediaNext:
			return "track-next"
		case model.OpMediaBack:
			return "track-back"
		}
	}
	return "run" // macros and shortcuts
}

// appIcon is the picture of an app, or else the first two letters of the label,
// or of the app's ID if the key has no label.
func appIcon(appID, label string, icon func(string) string) model.IconView {
	if url := icon(appID); url != "" {
		return model.IconView{App: url}
	}
	name := strings.TrimSpace(label)
	if name == "" {
		name = appID[strings.LastIndexByte(appID, '.')+1:]
	}
	if r := []rune(name); len(r) > 2 {
		name = string(r[:2])
	}
	if name == "" {
		name = "?"
	}
	return model.IconView{Text: name}
}
