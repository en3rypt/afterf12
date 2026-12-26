package actions

import (
	"slices"
	"strings"

	"deck/internal/model"
)

// BuildLayout returns what the phone shows of a configuration. icon returns the
// address of an app's icon, or "" if there is none. Nothing that a key would
// run, open or copy goes into the result.
func BuildLayout(c model.Config, rev int, icon func(appID string) string) model.Layout {
	macros := map[string]model.Macro{}
	for _, m := range c.Macros {
		macros[m.ID] = m
	}
	layout := model.Layout{Rev: rev, FollowApp: c.Settings.FollowApp, Look: c.Settings.Look}
	for _, profile := range c.Profiles {
		view := model.ProfileView{ID: profile.ID, Name: profile.Name, Apps: slices.Clone(profile.Apps)}
		for _, page := range profile.Pages {
			pageView := model.PageView{ID: page.ID, Name: page.Name, Kind: page.Kind}
			for _, key := range page.Keys {
				// An unknown type gets none; a press of it is refused all the same.
				need, _ := model.NeedOf(key.Action.Type)
				pageView.Keys = append(pageView.Keys, model.KeyView{
					ID:    key.ID,
					Slot:  key.Slot,
					Label: key.Label,
					Icon:  iconView(key, macros, icon),
					Kind:  key.Action.Type,
					Ref:   ref(key.Action),
					Hold:  key.Hold,
					Need:  need,
				})
			}
			view.Pages = append(view.Pages, pageView)
		}
		layout.Profiles = append(layout.Profiles, view)
	}
	for _, p := range c.Prompts {
		layout.Prompts = append(layout.Prompts, model.PromptView{ID: p.ID, Name: p.Name})
	}
	return layout
}

// ref is the one thing about an action that the phone may know.
func ref(a model.Action) string {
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

// symbolOf is the automatic symbol of an action that is not an app. A macro
// without an icon of its own gets "run".
func symbolOf(a model.Action) string {
	switch a.Type {
	case model.ActURL:
		return "link"
	case model.ActClipboard:
		return "clip"
	case model.ActPage:
		return "grid"
	case model.ActProfile:
		return "adjust"
	case model.ActClaudeApprovals:
		return "ask"
	case model.ActClaudeNew:
		return "plus"
	case model.ActClaudePrompt:
		return "terminal"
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
