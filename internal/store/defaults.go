package store

import (
	"strconv"

	"deck/internal/model"
	"deck/internal/platform"
)

const (
	defaultPort      = 47800
	defaultAdminPort = 47801
	maxPinnedKeys    = 10 // on a page
)

// The places of the pinned apps on a page, in order. They leave out the four of
// the card and, on the first page, those of the system keys.
var pinnedSlots = [maxPinnedKeys]int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13}

// DefaultConfig returns the configuration of a first run: the pinned apps, on a
// second page if there are more than one holds, and the system keys, and a page
// of sessions if an agent was found.
func DefaultConfig(pinned []platform.App, hasAgent bool) model.Config {
	keys := model.List[model.Key]{}
	more := model.List[model.Key]{}
	for _, app := range pinned {
		n := len(keys) + len(more)
		if n == 2*maxPinnedKeys {
			break
		}
		if app.ID == "" {
			continue // it could not be opened
		}
		key := model.Key{
			ID:     "k_app" + strconv.Itoa(n),
			Slot:   pinnedSlots[n%maxPinnedKeys],
			W:      1,
			H:      1,
			Label:  truncate(app.Name, maxLabel),
			Icon:   model.Icon{Type: model.IconAuto},
			Action: model.Action{Type: model.ActApp, App: app.ID},
		}
		if n < maxPinnedKeys {
			keys = append(keys, key)
		} else {
			more = append(more, key)
		}
	}
	keys = append(keys,
		systemKey("k_mic", 14, "Mic", "mic", model.OpMicMute),
		systemKey("k_voldn", 15, "Quieter", "vol-down", model.OpVolumeDown),
		systemKey("k_volup", 16, "Louder", "vol-up", model.OpVolumeUp),
		systemKey("k_lock", 17, "Lock", "lock", model.OpLock),
	)
	pages := model.List[model.Page]{{ID: "apps", Name: "Apps", Kind: model.PageKeys, Keys: keys}}
	if len(more) > 0 {
		pages = append(pages, model.Page{ID: "apps_2", Name: "Apps 2", Kind: model.PageKeys, Keys: more})
	}
	if hasAgent {
		pages = append(pages, model.Page{ID: "sessions", Name: "Sessions", Kind: model.PageSessions, Keys: model.List[model.Key]{}})
	}
	return model.Config{
		Version: model.ConfigVersion,
		Settings: model.Settings{
			Port:       defaultPort,
			AdminPort:  defaultAdminPort,
			FollowApp:  true,
			KeepAwake:  true,
			ExtraHosts: model.List[string]{},
			Claude:     model.ClaudeSettings{Hold: model.HoldHandoff},
			Codex:      model.CodexSettings{Ask: true},
			Look:       model.LookSettings{Style: model.StyleGlass, Theme: model.ThemeTide},
			Git:        model.GitSettings{Show: true, GitHub: false},
			Talk:       model.TalkSettings{Keep: false},
			Usage:      model.UsageSettings{Codex: false},
			Push:       model.PushSettings{On: false},
			Input:      model.InputSettings{On: false},
		},
		Projects: model.List[model.Project]{},
		Prompts:  model.List[model.Prompt]{},
		Reasons:  model.List[model.Reason]{},
		Profiles: model.List[model.Profile]{{ID: "main", Name: "Main", Apps: model.List[string]{}, Pages: pages}},
		Macros:   model.List[model.Macro]{},
		Styles:   model.List[model.DeckStyle]{},
	}
}

func systemKey(id string, slot int, label, symbol, op string) model.Key {
	return model.Key{
		ID:     id,
		Slot:   slot,
		W:      1,
		H:      1,
		Label:  label,
		Icon:   model.Icon{Type: model.IconSymbol, Value: symbol},
		Action: model.Action{Type: model.ActSystem, Op: op},
	}
}

// truncate cuts s to at most n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
