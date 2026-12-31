package actions

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"deck/internal/model"
)

// BuildLayout returns what the phone shows of a configuration, the keys of each
// page in the order of their slots and with their places upright and sideways. A
// switched-off key says so, as an unfinished one does, and a switched-off prompt
// is not listed. icon
// returns the address of an app's icon, or "" if there is none. Nothing that a
// key would run, open or copy goes into the result.
func BuildLayout(c model.Config, rev int, icon func(appID string) string) model.Layout {
	macros := map[string]model.Macro{}
	for _, m := range c.Macros {
		macros[m.ID] = m
	}
	projects := map[string]string{}
	for _, p := range c.Projects {
		projects[p.ID] = p.Name
	}
	layout := model.Layout{Rev: rev, FollowApp: c.Settings.FollowApp, Look: c.Settings.Look}
	for _, profile := range c.Profiles {
		view := model.ProfileView{ID: profile.ID, Name: profile.Name, Apps: slices.Clone(profile.Apps)}
		for _, page := range profile.Pages {
			pageView := model.PageView{ID: page.ID, Name: page.Name, Kind: page.Kind}
			keys := slices.Clone(page.Keys)
			slices.SortStableFunc(keys, func(a, b model.Key) int { return a.Slot - b.Slot })
			side := sideways(keys)
			for i, key := range keys {
				// An unknown type gets none; a press of it is refused all the same.
				need, _ := model.NeedOf(key.Action.Type)
				pageView.Keys = append(pageView.Keys, model.KeyView{
					ID:    key.ID,
					Slot:  key.Slot,
					Side:  side[i],
					W:     key.W,
					H:     key.H,
					Label: key.Label,
					Icon:  iconView(key, macros, icon),
					Kind:  key.Action.Type,
					Ref:   ref(key.Action, projects),
					Hold:  key.Hold,
					Need:  need,
					Off:   switchedOff(c, key),
					Draft: key.Draft,
				})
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

// The grid of a page with the phone held sideways. Upright it is 4 wide and 6
// high.
const (
	sideColumns = 6
	sideRows    = model.SlotsPerPage / sideColumns
)

// sideways returns the top left cell of each key in the sideways grid of 6 by 4.
// keys are in the order of their slots.
func sideways(keys []model.Key) []int {
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	if side, ok := firstFit(keys, order); ok {
		return side
	}
	// Large keys first: 2×2, then 1×2, then 2×1, then 1×1 (width × height), each
	// in the order of their slots. That places the keys of every valid page.
	slices.SortStableFunc(order, func(a, b int) int { return sizeRank(keys[a]) - sizeRank(keys[b]) })
	if side, ok := firstFit(keys, order); ok {
		return side
	}
	side := make([]int, len(keys)) // not reached with a valid page
	for i, key := range keys {
		side[i] = key.Slot
	}
	return side
}

func sizeRank(key model.Key) int { return 2*(model.MaxSpan-key.H) + (model.MaxSpan - key.W) }

// firstFit gives the keys, taken in order, the first cell each, row by row,
// where all their cells are inside the sideways grid and free. ok is false if a
// key finds none.
func firstFit(keys []model.Key, order []int) (side []int, ok bool) {
	var taken [sideColumns * sideRows]bool
	// free reports whether key can have its top left corner in cell.
	free := func(key model.Key, cell int) bool {
		if cell%sideColumns+key.W > sideColumns || cell/sideColumns+key.H > sideRows {
			return false
		}
		for y := range key.H {
			for x := range key.W {
				if taken[cell+y*sideColumns+x] {
					return false
				}
			}
		}
		return true
	}
	side = make([]int, len(keys))
	for _, i := range order {
		key, cell := keys[i], 0
		for cell < len(taken) && !free(key, cell) {
			cell++
		}
		if cell == len(taken) {
			return nil, false
		}
		for y := range key.H {
			for x := range key.W {
				taken[cell+y*sideColumns+x] = true
			}
		}
		side[i] = cell
	}
	return side, true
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
