// Package store keeps the configuration, the paired devices and the local
// tokens in one folder.
package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/history"
	"deck/internal/model"
	"deck/internal/push"
)

// The errors of the package.
var (
	ErrConflict = errors.New("changed in another window")
	ErrNewer    = errors.New("settings were made by a newer version")
	// ErrPhonesLost says that a switch failed after the phones were removed on
	// disk, and that they could not be put back.
	ErrPhonesLost = errors.New("the phones were removed")
)

// errOtherVersion is why an older file is set aside.
var errOtherVersion = errors.New("settings of another version")

// ValidationError says which part of a configuration is wrong.
type ValidationError struct{ Path, Message string }

// Error returns the path and the message.
func (e *ValidationError) Error() string { return e.Path + ": " + e.Message }

const (
	configName  = "config.json"
	devicesName = "devices.json"
	hookName    = "hook.hdr"
	controlName = "control.token"
	logsName    = "logs"
	privateName = "private.json"

	hookPrefix     = "X-Deck-Hook: "
	tokenBytes     = 32
	devicesVersion = 2
	privateVersion = 1
	touchInterval  = 10 * time.Minute
)

type devicesFile struct {
	Version int                      `json:"version"`
	Inst    string                   `json:"inst"`
	Devices model.List[model.Device] `json:"devices"`
}

// privateFile says whether phones connect through the private connection, and
// by which name. It is apart from config.json, so that a save from the editor can
// never change it.
type privateFile struct {
	Version int          `json:"version"`
	On      bool         `json:"on"`
	Name    string       `json:"name"`
	Rule    *PrivateRule `json:"rule,omitempty"`
}

// PrivateRule is the Tailscale rule this program set, or was about to set. It is
// kept until the rule is known to be gone.
type PrivateRule struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

// Store holds the files of one data folder. It is safe for concurrent use.
type Store struct {
	dir     string
	hook    string
	control string
	now     func() time.Time

	mu       sync.Mutex
	config   []byte // the current configuration as JSON
	rev      int
	fresh    bool
	kept     string // the name under which unusable settings were kept, until told
	watchers []func(model.Config, int)
	devices  devicesFile
	private  privateFile
	history  history.Log

	certificate       Certificate // empty unless usable
	certificateOn     bool        // there is a certificate.json
	certificateUsable bool

	notify    pushFile  // empty while notifications are off
	notifyKey *push.Key // of notify.Key, nil while there is none

	dirty   bool      // a LastSeen is not yet on disk
	written time.Time // last write of devices.json
}

// Open reads the data folder dir and creates what is missing, except
// config.json.
func Open(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("store: no data folder")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{dir, filepath.Join(dir, logsName)} {
		if err := makeDir(d); err != nil {
			return nil, err
		}
	}
	if err := removeTemps(dir); err != nil {
		return nil, err
	}
	if err := restrictFiles(dir); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, now: time.Now, rev: 1}
	// First, so that a folder of a newer version stays as it was.
	if err := s.openPrivate(); err != nil {
		return nil, err
	}
	if err := s.openCertificate(); err != nil {
		return nil, err
	}
	if err := s.openPush(); err != nil {
		return nil, err
	}
	if err := s.openConfig(); err != nil {
		return nil, err
	}
	s.openHistory()
	if err := s.openDevices(); err != nil {
		return nil, err
	}
	// Only now, so that a folder of a newer version stays as it was.
	if err := removeKeyBackups(dir); err != nil {
		return nil, err
	}
	if err := s.settlePush(); err != nil {
		return nil, err
	}
	if s.hook, err = openToken(dir, hookName, hookPrefix, "\n"); err != nil {
		return nil, err
	}
	if s.control, err = openToken(dir, controlName, "", ""); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) openConfig() error {
	c, ok, aside, err := load(s.dir, configName, true, parseConfig)
	if err != nil {
		return err
	}
	s.fresh, s.kept = !ok, aside
	s.config, err = json.Marshal(c)
	return err
}

func (s *Store) openDevices() error {
	d, ok, _, err := load(s.dir, devicesName, false, parseDevices)
	if err != nil {
		return err
	}
	if ok {
		s.devices = d
		return nil
	}
	return s.writeDevices(devicesFile{Version: devicesVersion, Inst: model.NewID("i")})
}

// openPrivate reads private.json. A missing file means off. A file that cannot
// be understood means on without a name: phones then cannot connect, but the
// port is never opened to the network by itself.
func (s *Store) openPrivate() error {
	data, err := os.ReadFile(filepath.Join(s.dir, privateName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	version, verr := readVersion(data)
	if verr == nil && version > privateVersion {
		return fmt.Errorf("%s: %w", privateName, ErrNewer)
	}
	var p privateFile
	if verr != nil || model.DecodeStrict(bytes.NewReader(data), &p) != nil || p.Version != privateVersion {
		slog.Warn("store: file is unusable, the network port stays closed", "file", privateName)
		p = privateFile{Version: privateVersion, On: true}
	}
	s.private = p
	return nil
}

func parseConfig(data []byte) (model.Config, error) {
	var c model.Config
	version, err := readVersion(data)
	if err != nil {
		return c, err
	}
	if version > model.ConfigVersion {
		return c, ErrNewer
	}
	// No version at all is for Validate to refuse.
	if version >= 1 && version < model.ConfigVersion {
		return c, errOtherVersion
	}
	if err := model.DecodeStrict(bytes.NewReader(data), &c); err != nil {
		return c, err
	}
	if verr := Validate(c); verr != nil {
		return c, verr
	}
	return c, nil
}

// parseDevices never puts the content of the file into an error, because the
// file holds device keys.
func parseDevices(data []byte) (devicesFile, error) {
	var d devicesFile
	version, err := readVersion(data)
	if err != nil {
		return d, errors.New("not valid JSON")
	}
	if version > devicesVersion {
		return d, ErrNewer
	}
	if model.DecodeStrict(bytes.NewReader(data), &d) != nil || d.Version != devicesVersion || d.Inst == "" {
		return d, errors.New("not a device list")
	}
	for i := range d.Devices {
		d.Devices[i].May = cloneMay(d.Devices[i].May)
	}
	return d, nil
}

// readVersion reads only the version and ignores everything else.
func readVersion(data []byte) (float64, error) {
	var head struct {
		Version float64 `json:"version"`
	}
	err := json.Unmarshal(data, &head)
	return head.Version, err
}

// openToken returns the token in the file name, which holds prefix, the token
// and suffix. A missing or damaged file gets a new token.
func openToken(dir, name, prefix, suffix string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if token, ok := parseToken(data, prefix); ok {
		return token, nil
	}
	token := model.NewToken(tokenBytes)
	if err := writeAtomic(dir, name, []byte(prefix+token+suffix), false); err != nil {
		return "", err
	}
	return token, nil
}

// parseToken returns the token that follows prefix in the content of a token
// file. ok is false if there is none.
func parseToken(data []byte, prefix string) (token string, ok bool) {
	token, ok = strings.CutPrefix(strings.TrimSpace(string(data)), prefix)
	if !ok {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != tokenBytes {
		return "", false
	}
	return token, true
}

// Peek reads what a second launch needs. It changes nothing on disk.
func Peek(dir string) (controlToken string, adminPort int) {
	if data, err := os.ReadFile(filepath.Join(dir, controlName)); err == nil {
		controlToken, _ = parseToken(data, "")
	}
	var head struct {
		Settings struct {
			AdminPort int `json:"adminPort"`
		} `json:"settings"`
	}
	adminPort = defaultAdminPort
	data, err := os.ReadFile(filepath.Join(dir, configName))
	if err == nil && json.Unmarshal(data, &head) == nil {
		if p := head.Settings.AdminPort; p >= minPort && p <= maxPortNum {
			adminPort = p
		}
	}
	return controlToken, adminPort
}

// TakeKept returns, once, the name under which settings that could not be read
// were kept when the folder was opened, or "".
func (s *Store) TakeKept() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.kept
	s.kept = ""
	return kept
}

// Fresh reports whether there is no config.json yet.
func (s *Store) Fresh() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fresh
}

// Config returns a copy of the configuration and its revision.
func (s *Store) Config() (model.Config, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return decodeConfig(s.config), s.rev
}

// decodeConfig decodes JSON that this package encoded itself.
func decodeConfig(data []byte) model.Config {
	var c model.Config
	if err := json.Unmarshal(data, &c); err != nil {
		panic(fmt.Sprintf("store: decode own configuration: %v", err))
	}
	return c
}

// SaveConfig validates and writes c, if rev is the current revision, and
// returns the new revision. It also makes or removes push.json, as the switch
// for notifications in c says, and notes the change in the history.
func (s *Store) SaveConfig(c model.Config, rev int) (int, error) {
	return s.SaveConfigAs(c, rev, "")
}

// SaveConfigAs saves c as SaveConfig does. what, if not empty, is what the
// history calls the change.
func (s *Store) SaveConfigAs(c model.Config, rev int, what string) (int, error) {
	if verr := Validate(c); verr != nil {
		return 0, verr
	}
	data, newRev, watchers, err := s.saveConfig(c, rev, what)
	if err != nil {
		return 0, err
	}
	for _, fn := range watchers {
		fn(decodeConfig(data), newRev)
	}
	return newRev, nil
}

func (s *Store) saveConfig(c model.Config, rev int, what string) ([]byte, int, []func(model.Config, int), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rev != s.rev {
		return nil, 0, nil, ErrConflict
	}
	data, err := json.Marshal(c)
	if err != nil {
		return nil, 0, nil, err
	}
	// Before the configuration, so that a switch that is stored as on has its key,
	// and one stored as off has no file.
	before := s.notify
	if err := s.switchPush(c.Settings.Push.On); err != nil {
		return nil, 0, nil, err
	}
	if err := writeJSON(s.dir, configName, c, true); err != nil {
		// The switch stays as it was, and so does its file.
		if perr := s.writePush(before); perr != nil {
			slog.Warn("store: could not write "+pushName, "err", perr)
		}
		return nil, 0, nil, err
	}
	// The first configuration of a folder has nothing before it.
	if !s.fresh {
		s.note(decodeConfig(s.config), c, what)
	}
	s.config = data
	s.fresh = false
	s.rev++
	return data, s.rev, slices.Clone(s.watchers), nil
}

// OnConfig adds a function that is called after each save.
func (s *Store) OnConfig(fn func(model.Config, int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers = append(s.watchers, fn)
}

// Inst returns the ID of this installation.
func (s *Store) Inst() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.devices.Inst
}

// Devices returns a copy of the paired devices.
func (s *Store) Devices() []model.Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	devices := append([]model.Device{}, s.devices.Devices...)
	for i := range devices {
		devices[i].May = cloneMay(devices[i].May)
	}
	return devices
}

// May returns what the device may do: the known rights it has, in the order of
// model.Rights. An unknown phone has none.
func (s *Store) May(id string) model.List[string] {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return nil
	}
	var may model.List[string]
	for _, right := range model.Rights() {
		if model.Allows(s.devices.Devices[i].May, right) {
			may = append(may, right)
		}
	}
	return may
}

// cloneMay returns a copy of may as it is held: nil if it is empty, so that a
// phone without rights reads back as it was put.
func cloneMay(may model.List[string]) model.List[string] {
	if len(may) == 0 {
		return nil
	}
	return slices.Clone(may)
}

// DeviceKey returns the key of a paired device.
func (s *Store) DeviceKey(id string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return nil, false
	}
	key, err := base64.RawURLEncoding.DecodeString(s.devices.Devices[i].Key)
	if err != nil || len(key) == 0 {
		return nil, false
	}
	return key, true
}

// PutDevice adds d, or replaces the device with the same ID.
func (s *Store) PutDevice(d model.Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.May = cloneMay(d.May)
	next := s.devices
	next.Devices = slices.Clone(next.Devices)
	if i := s.deviceIndex(d.ID); i >= 0 {
		next.Devices[i] = d
	} else {
		next.Devices = append(next.Devices, d)
	}
	return s.writeDevices(next)
}

// RenameDevice changes the name of a paired device. It reports whether there
// is one with this ID.
func (s *Store) RenameDevice(id, name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return false, nil
	}
	next := s.devices
	next.Devices = slices.Clone(next.Devices)
	next.Devices[i].Name = name
	return true, s.writeDevices(next)
}

// SetDeviceMay replaces the rights of a paired device. It reports whether there
// is one with this ID. Nothing changes if the file cannot be written.
func (s *Store) SetDeviceMay(id string, may model.List[string]) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return false, nil
	}
	next := s.devices
	next.Devices = slices.Clone(next.Devices)
	next.Devices[i].May = cloneMay(may)
	return true, s.writeDevices(next)
}

// DeleteDevice removes a device and its registration for notifications. An
// unknown ID is not an error.
func (s *Store) DeleteDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return nil
	}
	next := s.devices
	next.Devices = slices.Delete(slices.Clone(next.Devices), i, i+1)
	if err := s.writeDevices(next); err != nil {
		return err
	}
	s.dropRemovedPush()
	return nil
}

// withoutPhones removes every phone and then calls change, both with s.mu held. If
// change fails, the phones are written back, and nobody has seen them gone. They go
// first, so that a crash in between never leaves the new connection with phones
// whose keys were made over the old one. It returns the IDs of the phones that are
// gone.
func (s *Store) withoutPhones(change func() error) (gone []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.devices
	none := before
	none.Devices = model.List[model.Device]{}
	if err := writeJSON(s.dir, devicesName, none, false); err != nil {
		return nil, err
	}
	if err = change(); err != nil {
		if writeJSON(s.dir, devicesName, before, false) == nil {
			return nil, err // memory was never changed
		}
		// They are gone from disk, so they go from memory too.
		err = errors.Join(err, ErrPhonesLost)
	}
	s.devices, s.dirty, s.written = none, false, s.now()
	s.dropRemovedPush()
	for _, d := range before.Devices {
		gone = append(gone, d.ID)
	}
	return gone, err
}

// DeleteAllDevices removes every device and every registration for
// notifications. Nothing changes if the file cannot be written, so that a removed
// key can never come back after a restart. A switch of the connection that fails
// does write keys back, but only those it removed for a switch that has then not
// happened.
func (s *Store) DeleteAllDevices() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.devices
	next.Devices = model.List[model.Device]{}
	if err := s.writeDevices(next); err != nil {
		return err
	}
	s.dropRemovedPush()
	return nil
}

// Private reports whether the private connection is on, and the name it is
// reached by.
func (s *Store) Private() (on bool, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.private.On, s.private.Name
}

// SetPrivate records the private connection. Nothing changes if it cannot be
// written.
func (s *Store) SetPrivate(on bool, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setPrivate(on, name)
}

// SwitchToPrivate records the private connection under name, and removes the
// phones with it: both are done, or neither. It returns the IDs of the phones
// that are gone, and ErrPhonesLost if only they could not be kept.
func (s *Store) SwitchToPrivate(name string) (gone []string, err error) {
	return s.withoutPhones(func() error { return s.setPrivate(true, name) })
}

// SwitchFromPrivate records that the private connection is off, and removes the
// phones with it, as SwitchToPrivate does.
func (s *Store) SwitchFromPrivate() (gone []string, err error) {
	return s.withoutPhones(func() error { return s.setPrivate(false, "") })
}

// setPrivate is SetPrivate with s.mu held.
func (s *Store) setPrivate(on bool, name string) error {
	next := s.private
	next.On, next.Name = on, name
	return s.writePrivate(next)
}

// PrivateRule returns the recorded rule. ok is false if there is none.
func (s *Store) PrivateRule() (PrivateRule, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.private.Rule == nil {
		return PrivateRule{}, false
	}
	return *s.private.Rule, true
}

// SetPrivateRule records a rule, or with nil removes the record. Nothing changes
// if it cannot be written.
func (s *Store) SetPrivateRule(r *PrivateRule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.private
	next.Rule = nil
	if r != nil {
		rule := *r
		next.Rule = &rule
	}
	return s.writePrivate(next)
}

// writePrivate writes next and then makes it current. s.mu is held.
func (s *Store) writePrivate(next privateFile) error {
	next.Version = privateVersion
	if err := writeJSON(s.dir, privateName, next, false); err != nil {
		return err
	}
	s.private = next
	return nil
}

// Touch records when a device was last seen. It is written at most every ten
// minutes and on Close.
func (s *Store) Touch(id string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.deviceIndex(id)
	if i < 0 {
		return
	}
	s.devices.Devices[i].LastSeen = model.Ms(t)
	s.dirty = true
	now := s.now()
	if now.Sub(s.written) < touchInterval {
		return
	}
	if err := s.writeDevices(s.devices); err != nil {
		s.written = now
		slog.Warn("store: could not write "+devicesName, "err", err)
	}
}

// deviceIndex must be called with s.mu held.
func (s *Store) deviceIndex(id string) int {
	return slices.IndexFunc(s.devices.Devices, func(d model.Device) bool { return d.ID == id })
}

// writeDevices writes next and then makes it current. It must be called with
// s.mu held, or before the Store is shared.
func (s *Store) writeDevices(next devicesFile) error {
	next.Version = devicesVersion
	if err := writeJSON(s.dir, devicesName, next, false); err != nil {
		return err
	}
	s.devices = next
	s.dirty = false
	s.written = s.now()
	return nil
}

// HookToken returns the token that Claude hooks must send.
func (s *Store) HookToken() string { return s.hook }

// HookHeaderPath returns the file that holds the hook header line.
func (s *Store) HookHeaderPath() string { return filepath.Join(s.dir, hookName) }

// ControlToken returns the token of the local control requests.
func (s *Store) ControlToken() string { return s.control }

// LogDir returns the folder for log files.
func (s *Store) LogDir() string { return filepath.Join(s.dir, logsName) }

// Close writes what is still only in memory.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	return s.writeDevices(s.devices)
}
