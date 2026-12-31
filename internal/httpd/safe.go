package httpd

// What keeps work safe: the history, backups and starting again. All of it is for
// the editor alone, on this computer and behind its token. Nothing of it reaches
// a phone.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"deck/internal/brand"
	"deck/internal/history"
	"deck/internal/model"
	"deck/internal/store"
)

const (
	msgNotKept = "This is no longer kept"
	// The text of the store's, for a file that does not even fit a request.
	msgBackupLarge = "This file is too large for a backup."
)

// HistoryView is the history as the editor sees it. back says that there is a
// configuration to go back to, which is the one before the newest entry.
func HistoryView(l history.Log, back bool) model.HistoryView {
	var view model.HistoryView
	for _, e := range l.Entries {
		entry := model.HistoryEntry{ID: e.ID, From: e.From, At: e.At, What: e.What}
		for _, p := range e.Pages {
			entry.Pages = append(entry.Pages, model.HistoryPage{Profile: p.Profile, Page: p.Page, Name: p.Name, Made: p.Was == nil})
		}
		view.Entries = append(view.Entries, entry)
	}
	if back && len(l.Entries) > 0 {
		view.Previous = &model.HistoryChange{At: l.Entries[0].At, What: l.Entries[0].What}
	}
	return view
}

// BackupView says what restoring b would do to the configuration now.
func BackupView(b store.Backup, now model.Config) model.BackupView {
	c := b.Config
	view := model.BackupView{
		At: b.At, App: b.App, Own: b.Own,
		Changes: changes(now, c),
		Holds: model.BackupHolds{
			Profiles: len(c.Profiles), Macros: len(c.Macros), Prompts: len(c.Prompts), Reasons: len(c.Reasons),
		},
	}
	off := 0
	count := func(isOff bool) {
		if isOff {
			off++
		}
	}
	for _, profile := range c.Profiles {
		view.Holds.Pages += len(profile.Pages)
		for _, page := range profile.Pages {
			view.Holds.Keys += len(page.Keys)
			for _, k := range page.Keys {
				count(k.Off)
			}
		}
	}
	for _, m := range c.Macros {
		count(m.Off)
	}
	for _, p := range c.Prompts {
		count(p.Off)
	}
	// What one switched off oneself is no news.
	if !b.Own {
		view.Off = off
	}
	return view
}

// RestoredAs is what the history calls the restoring of a backup made at at, in
// milliseconds.
func RestoredAs(at int64) string {
	return "Restored a backup of " + time.UnixMilli(at).Format("2 January")
}

// changes counts what differs between two configurations, such as "2 keys". A
// page counts if it was added, removed or renamed: what differs on it is counted
// as keys.
func changes(before, after model.Config) model.List[string] {
	var out model.List[string]
	say := func(n int, one string) {
		switch {
		case n == 1:
			out = append(out, "1 "+one)
		case n > 1:
			out = append(out, fmt.Sprintf("%d %ss", n, one))
		}
	}
	say(changedPages(before, after), "page")
	say(differing(keyPlaces(before), keyPlaces(after)), "key")
	say(differing(byID(before.Macros, func(m model.Macro) string { return m.ID }),
		byID(after.Macros, func(m model.Macro) string { return m.ID })), "macro")
	say(differing(byID(before.Prompts, func(p model.Prompt) string { return p.ID }),
		byID(after.Prompts, func(p model.Prompt) string { return p.ID })), "prompt")
	say(differing(byID(before.Projects, func(p model.Project) string { return p.ID }),
		byID(after.Projects, func(p model.Project) string { return p.ID })), "project")
	say(differing(byID(before.Reasons, func(r model.Reason) string { return r.ID }),
		byID(after.Reasons, func(r model.Reason) string { return r.ID })), "reason")
	say(differing(fields(before.Settings), fields(after.Settings)), "setting")
	return out
}

// changedPages counts the pages that were added, removed or renamed.
func changedPages(before, after model.Config) int {
	now := map[[2]string]model.Page{}
	for _, profile := range after.Profiles {
		for _, page := range profile.Pages {
			now[[2]string{profile.ID, page.ID}] = page
		}
	}
	_, pages, _ := history.Changes(before, after)
	n := 0
	for _, p := range pages {
		is, ok := now[[2]string{p.Profile, p.Page}]
		if p.Was == nil || !ok || is.Name != p.Was.Name || is.Kind != p.Was.Kind {
			n++
		}
	}
	return n
}

// keyPlace is a key and where it is.
type keyPlace struct {
	Profile, Page string
	Key           model.Key
}

func keyPlaces(c model.Config) map[string]keyPlace {
	keys := map[string]keyPlace{}
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			for _, k := range page.Keys {
				keys[k.ID] = keyPlace{profile.ID, page.ID, k}
			}
		}
	}
	return keys
}

func byID[T any](list []T, id func(T) string) map[string]T {
	out := make(map[string]T, len(list))
	for _, item := range list {
		out[id(item)] = item
	}
	return out
}

// fields are the settings by their names in the file.
func fields(s model.Settings) map[string]any {
	var out map[string]any
	data, _ := json.Marshal(s) // the model's types always encode
	_ = json.Unmarshal(data, &out)
	return out
}

// differing counts the names whose values are not the same in both.
func differing[T any](before, after map[string]T) int {
	n := 0
	for name, was := range before {
		if is, ok := after[name]; !ok || !reflect.DeepEqual(was, is) {
			n++
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			n++
		}
	}
	return n
}

func (a *admin) getHistory(w http.ResponseWriter, _ *http.Request) {
	l := a.d.Store.History()
	// The store's copy leaves out the earlier configuration, so this can't tell a
	// history that has none from one that has. Going back then says so.
	writeJSON(w, http.StatusOK, HistoryView(l, true))
}

func (a *admin) historyPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, ok := a.d.Store.PageBefore(query.Get("id"), query.Get("page"))
	if !ok {
		writeError(w, model.ErrNotFound, msgNotKept)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *admin) historyBack(w http.ResponseWriter, r *http.Request) {
	var req model.RevRequest
	if !a.read(w, r, &req) {
		return
	}
	rev, err := a.d.Store.GoBack(req.Rev)
	a.saved(w, rev, err)
}

func (a *admin) forgetHistory(w http.ResponseWriter, _ *http.Request) {
	a.answer(w, done, a.d.Store.ForgetHistory())
}

func (a *admin) getBackup(w http.ResponseWriter, _ *http.Request) {
	now := a.now()
	text, err := a.d.Store.Backup(now)
	if err != nil {
		// The one refusal there is: the configuration is too large for a file.
		writeError(w, model.ErrInvalid, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.BackupDownload{
		Name: brand.ID + "-backup-" + now.Format("2006-01-02") + ".json",
		Text: string(text),
	})
}

// backup reads the text of a backup and answers if it is refused. The store's
// reasons are written for the page.
func (a *admin) backup(w http.ResponseWriter, text string) (store.Backup, bool) {
	b, err := a.d.Store.ReadBackup([]byte(text))
	if err != nil {
		writeError(w, model.ErrInvalid, err.Error())
		return b, false
	}
	return b, true
}

func (a *admin) readBackup(w http.ResponseWriter, r *http.Request) {
	var req model.BackupRequest
	if !readInto(w, r, &req, msgBackupLarge) {
		return
	}
	b, ok := a.backup(w, req.Text)
	if !ok {
		return
	}
	now, _ := a.d.Store.Config()
	writeJSON(w, http.StatusOK, BackupView(b, now))
}

// restoreBackup reads the text anew, so that what is restored is what is checked.
func (a *admin) restoreBackup(w http.ResponseWriter, r *http.Request) {
	var req model.RestoreRequest
	if !readInto(w, r, &req, msgBackupLarge) {
		return
	}
	b, ok := a.backup(w, req.Text)
	if !ok {
		return
	}
	rev, err := a.d.Store.SaveConfigAs(b.Config, req.Rev, RestoredAs(b.At))
	a.saved(w, rev, err)
}

func (a *admin) reset(w http.ResponseWriter, r *http.Request) {
	var req model.RevRequest
	if !a.read(w, r, &req) {
		return
	}
	if a.d.Reset == nil {
		a.answer(w, nil, errors.New("httpd: nothing to reset with"))
		return
	}
	rev, message, err := a.d.Reset(req.Rev)
	a.answer(w, model.ResetResponse{Rev: rev, Message: message}, err)
}
