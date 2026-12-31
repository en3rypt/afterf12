package platform

import "context"

// Unsupported implements Platform. OS "", bools false, slices nil, everything else ErrUnsupported.
// Run calls ready(noopUI{}) then waits for ctx. Subscribe, KeepResponsive, AskInput do nothing.
// InputInfo is empty.
type Unsupported struct{}

var _ Platform = Unsupported{}

type noopUI struct{}

func (noopUI) SetMenu([]MenuItem) {}

func (noopUI) SetAttention(bool) {}

// OS returns "".
func (Unsupported) OS() string { return "" }

// Run offers a UI that does nothing and waits for ctx to end.
func (Unsupported) Run(ctx context.Context, ready func(UI), _ func(id string)) error {
	ready(noopUI{})
	<-ctx.Done()
	return nil
}

// Subscribe does nothing.
func (Unsupported) Subscribe(func(EventKind)) {}

// InstalledApps returns ErrUnsupported.
func (Unsupported) InstalledApps() ([]App, error) { return nil, ErrUnsupported }

// PinnedApps returns ErrUnsupported.
func (Unsupported) PinnedApps() ([]App, error) { return nil, ErrUnsupported }

// RunningApps returns nil.
func (Unsupported) RunningApps() []App { return nil }

// FrontApp reports no front app.
func (Unsupported) FrontApp() (App, bool) { return App{}, false }

// IconPNG returns ErrUnsupported.
func (Unsupported) IconPNG(string, int) ([]byte, error) { return nil, ErrUnsupported }

// OpenApp returns ErrUnsupported.
func (Unsupported) OpenApp(context.Context, string) error { return ErrUnsupported }

// OpenPath returns ErrUnsupported.
func (Unsupported) OpenPath(context.Context, string, string) error { return ErrUnsupported }

// OpenURL returns ErrUnsupported.
func (Unsupported) OpenURL(context.Context, string) error { return ErrUnsupported }

// Audio returns ErrUnsupported.
func (Unsupported) Audio() (Audio, error) { return Audio{}, ErrUnsupported }

// SetVolume returns ErrUnsupported.
func (Unsupported) SetVolume(int) error { return ErrUnsupported }

// SetMuted returns ErrUnsupported.
func (Unsupported) SetMuted(bool) error { return ErrUnsupported }

// SetMicMuted returns ErrUnsupported.
func (Unsupported) SetMicMuted(bool) error { return ErrUnsupported }

// Lock returns ErrUnsupported.
func (Unsupported) Lock() error { return ErrUnsupported }

// SetClipboard returns ErrUnsupported.
func (Unsupported) SetClipboard(string) error { return ErrUnsupported }

// RunShortcut returns ErrUnsupported.
func (Unsupported) RunShortcut(context.Context, string) error { return ErrUnsupported }

// OwnerApp returns ErrUnsupported.
func (Unsupported) OwnerApp(int, string) (App, bool, error) { return App{}, false, ErrUnsupported }

// ProcessEnv reports no variable.
func (Unsupported) ProcessEnv(int, string) (string, bool) { return "", false }

// QRMatrix returns ErrUnsupported.
func (Unsupported) QRMatrix(string) ([][]bool, error) { return nil, ErrUnsupported }

// Hostname returns "".
func (Unsupported) Hostname() string { return "" }

// KeepResponsive does nothing.
func (Unsupported) KeepResponsive(bool) {}

// ChooseFolder returns ErrUnsupported.
func (Unsupported) ChooseFolder(context.Context) (string, error) { return "", ErrUnsupported }

// LoginItem returns false.
func (Unsupported) LoginItem() bool { return false }

// SetLoginItem returns ErrUnsupported.
func (Unsupported) SetLoginItem(bool) error { return ErrUnsupported }

// CanInput returns false.
func (Unsupported) CanInput() bool { return false }

// AskInput does nothing.
func (Unsupported) AskInput() {}

// InputInfo returns the empty value.
func (Unsupported) InputInfo() InputInfo { return InputInfo{} }

// SendKeys returns ErrUnsupported.
func (Unsupported) SendKeys(context.Context, string, string) error { return ErrUnsupported }

// SendText returns ErrUnsupported.
func (Unsupported) SendText(context.Context, string, bool, string) error { return ErrUnsupported }

// SendMedia returns ErrUnsupported.
func (Unsupported) SendMedia(string) error { return ErrUnsupported }
