package platform

// InputError says why a key was not sent, or not all of it. Its text is the one
// for the key and holds nothing of what was to be sent.
type InputError string

func (e InputError) Error() string { return string(e) }

const (
	ErrInputNotAllowed InputError = "Not allowed on this Mac" // the switch or the permission
	ErrInputPassword   InputError = "A password field is active"
	ErrInputLocked     InputError = "The Mac is locked"
	ErrInputHeld       InputError = "A key is held on the Mac"
	ErrInputStopped    InputError = "Stopped: another app came forward"
	ErrInputNoKey      InputError = "Not on this keyboard"
	ErrInputBusy       InputError = "Still typing"
	ErrInputFailed     InputError = "Couldn't send it"
	// The configuration refuses these before.
	ErrInputKeys  InputError = "Not a shortcut"
	ErrInputText  InputError = "Not a text that can be typed"
	ErrInputApp   InputError = "Choose where it may type"
	ErrInputMedia InputError = "Not a media key"
)

// OnlyIn means that another app is in front than the one the key names. name is
// "" for an app that this Mac doesn't have. The app's ID is never told.
func OnlyIn(name string) InputError {
	if name == "" {
		return "App not found"
	}
	return InputError("Only in " + name)
}

// InputInfo is what the editor tells about the permission to send keys.
type InputInfo struct {
	Pane   string // the name in System Settings of this macOS, "" if there is none
	Stable bool   // signed with a certificate, so that a new build keeps the permission
	App    bool   // started as an app, not from a terminal
}
