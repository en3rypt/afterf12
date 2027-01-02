// Package fake is an in-memory Platform for tests and for the mock server.
package fake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
)

// Call is one recorded side effect. The context is not among the arguments.
type Call struct {
	Method string
	Args   []any
}

// Fake implements platform.Platform in memory. It is safe for concurrent use.
type Fake struct {
	mu          sync.Mutex
	calls       []Call
	failures    map[string]error
	subscribers []func(platform.EventKind)
	running     []string
	front       string
	audio       platform.Audio
	owners      map[int]owner
	env         map[envKey]string
	launchDelay time.Duration
	menu        []platform.MenuItem
	attention   bool
	onMenu      func(id string)
	loginItem   bool
	folder      string // what ChooseFolder returns
	canInput    bool
	inputOn     func() bool // nil: on
	inputInfo   platform.InputInfo
	inputLog    io.Writer // nil: what would be sent is only recorded
}

type owner struct {
	app     platform.App
	openCwd bool
}

type envKey struct {
	pid  int
	name string
}

type ui struct{ f *Fake }

var _ platform.Platform = (*Fake)(nil)

const pinnedCount = 20

var installed = []platform.App{
	app("com.apple.iCal", "Calendar"),
	app("com.apple.Notes", "Notes"),
	app("com.apple.systempreferences", "System Settings"),
	app("com.apple.Terminal", "Terminal"),
	app("com.apple.ActivityMonitor", "Activity Monitor"),
	app("com.googlecode.iterm2", "iTerm"),
	app("us.zoom.xos", "Zoom"),
	app("com.spotify.client", "Spotify"),
	app("com.tinyspeck.slackmacgap", "Slack"),
	app("com.todesktop.230313mzl4w4u92", "Cursor"),
	app("company.thebrowser.dia", "Dia"),
	app("com.anthropic.claudefordesktop", "Claude"),
	app("md.obsidian", "Obsidian"),
	app("com.mitchellh.ghostty", "Ghostty"),
	app("com.apple.Safari", "Safari"),
	app("com.apple.mail", "Mail"),
	app("com.apple.MobileSMS", "Messages"),
	app("com.apple.Music", "Music"),
	app("com.apple.Preview", "Preview"),
	app("com.apple.reminders", "Reminders"),
	app("com.docker.docker", "Docker"),
	app("com.figma.Desktop", "Figma"),
	app("com.apple.dt.Xcode", "Xcode"),
	app("com.apple.TextEdit", "TextEdit"),
}

var palette = []color.NRGBA{
	{0x4C, 0x8B, 0xF5, 0xFF},
	{0xE5, 0x53, 0x3D, 0xFF},
	{0x37, 0xA6, 0x6B, 0xFF},
	{0xC9, 0xA2, 0x27, 0xFF},
	{0x8F, 0x6A, 0xD8, 0xFF},
	{0x5B, 0x64, 0x70, 0xFF},
}

func app(id, name string) platform.App {
	return platform.App{ID: id, Name: name, Path: "/Applications/" + name + ".app"}
}

func lookup(id string) (platform.App, bool) {
	for _, a := range installed {
		if a.ID == id {
			return a, true
		}
	}
	return platform.App{}, false
}

// New returns a Fake with a few apps running.
func New() *Fake {
	return &Fake{
		failures: map[string]error{},
		owners:   map[int]owner{},
		env:      map[envKey]string{},
		running: []string{
			"com.apple.Notes",
			"com.tinyspeck.slackmacgap",
			"com.todesktop.230313mzl4w4u92",
			"com.googlecode.iterm2",
		},
		front: "com.apple.Notes",
		// Allowed, so that the program with -fake notes what it would send.
		canInput:  true,
		inputInfo: platform.InputInfo{Pane: "Accessibility", Stable: true, App: true},
		audio:     platform.Audio{Volume: 38, HasMic: true, HasVolume: true},
	}
}

// Calls returns the side-effect calls made so far, in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// CallsTo returns the recorded calls of one method.
func (f *Fake) CallsTo(method string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Call
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// Reset clears calls and failures and keeps the state.
func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
	clear(f.failures)
}

// Fail makes every later call of method return err. A nil err clears it.
func (f *Fake) Fail(method string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.failures, method)
		return
	}
	f.failures[method] = err
}

// SetLaunchDelay makes OpenApp return at once and apply its effect after d.
func (f *Fake) SetLaunchDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launchDelay = d
}

// SetRunning replaces the running apps and emits AppsChanged.
func (f *Fake) SetRunning(ids ...string) {
	f.mu.Lock()
	f.running = slices.Clone(ids)
	f.mu.Unlock()
	f.Emit(platform.AppsChanged)
}

// SetFront changes the front app and emits FrontChanged.
func (f *Fake) SetFront(id string) {
	f.mu.Lock()
	f.front = id
	f.mu.Unlock()
	f.Emit(platform.FrontChanged)
}

// SetAudio replaces the audio state and emits AudioChanged.
func (f *Fake) SetAudio(a platform.Audio) {
	f.mu.Lock()
	a.Volume = clampVolume(a.Volume)
	f.audio = a
	f.mu.Unlock()
	f.Emit(platform.AudioChanged)
}

// SetOwner sets what OwnerApp returns for pid.
func (f *Fake) SetOwner(pid int, app platform.App, openCwd bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owners[pid] = owner{app, openCwd}
}

// SetEnv sets what ProcessEnv returns for the variable name of pid.
func (f *Fake) SetEnv(pid int, name, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.env[envKey{pid, name}] = value
}

// SetCanInput sets what CanInput reports.
func (f *Fake) SetCanInput(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.canInput = on
}

// SetInputOn gives the fake the switch that the three Send functions look at.
// Without it, it counts as on.
func (f *Fake) SetInputOn(on func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputOn = on
}

// SetInputInfo sets what InputInfo returns.
func (f *Fake) SetInputInfo(info platform.InputInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputInfo = info
}

// NoteInput makes the fake write one JSON object and a line break to w for each
// call of AskInput and of the three Send functions that is not refused, from now
// on.
func (f *Fake) NoteInput(w io.Writer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputLog = w
}

// Emit delivers an event to every subscriber before returning.
func (f *Fake) Emit(k platform.EventKind) {
	f.mu.Lock()
	subscribers := slices.Clone(f.subscribers)
	f.mu.Unlock()
	for _, s := range subscribers {
		s(k)
	}
}

// Menu returns the menu last set through the UI.
func (f *Fake) Menu() []platform.MenuItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.menu)
}

// Attention returns the attention flag last set through the UI.
func (f *Fake) Attention() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attention
}

// ClickMenu calls onMenu. It does nothing before Run.
func (f *Fake) ClickMenu(id string) {
	f.mu.Lock()
	onMenu := f.onMenu
	f.mu.Unlock()
	if onMenu != nil {
		onMenu(id)
	}
}

// Slug returns name in lower case with every run of other characters than
// a-z and 0-9 turned into one hyphen.
func Slug(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			gap = false
		} else if !gap {
			b.WriteByte('-')
			gap = true
		}
	}
	return b.String()
}

// IconPNG draws a square icon of px pixels whose colour follows from name.
func IconPNG(name string, px int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	lo, hi := px*5/100, px*95/100
	fill := image.NewUniform(palette[hash(name)%uint32(len(palette))])
	draw.Draw(img, image.Rect(lo, lo, hi, hi), fill, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

func hash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

func clampVolume(v int) int {
	return min(max(v, 0), 100)
}

// record notes a side effect and returns the failure set for it.
func (f *Fake) record(method string, args ...any) error {
	f.calls = append(f.calls, Call{Method: method, Args: args})
	return f.failures[method]
}

// OS returns "macos".
func (f *Fake) OS() string { return "macos" }

// Run offers the fake UI and blocks until ctx ends.
func (f *Fake) Run(ctx context.Context, ready func(platform.UI), onMenu func(id string)) error {
	f.mu.Lock()
	err := f.failures["Run"]
	if err == nil {
		f.onMenu = onMenu
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	ready(ui{f})
	<-ctx.Done()
	return nil
}

func (u ui) SetMenu(items []platform.MenuItem) {
	u.f.mu.Lock()
	defer u.f.mu.Unlock()
	u.f.menu = slices.Clone(items)
}

func (u ui) SetAttention(on bool) {
	u.f.mu.Lock()
	defer u.f.mu.Unlock()
	u.f.attention = on
}

// Subscribe adds a receiver of events.
func (f *Fake) Subscribe(fn func(platform.EventKind)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscribers = append(f.subscribers, fn)
}

// InstalledApps returns every app of the fake.
func (f *Fake) InstalledApps() ([]platform.App, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["InstalledApps"]; err != nil {
		return nil, err
	}
	return slices.Clone(installed), nil
}

// PinnedApps returns the apps in the fake's Dock.
func (f *Fake) PinnedApps() ([]platform.App, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["PinnedApps"]; err != nil {
		return nil, err
	}
	return slices.Clone(installed[:pinnedCount]), nil
}

// RunningApps returns the running apps.
func (f *Fake) RunningApps() []platform.App {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []platform.App
	for _, id := range f.running {
		a, ok := lookup(id)
		if !ok {
			a = platform.App{ID: id}
		}
		out = append(out, a)
	}
	return out
}

// FrontApp returns the front app, if there is one.
func (f *Fake) FrontApp() (platform.App, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.front == "" {
		return platform.App{}, false
	}
	a, ok := lookup(f.front)
	if !ok {
		a = platform.App{ID: f.front}
	}
	return a, true
}

// IconPNG returns the drawn icon of the app at appPath.
func (f *Fake) IconPNG(appPath string, px int) ([]byte, error) {
	f.mu.Lock()
	err := f.failures["IconPNG"]
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, a := range installed {
		if a.Path == appPath {
			return IconPNG(a.Name, px), nil
		}
	}
	return nil, platform.ErrAppNotFound
}

// OpenApp starts the app, or brings it to the front.
func (f *Fake) OpenApp(_ context.Context, id string) error {
	f.mu.Lock()
	err := f.record("OpenApp", id)
	delay := f.launchDelay
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if _, ok := lookup(id); !ok {
		return platform.ErrAppNotFound
	}
	if delay > 0 {
		time.AfterFunc(delay, func() { f.launch(id) })
		return nil
	}
	f.launch(id)
	return nil
}

func (f *Fake) launch(id string) {
	f.mu.Lock()
	if !slices.Contains(f.running, id) {
		f.running = append(f.running, id)
	}
	f.front = id
	f.mu.Unlock()
	f.Emit(platform.AppsChanged)
	f.Emit(platform.FrontChanged)
}

// OpenPath records the path.
func (f *Fake) OpenPath(_ context.Context, path, appID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("OpenPath", path, appID)
}

// OpenURL records the URL.
func (f *Fake) OpenURL(_ context.Context, url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("OpenURL", url)
}

// Audio returns the audio state.
func (f *Fake) Audio() (platform.Audio, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["Audio"]; err != nil {
		return platform.Audio{}, err
	}
	return f.audio, nil
}

func (f *Fake) changeAudio(method string, arg any, change func(*platform.Audio)) error {
	f.mu.Lock()
	err := f.record(method, arg)
	if err == nil {
		change(&f.audio)
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	f.Emit(platform.AudioChanged)
	return nil
}

// SetVolume sets the volume, clamped to 0–100. Above 0 it also unmutes, like the
// real one.
func (f *Fake) SetVolume(pct int) error {
	return f.changeAudio("SetVolume", pct, func(a *platform.Audio) {
		a.Volume = clampVolume(pct)
		if a.Volume > 0 {
			a.Muted = false
		}
	})
}

// SetMuted mutes or unmutes the output.
func (f *Fake) SetMuted(on bool) error {
	return f.changeAudio("SetMuted", on, func(a *platform.Audio) { a.Muted = on })
}

// SetMicMuted mutes or unmutes the microphone.
func (f *Fake) SetMicMuted(on bool) error {
	return f.changeAudio("SetMicMuted", on, func(a *platform.Audio) { a.MicMuted = on })
}

// Lock records a screen lock.
func (f *Fake) Lock() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("Lock")
}

// SetClipboard records the text.
func (f *Fake) SetClipboard(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("SetClipboard", text)
}

// RunShortcut records the shortcut name.
func (f *Fake) RunShortcut(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("RunShortcut", name)
}

// OwnerApp returns what SetOwner set for pid.
func (f *Fake) OwnerApp(pid int, _ string) (platform.App, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["OwnerApp"]; err != nil {
		return platform.App{}, false, err
	}
	o, ok := f.owners[pid]
	if !ok {
		return platform.App{}, false, errors.New("no owner app")
	}
	return o.app, o.openCwd, nil
}

// ProcessEnv returns what SetEnv set for pid and name.
func (f *Fake) ProcessEnv(pid int, name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value, ok := f.env[envKey{pid, name}]
	return value, ok
}

// QRMatrix returns a 21×21 pattern that follows from text. It is not a
// readable QR code.
func (f *Fake) QRMatrix(text string) ([][]bool, error) {
	f.mu.Lock()
	err := f.failures["QRMatrix"]
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	matrix := make([][]bool, 21)
	for row := range matrix {
		matrix[row] = make([]bool, 21)
		for col := range matrix[row] {
			matrix[row][col] = hash(text+strconv.Itoa(row)+","+strconv.Itoa(col))%2 == 0
		}
	}
	return matrix, nil
}

// Hostname returns "macbook.local".
func (f *Fake) Hostname() string { return "macbook.local" }

// KeepResponsive records the request.
func (f *Fake) KeepResponsive(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("KeepResponsive", on)
}

// SetFolder sets what ChooseFolder returns: "" as if the user gave up.
func (f *Fake) SetFolder(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.folder = path
}

// ChooseFolder shows no window. It returns what SetFolder was given.
func (f *Fake) ChooseFolder(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ChooseFolder"); err != nil {
		return "", err
	}
	return f.folder, nil
}

// LoginItem reports what SetLoginItem last set.
func (f *Fake) LoginItem() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loginItem
}

// SetLoginItem turns start at login on or off.
func (f *Fake) SetLoginItem(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.record("SetLoginItem", on)
	if err == nil {
		f.loginItem = on
	}
	return err
}

// CanInput reports what SetCanInput last set, true at first.
func (f *Fake) CanInput() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.canInput
}

// AskInput records the request. It changes nothing.
func (f *Fake) AskInput() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("AskInput")
	f.note(struct {
		Ask bool `json:"ask"`
	}{true})
}

// InputInfo reports what SetInputInfo last set.
func (f *Fake) InputInfo() platform.InputInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inputInfo
}

// note writes one line for NoteInput's writer. The lock is held, so that lines
// stay whole and in the order of the calls.
func (f *Fake) note(line any) {
	if f.inputLog != nil {
		// A writer that fails leaves a line out, which its reader sees.
		_ = json.NewEncoder(f.inputLog).Encode(line)
	}
}

// send notes what would be sent. It refuses as the real platform does: without
// the switch or the permission, and, when app names one, while another app is in
// front. Then comes the failure set for method. What is refused or fails is
// neither recorded nor written. Nothing is ever sent.
func (f *Fake) send(method, app string, line any, args ...any) error {
	f.mu.Lock()
	inputOn := f.inputOn
	f.mu.Unlock()
	// Asked without the lock, so that it may call the fake.
	on := inputOn == nil || inputOn()

	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case !on || !f.canInput:
		return platform.ErrInputNotAllowed
	case app != "" && app != model.AnyApp && app != f.front:
		a, _ := lookup(app) // without a name if the fake doesn't have it
		return platform.OnlyIn(a.Name)
	}
	if err := f.failures[method]; err != nil {
		return err
	}
	f.calls = append(f.calls, Call{Method: method, Args: args})
	f.note(line)
	return nil
}

// SendKeys records the shortcut and the app. Nothing is sent.
func (f *Fake) SendKeys(_ context.Context, keys, app string) error {
	return f.send("SendKeys", app, struct {
		Keys string `json:"keys"`
		App  string `json:"app"`
	}{keys, app}, keys, app)
}

// SendText records the text, whether Return would follow, and the app. Nothing
// is typed. As the real one, it refuses a text that names no app.
func (f *Fake) SendText(_ context.Context, text string, enter bool, app string) error {
	if app == "" {
		return platform.ErrInputApp
	}
	return f.send("SendText", app, struct {
		Text  string `json:"text"`
		Enter bool   `json:"enter"`
		App   string `json:"app"`
	}{text, enter, app}, text, enter, app)
}

// SendMedia records the media key, which names no app. Nothing is sent.
func (f *Fake) SendMedia(op string) error {
	return f.send("SendMedia", "", struct {
		Media string `json:"media"`
	}{op}, op)
}
