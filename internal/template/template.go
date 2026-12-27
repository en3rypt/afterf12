// Package template writes and reads the file of a template, section 72: some
// pages and what their keys need. It only calculates. It touches no file, no
// network and no configuration. It reads the home folder and the user's short
// name from the environment.
package template

import (
	"reflect"
	"slices"
	"strings"
	"unicode"

	"deck/internal/model"
)

const (
	fileKind   = "deck-template"
	fileFormat = 1
	maxBytes   = 256 << 10
	maxName    = 40
	maxNote    = 300
)

// The file is made of these types and of no others: a field of the
// configuration goes into a template only by being listed here and copied in
// Export (72.1).
type (
	file struct {
		Kind     string            `json:"kind"`
		Format   int               `json:"format"`
		Name     string            `json:"name"`
		Note     string            `json:"note"`
		Apps     map[string]string `json:"apps"` // app ID to name
		Projects []fileProject     `json:"projects"`
		Prompts  []filePrompt      `json:"prompts"`
		Macros   []fileMacro       `json:"macros"`
		Pages    []filePage        `json:"pages"`
	}

	// fileProject has neither the name nor the folder of a project.
	fileProject struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	filePrompt struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
	}

	fileMacro struct {
		ID      string     `json:"id"`
		Name    string     `json:"name"`
		Project string     `json:"project,omitempty"`
		Icon    fileIcon   `json:"icon"`
		Steps   []fileStep `json:"steps"`
	}

	fileStep struct {
		Type       string `json:"type"`
		Label      string `json:"label,omitempty"`
		TimeoutMs  int    `json:"timeoutMs,omitempty"`
		OnError    string `json:"onError,omitempty"`
		App        string `json:"app,omitempty"`
		Wait       string `json:"wait,omitempty"`
		Path       string `json:"path,omitempty"`
		URL        string `json:"url,omitempty"`
		Script     string `json:"script,omitempty"`
		Cwd        string `json:"cwd,omitempty"`
		Detach     bool   `json:"detach,omitempty"`
		UnlessPort int    `json:"unlessPort,omitempty"`
		Port       int    `json:"port,omitempty"`
		Ms         int    `json:"ms,omitempty"`
		Text       string `json:"text,omitempty"`
		Name       string `json:"name,omitempty"`
		Op         string `json:"op,omitempty"`
		Value      *bool  `json:"value,omitempty"`
		Project    string `json:"project,omitempty"`
		Prompt     string `json:"prompt,omitempty"`
		Mode       string `json:"mode,omitempty"`
	}

	filePage struct {
		ID   string    `json:"id"`
		Name string    `json:"name"`
		Kind string    `json:"kind"`
		Keys []fileKey `json:"keys"`
	}

	// fileKey has no ID: every key gets a new one.
	fileKey struct {
		Slot   int        `json:"slot"`
		W      int        `json:"w"`
		H      int        `json:"h"`
		Label  string     `json:"label"`
		Icon   fileIcon   `json:"icon"`
		Hold   bool       `json:"hold"`
		Action fileAction `json:"action"`
	}

	fileIcon struct {
		Type  string `json:"type"`
		Value string `json:"value,omitempty"`
	}

	// fileAction has no profile: a template holds none.
	fileAction struct {
		Type    string `json:"type"`
		App     string `json:"app,omitempty"`
		URL     string `json:"url,omitempty"`
		Macro   string `json:"macro,omitempty"`
		Op      string `json:"op,omitempty"`
		Text    string `json:"text,omitempty"`
		Name    string `json:"name,omitempty"`
		Page    string `json:"page,omitempty"`
		Project string `json:"project,omitempty"`
		Prompt  string `json:"prompt,omitempty"`
		Mode    string `json:"mode,omitempty"`
		Agent   string `json:"agent,omitempty"`
		Script  string `json:"script,omitempty"`
		Every   int    `json:"every,omitempty"`
	}
)

// The kinds of key and of step that this program knows. A key or a macro with
// any other is left out on reading.
var (
	knownActions = set(
		model.ActApp, model.ActURL, model.ActMacro, model.ActSystem, model.ActClipboard,
		model.ActShortcut, model.ActPage, model.ActProfile, model.ActClaudeApprovals,
		model.ActClaudeNew, model.ActClaudePrompt, model.ActSliderVolume,
		model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock,
		model.ActWidgetUsage, model.ActWidgetScript,
	)
	knownSteps = set(
		model.StepAppOpen, model.StepPathOpen, model.StepURLOpen, model.StepShell,
		model.StepWaitPort, model.StepWaitHTTP, model.StepWaitApp, model.StepDelay,
		model.StepClipboard, model.StepShortcut, model.StepSystem, model.StepClaudeNew,
	)
	knownOps = set(
		model.OpVolumeUp, model.OpVolumeDown, model.OpVolumeMute, model.OpMicMute, model.OpLock,
	)
)

// The types of icon that this program knows. One with any other, or with a
// symbol or a field that is not known, is read as the usual one.
var knownIcons = set(model.IconAuto, model.IconApp, model.IconSymbol, model.IconText)

// noOwnSwitch are the kinds of key that come switched on: they run nothing and
// open nothing, or what they run or send has the switch (72.3). Every other
// kind, also one added later, comes switched off.
var noOwnSwitch = set(
	model.ActPage, model.ActSystem, model.ActSliderVolume, model.ActClaudeApprovals,
	model.ActWidgetSessions, model.ActWidgetGit, model.ActWidgetClock, model.ActWidgetUsage,
	model.ActMacro, model.ActClaudePrompt,
)

func set(names ...string) map[string]bool {
	s := make(map[string]bool, len(names))
	for _, n := range names {
		s[n] = true
	}
	return s
}

// The names of the fields of the file, as written. encoding/json would also
// take another case of a name, so names are compared with these.
var (
	topNames     = fieldNames(file{})
	projectNames = fieldNames(fileProject{})
	promptNames  = fieldNames(filePrompt{})
	macroNames   = fieldNames(fileMacro{})
	stepNames    = fieldNames(fileStep{})
	pageNames    = fieldNames(filePage{})
	keyNames     = fieldNames(fileKey{})
	iconNames    = fieldNames(fileIcon{})
	actionNames  = fieldNames(fileAction{})
)

func fieldNames(v any) map[string]bool {
	names := map[string]bool{}
	for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		names[name] = true
	}
	return names
}

// hidden reports whether r does not show where it stands, or turns around what
// is shown: a control character but line break and tab, a reversing or a
// zero-width character, or a variation selector.
func hidden(r rune) bool {
	return r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

const (
	joiner   = 0x200D // joins two emoji into one
	selector = 0xFE0F // asks for the coloured form of the sign before it
	keycap   = 0x20E3
)

// emoji reports whether r is a sign that a joiner or the selector can belong to.
func emoji(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r > 0x7F && unicode.In(r, unicode.So, unicode.Sm) ||
		slices.Contains([]rune{0x203C, 0x2049, 0x2139, 0x3030}, r)
}

// hasHidden reports whether s holds a hidden character. The two that belong to
// emoji are none in their place: what they do is seen.
func hasHidden(s string) bool {
	runes := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return 0
		}
		return runes[i]
	}
	for i, r := range runes {
		if !hidden(r) {
			continue
		}
		before, after := at(i-1), at(i+1)
		sign := before >= '0' && before <= '9' || before == '#' || before == '*'
		switch {
		case r == selector && (emoji(before) || sign && after == keycap):
		case r == joiner && emoji(after) && (emoji(before) || before == selector && emoji(at(i-2))):
		default:
			return true
		}
	}
	return false
}
