package store

// A backup is the configuration and nothing else: no phone, key, token or
// certificate, nothing of the private connection and no history. A mark made with
// the control token tells a backup of this data folder from any other. Another
// one is taken as someone else's: nothing of it starts anything by itself.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
)

const (
	backupKind   = brand.ID + "-backup"
	backupFormat = 1
	maxBackup    = 4 << 20
	markPrefix   = brand.ID + "-backup-v1\n"
)

// Why a backup is refused, or not made.
var (
	errNoBackup      = errors.New("This isn't a backup.")
	errBackupDamaged = errors.New("This backup is damaged.")
	errBackupLarge   = errors.New("This file is too large for a backup.")
	errBackupHidden  = errors.New("This backup holds hidden characters, so it isn't opened.")
	errBackupOther   = errors.New("This backup is of another version, so it can't be read.")
)

// versionText is what a version of the program can look like. A file says which
// one saved it, and only such a text goes into a message.
var versionText = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,19}$`)

type backupFile struct {
	Kind   string          `json:"kind"`
	Format int             `json:"format"`
	App    string          `json:"app"` // brand.Version
	At     int64           `json:"at"`
	Config json.RawMessage `json:"config"`
	Mark   string          `json:"mark"` // proves that this computer made it
}

// Backup is what a backup holds, as it may be taken here.
type Backup struct {
	Config model.Config
	At     int64
	App    string
	Own    bool // made here, and not changed since
}

// Backup makes the file of a backup of the configuration.
func (s *Store) Backup(now time.Time) ([]byte, error) {
	s.mu.Lock()
	config := slices.Clone(s.config)
	s.mu.Unlock()
	data, err := json.MarshalIndent(backupFile{
		Kind: backupKind, Format: backupFormat, App: brand.Version, At: model.Ms(now),
		Config: config, Mark: s.mark(config),
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	// What could not be read back is not made.
	if len(data) >= maxBackup {
		return nil, errBackupLarge
	}
	return append(data, '\n'), nil
}

// mark is the mark of a configuration, given as compact JSON.
func (s *Store) mark(config []byte) string {
	m := hmac.New(sha256.New, []byte(s.control))
	m.Write([]byte(markPrefix))
	m.Write(config)
	return hex.EncodeToString(m.Sum(nil))
}

// ReadBackup reads the file of a backup and changes nothing. The configuration
// keeps the ports of this computer. Unless the backup was made here, everything
// that can start something is switched off, and of its settings only the look,
// followApp, keepAwake and clock are taken. Its styles come with its deck. An
// error says why the file is refused.
func (s *Store) ReadBackup(text []byte) (Backup, error) {
	var none Backup
	file, err := openBackup(text)
	if err != nil {
		return none, err
	}
	c, err := parseConfig(file.Config)
	switch {
	case errors.Is(err, ErrNewer):
		return none, newerBackup(file.App)
	case errors.Is(err, errOtherVersion):
		return none, errBackupOther
	case err != nil:
		return none, errBackupDamaged
	}
	// The mark is of the configuration as the file holds it, as it was written.
	var compact bytes.Buffer
	if err := json.Compact(&compact, file.Config); err != nil {
		return none, errBackupDamaged
	}
	own := hmac.Equal([]byte(s.mark(compact.Bytes())), []byte(file.Mark))

	mine, _ := s.Config()
	if own {
		c.Settings.Port, c.Settings.AdminPort = mine.Settings.Port, mine.Settings.AdminPort
	} else {
		if hidden(c) {
			return none, errBackupHidden
		}
		switchOff(&c)
		// Above all the others stays claudePath, which names a program that is run.
		settings := mine.Settings
		settings.Look, settings.FollowApp, settings.KeepAwake = c.Settings.Look, c.Settings.FollowApp, c.Settings.KeepAwake
		settings.Clock = c.Settings.Clock // none of these can start anything
		c.Settings = settings
	}
	if Validate(c) != nil {
		return none, errBackupDamaged
	}
	return Backup{Config: c, At: file.At, App: file.App, Own: own}, nil
}

// openBackup checks the size, the kind and the format of a file.
func openBackup(text []byte) (backupFile, error) {
	var file, none backupFile
	if len(text) > maxBackup {
		return none, errBackupLarge
	}
	var top map[string]json.RawMessage
	var kind, app string
	if json.Unmarshal(text, &top) != nil || json.Unmarshal(top["kind"], &kind) != nil || kind != backupKind {
		return none, errNoBackup
	}
	// A newer format may hold anything, so it is told apart first.
	format, err := strconv.ParseFloat(string(top["format"]), 64)
	switch {
	case format > backupFormat:
		_ = json.Unmarshal(top["app"], &app) // if it is no text, none is named
		return none, newerBackup(app)
	case err != nil || format != backupFormat:
		return none, errBackupDamaged
	}
	if model.DecodeStrict(bytes.NewReader(text), &file) != nil {
		return none, errBackupDamaged
	}
	return file, nil
}

// newerBackup refuses what a newer version saved, which app names.
func newerBackup(app string) error {
	by := ""
	if versionText.MatchString(app) {
		by = " (" + app + ")"
	}
	return errors.New("It was saved by a newer version" + by + ". This one is " + brand.Version + ".")
}

// SwitchedOnKinds returns the kinds of key that come switched on from elsewhere,
// from a template or from someone else's backup: they run nothing and open
// nothing, or what they run or send has the switch (72.3). Every other kind, also
// one added later, comes switched off.
func SwitchedOnKinds() map[string]bool {
	return map[string]bool{
		model.ActPage: true, model.ActSystem: true, model.ActSliderVolume: true, model.ActClaudeApprovals: true,
		model.ActWidgetSessions: true, model.ActWidgetGit: true, model.ActWidgetClock: true, model.ActWidgetUsage: true,
		model.ActMacro: true, model.ActClaudePrompt: true,
	}
}

// switchOff switches off everything in c that can start something.
func switchOff(c *model.Config) {
	on := SwitchedOnKinds()
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			for i := range page.Keys {
				if !on[page.Keys[i].Action.Type] {
					page.Keys[i].Off = true
				}
			}
		}
	}
	for i := range c.Macros {
		c.Macros[i].Off = true
	}
	for i := range c.Prompts {
		c.Prompts[i].Off = true
	}
}

// hidden reports whether something in c that can run or be sent holds a hidden
// character: the fields that are searched in a template, the reasons, which are
// sent to agents, and the folders of the projects, in which things run.
func hidden(c model.Config) bool {
	in := func(texts ...string) bool { return slices.ContainsFunc(texts, model.HasHidden) }
	appIcon := func(i model.Icon) bool { return i.Type == model.IconApp && in(i.Value) }
	if slices.ContainsFunc(c.Prompts, func(p model.Prompt) bool { return in(p.Text) }) {
		return true
	}
	if slices.ContainsFunc(c.Reasons, func(r model.Reason) bool { return in(r.Text) }) ||
		slices.ContainsFunc(c.Projects, func(p model.Project) bool { return in(p.Path) }) {
		return true
	}
	for _, m := range c.Macros {
		if appIcon(m.Icon) || slices.ContainsFunc(m.Steps, func(s model.Step) bool {
			return in(s.App, s.Path, s.URL, s.Script, s.Cwd, s.Text, s.Name, s.Prompt)
		}) {
			return true
		}
	}
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			for _, k := range page.Keys {
				a := k.Action
				if in(a.App, a.URL, a.Text, a.Name, a.Script, a.Prompt, a.Keys) || appIcon(k.Icon) {
					return true
				}
			}
		}
	}
	return false
}
