package main

// What keeps work safe: the history, backups, starting again, saves that fail,
// a sign-in that ends and settings of a newer version or that could not be read.
// The history is kept by the program's own package, and the answers are made by
// its own functions.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/internal/brand"
	"deck/internal/history"
	"deck/internal/httpd"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/store"
)

// The values of -history, -backup, -save, -signin and -reset.
var (
	resetStates   = []string{"ok", "phones", "history"}
	historyStates = []string{"full", "none"}
	backupStates  = []string{"own", "other", "newer", "damaged"}
	saveStates    = []string{"ok", "full", "denied", "slow"}
	signinStates  = []string{"ok", "restarted", "old"}
)

const (
	// A save with -save slow takes this long.
	slowSave = 3 * time.Second
	// The names of the start: the one of the sign-in, and with -signin restarted
	// the one after it.
	mockStart = "s_mock"
	nextStart = "s_mock_again"

	// The program's words for a reset that did only a part.
	msgResetPhones  = "Your deck is new, but the phones couldn't be removed. Remove them under Phones."
	msgResetHistory = "Your deck is new, but its history couldn't be removed."

	// The name under which, with -kept, the settings were kept.
	keptName = "config.json.broken-1767312000"

	newerMessage = "The settings were made by a newer version of " + brand.Name + ", and this one is " +
		brand.Version + ". The file was left as it is, so your deck is still in it. Update " + brand.Name + " to open it."
)

// safeFlags are the flags of this file; a reset returns to them.
type safeFlags struct {
	history, backup, save, signin string
	refuse                        string // a path of the configuration, or ""
	newer                         bool
	kept                          bool
	slow                          time.Duration // of -save slow; tests shorten it
}

func defaultSafeFlags() safeFlags {
	return safeFlags{history: "full", backup: "own", save: "ok", signin: "ok", slow: slowSave}
}

// safeMock is what the mock holds for all this. The mock's lock guards it.
type safeMock struct {
	history   history.Log
	save      string // as -save, and the triggers change it
	start     string
	signedOut bool // every request of the editor answers 401 until a sign-in
	ended     bool // the sign-in has ended once
	backupAt  int64
	kept      string // said with the next sign-in, and then no more
}

// withReset sets -reset.
func withReset(state string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(resetStates, state) {
			return fmt.Errorf("-reset must be one of %s, not %q", strings.Join(resetStates, ", "), state)
		}
		m.resetStart = state
		return nil
	}
}

// withKept sets -kept.
func withKept(kept bool) func(*mock) error {
	return func(m *mock) error {
		m.safeStart.kept = kept
		return nil
	}
}

// withSafe sets -history, -backup, -save, -refuse, -signin and -newer.
func withSafe(historyState, backup, save, refuse, signin string, newer bool) func(*mock) error {
	return func(m *mock) error {
		for _, flag := range []struct {
			name, value string
			known       []string
		}{
			{"history", historyState, historyStates}, {"backup", backup, backupStates},
			{"save", save, saveStates}, {"signin", signin, signinStates},
		} {
			if !slices.Contains(flag.known, flag.value) {
				return fmt.Errorf("-%s must be one of %s, not %q", flag.name, strings.Join(flag.known, ", "), flag.value)
			}
		}
		m.safeStart = safeFlags{history: historyState, backup: backup, save: save, refuse: refuse, signin: signin,
			newer: newer, kept: m.safeStart.kept, slow: m.safeStart.slow}
		return nil
	}
}

// resetSafe returns to the start state. The caller holds the lock and has made
// the configuration.
func (m *mock) resetSafe(now time.Time) {
	m.safe = safeMock{save: m.safeStart.save, start: mockStart, backupAt: model.Ms(now.Add(-72 * time.Hour))}
	if m.safeStart.kept {
		m.safe.kept = keptName
	}
	if m.safeStart.history == "full" {
		m.safe.history = pastChanges(m.config.Config, now)
	}
}

// pastChanges is a history that ends in c: a page that was removed days ago, a
// key added yesterday, three keys renamed hours ago and a change of a hold just
// now. The entries are h_mock1, the newest, to h_mock4.
func pastChanges(c model.Config, now time.Time) history.Log {
	var log history.Log
	if len(c.Profiles) == 0 || len(c.Profiles[0].Pages) == 0 || len(c.Profiles[0].Pages[0].Keys) < 4 {
		return log
	}
	// Each step back is one change to undo.
	held := clone(c)
	first := held.Profiles[0].Pages[0].Keys
	first[0].Hold = !first[0].Hold

	named := clone(held)
	for i := 1; i < 4; i++ {
		named.Profiles[0].Pages[0].Keys[i].Label = "Old " + strconv.Itoa(i)
	}

	without := clone(named)
	page := &without.Profiles[0].Pages[0]
	page.Keys = page.Keys[:len(page.Keys)-1]

	music := clone(without)
	removed := model.Page{ID: "pg_music", Name: "Music", Kind: model.PageKeys}
	for i, k := range clone(c.Profiles[0].Pages[0].Keys[:2]) {
		k.ID, k.Slot = "k_music"+strconv.Itoa(i), 2+i // 0 and 1 are the card's
		k.W, k.H = 1, 1
		removed.Keys = append(removed.Keys, k)
	}
	music.Profiles[0].Pages = append(music.Profiles[0].Pages, removed)

	log.Note(music, without, "", now.Add(-5*24*time.Hour))
	log.Note(without, named, "", now.Add(-26*time.Hour))
	log.Note(named, held, "", now.Add(-2*time.Hour))
	log.Note(held, c, "", now.Add(-10*time.Minute))
	for i := range log.Entries {
		log.Entries[i].ID = "h_mock" + strconv.Itoa(i+1)
	}
	return log
}

// replace makes c the saved configuration and returns its revision. what is what
// the history calls the change, or "" for what it did. The caller holds the lock.
func (m *mock) replace(c model.Config, what string) int {
	old, reasons := m.config.Config.Settings, m.config.Config.Reasons
	m.safe.history.Note(m.config.Config, c, what, m.now())
	m.config = model.ConfigEnvelope{Rev: m.config.Rev + 1, Config: c}
	m.relayout()
	m.followSwitches(old)
	if !slices.Equal(reasons, m.config.Config.Reasons) {
		m.publish(false, true) // they come with the requests
	}
	if m.config.Config.Settings.Git != old.Git {
		m.publish(true, false) // the sessions change with it
	}
	return m.config.Rev
}

// writeFails waits as long as a write takes and says why it fails, if it does.
// The caller does not hold the lock.
func (m *mock) writeFails(r *http.Request) (reply, bool) {
	m.mu.Lock()
	save, slow := m.safe.save, m.safeStart.slow
	m.mu.Unlock()
	switch save {
	case "full":
		return fail(model.ErrFailed, "The disk is full"), true
	case "denied":
		return fail(model.ErrFailed, "The settings file can't be written"), true
	case "slow":
		select {
		case <-time.After(slow):
		case <-r.Context().Done():
		}
	}
	return reply{}, false
}

// refused says that the value at the path of -refuse may not become another. The
// caller holds the lock.
func (m *mock) refused(next model.Config) (reply, bool) {
	path := m.safeStart.refuse
	if path == "" || reflect.DeepEqual(valueAt(m.config.Config, path), valueAt(next, path)) {
		return reply{}, false
	}
	return invalidConfig(path, "The mock refuses this"), true
}

// valueAt is the value at a path such as "profiles[0].pages[1].name", or nil.
func valueAt(c model.Config, path string) any {
	data, err := json.Marshal(c)
	var v any
	if err != nil || json.Unmarshal(data, &v) != nil {
		return nil
	}
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '.' || r == '[' || r == ']' }) {
		switch in := v.(type) {
		case map[string]any:
			v = in[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(in) {
				return nil
			}
			v = in[i]
		default:
			return nil
		}
	}
	return v
}

// adminGate asks for a Bearer token. Any token will do, until the sign-in ends:
// with -signin restarted or old that happens at the first save, and a new
// sign-in ends it. With -newer every route says that the settings are too new.
func (m *mock) adminGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/admin/") || r.URL.Path == "/admin/login" {
			next.ServeHTTP(w, r)
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		m.mu.Lock()
		save := r.Method == http.MethodPut && r.URL.Path == "/admin/config"
		if save && m.safeStart.signin != "ok" && !m.safe.ended {
			m.safe.signedOut, m.safe.ended = true, true
			if m.safeStart.signin == "restarted" {
				m.safe.start = nextStart
			}
		}
		out, start, newer := m.safe.signedOut, m.safe.start, m.safeStart.newer
		m.mu.Unlock()
		switch {
		case out || !bearer || token == "":
			writeJSON(w, http.StatusUnauthorized, model.ErrorResponse{Error: model.ErrAuth,
				Message: "Open the editor from the menu bar icon", Start: start})
		case newer:
			writeJSON(w, http.StatusConflict, model.ErrorResponse{Error: model.ErrNewer, Message: newerMessage})
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func (m *mock) loginCode(_ *http.Request, req model.LoginRequest) reply {
	if req.Code == "" {
		return fail(model.ErrAuth, "The code is missing")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.safe.signedOut = false
	kept := m.safe.kept
	m.safe.kept = ""
	return ok(model.LoginResponse{Token: "mock", Start: m.safe.start, Kept: kept})
}

// safeTrigger runs a trigger of this file and reports whether there is one by
// this name. The caller holds the lock.
func (m *mock) safeTrigger(name string) bool {
	switch name {
	case "other-window": // another window saved: the first page has another name
		c := clone(m.config.Config)
		if len(c.Profiles) > 0 && len(c.Profiles[0].Pages) > 0 {
			c.Profiles[0].Pages[0].Name = "Elsewhere"
		}
		m.replace(c, "")
	case "disk-full":
		m.safe.save = "full"
	case "disk-free":
		m.safe.save = "ok"
	default:
		return false
	}
	return true
}

func (m *mock) getHistory(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	view := httpd.HistoryView(m.safe.history, m.safe.history.Previous != nil)
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, view)
}

func (m *mock) historyPage(w http.ResponseWriter, r *http.Request) {
	id, page := r.URL.Query().Get("id"), r.URL.Query().Get("page")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.safe.history.Entries {
		for _, b := range e.Pages {
			if e.ID == id && b.Page == page && b.Was != nil {
				writeJSON(w, http.StatusOK, b.Was)
				return
			}
		}
	}
	write(w, fail(model.ErrNotFound, "This is no longer kept"))
}

func (m *mock) historyBack(r *http.Request, req model.RevRequest) reply {
	if no, failed := m.writeFails(r); failed {
		return no
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Rev != m.config.Rev {
		return fail(model.ErrConflict, "Changed in another window")
	}
	var c model.Config
	if m.safe.history.Previous == nil || json.Unmarshal(m.safe.history.Previous, &c) != nil {
		return fail(model.ErrConflict, "There is nothing to go back to")
	}
	// A change of its own, so what is left to go back to is what was there now.
	return ok(model.RevResponse{Rev: m.replace(c, "Went back one change")})
}

func (m *mock) forgetHistory(http.ResponseWriter, *http.Request) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.safe.history = history.Log{}
	return done
}

func (m *mock) getBackup(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	config := m.config.Config
	m.mu.Unlock()
	now := m.now()
	var text bytes.Buffer
	enc := json.NewEncoder(&text)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"kind": brand.ID + "-backup", "format": 1, "app": brand.Version,
		"at": model.Ms(now), "config": config, "mark": "mock"}); err != nil {
		write(w, fail(model.ErrFailed, "Something went wrong"))
		return
	}
	writeJSON(w, http.StatusOK, model.BackupDownload{
		Name: brand.ID + "-backup-" + now.Format("2006-01-02") + ".json", Text: text.String(),
	})
}

// backup is what any file holds, as -backup says: the deck as it is but for two
// keys and a macro, from three days ago. The caller holds the lock.
func (m *mock) backup() (store.Backup, reply, bool) {
	switch m.safeStart.backup {
	case "newer":
		return store.Backup{}, fail(model.ErrInvalid,
			"It was saved by a newer version (1.2). This one is "+brand.Version+"."), false
	case "damaged":
		return store.Backup{}, fail(model.ErrInvalid, "This backup is damaged."), false
	}
	c := clone(m.config.Config)
	if len(c.Profiles) > 0 && len(c.Profiles[0].Pages) > 0 {
		for i := range min(2, len(c.Profiles[0].Pages[0].Keys)) {
			c.Profiles[0].Pages[0].Keys[i].Label = "Older " + strconv.Itoa(i+1)
		}
	}
	if len(c.Macros) > 0 {
		c.Macros[0].Name = "Older macro"
	}
	own := m.safeStart.backup == "own"
	if !own {
		on := store.SwitchedOnKinds()
		for i := range c.Profiles {
			for j := range c.Profiles[i].Pages {
				keys := c.Profiles[i].Pages[j].Keys
				for k := range keys {
					keys[k].Off = keys[k].Off || !on[keys[k].Action.Type]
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
	return store.Backup{Config: c, At: m.safe.backupAt, App: brand.Version, Own: own}, reply{}, true
}

func (m *mock) readBackup(_ *http.Request, _ model.BackupRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, no, held := m.backup()
	if !held {
		return no
	}
	return ok(httpd.BackupView(b, m.config.Config))
}

func (m *mock) restoreBackup(r *http.Request, req model.RestoreRequest) reply {
	if no, failed := m.writeFails(r); failed {
		return no
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, no, held := m.backup()
	switch {
	case !held:
		return no
	case req.Rev != m.config.Rev:
		return fail(model.ErrConflict, "Changed in another window")
	}
	return ok(model.RevResponse{Rev: m.replace(b.Config, httpd.RestoredAs(b.At))})
}

func (m *mock) resetDeck(r *http.Request, req model.RevRequest) reply {
	if no, failed := m.writeFails(r); failed {
		return no
	}
	pinned, err := fake.New().PinnedApps()
	if err != nil {
		return fail(model.ErrFailed, "Something went wrong")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Rev != m.config.Rev {
		return fail(model.ErrConflict, "Changed in another window")
	}
	next := store.DefaultConfig(pinned, true)
	next.Settings.Port, next.Settings.AdminPort = m.config.Config.Settings.Port, m.config.Config.Settings.AdminPort
	rev := m.replace(next, "")
	// With -reset, one of the two that can fail after the deck is new.
	message := ""
	if m.resetStart == "phones" {
		message = msgResetPhones
	} else {
		m.devices, m.push.phones = nil, nil
		m.closeStreams("")
	}
	// The program forgets the history before it removes the files.
	m.safe.history = history.Log{}
	if m.resetStart == "history" {
		message = msgResetHistory
	}
	return ok(model.ResetResponse{Rev: rev, Message: message})
}
