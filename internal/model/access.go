package model

import "slices"

// The rights a phone can have.
const (
	MayKeys     = "keys"
	MayMacros   = "macros"
	MayApprove  = "approve"
	MaySessions = "sessions"
	// MayRead shows titles and names, and only over an encrypted connection. It
	// is not part of full control.
	MayRead = "read"
	// MayType presses shortcuts and types stored text, only over an encrypted
	// connection. It is not part of full control.
	MayType = "type"
)

// actionNeeds is the right each action type needs.
var actionNeeds = map[string]string{
	ActApp:             MayKeys,
	ActURL:             MayKeys,
	ActSystem:          MayKeys,
	ActClipboard:       MayKeys,
	ActMacro:           MayMacros,
	ActShortcut:        MayMacros,
	ActClaudeNew:       MaySessions,
	ActClaudePrompt:    MaySessions,
	ActClaudeApprovals: MayApprove,
	ActSliderVolume:    MayKeys,
	ActPage:            "",
	ActProfile:         "",
	ActWidgetSessions:  "",
	ActWidgetGit:       "",
	ActWidgetClock:     "",
	ActWidgetUsage:     "",
	ActWidgetScript:    MayMacros, // a command of the user's, like a macro's
	ActInputKeys:       MayType,
	ActInputText:       MayType,
}

// FullControl returns the rights of full control, in this order.
func FullControl() List[string] {
	return List[string]{MayKeys, MayMacros, MayApprove, MaySessions}
}

// Rights returns every right a phone can have, in this order: those of
// FullControl, MayRead and MayType.
func Rights() List[string] {
	return append(FullControl(), MayRead, MayType)
}

// Allows reports whether may contains need. An empty or unknown need is never allowed.
func Allows(may List[string], need string) bool {
	return slices.Contains(Rights(), need) && slices.Contains(may, need)
}

// ValidMay reports whether may is not nil, holds only known rights and none twice.
func ValidMay(may List[string]) bool {
	if may == nil {
		return false
	}
	known := Rights()
	for i, right := range may {
		if !slices.Contains(known, right) || slices.Contains(may[:i], right) {
			return false
		}
	}
	return true
}

// NeedOf returns the right an action type needs, "" for page, profile and the
// widgets that the phone handles itself. A script widget runs on the computer and
// has a right. ok is false for an unknown type.
func NeedOf(action string) (need string, ok bool) {
	need, ok = actionNeeds[action]
	return need, ok
}
