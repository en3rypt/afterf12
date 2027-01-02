package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

func TestGitFlags(t *testing.T) {
	// "off" is a value of -github; "on" is none.
	for _, value := range [][2]string{{"dirty", "ok"}, {"busy", "on"}, {"", "ok"}} {
		err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off",
			"full", "off", withGit(value[0], value[1]))
		if err == nil || !strings.Contains(err.Error(), "-git") {
			t.Errorf("-git %q -github %q: %v", value[0], value[1], err)
		}
	}
}

// sessions returns the sessions as the phones get them, by ID.
func (m *mock) sessions() map[string]model.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, _ := m.snapshot()
	all := map[string]model.Session{}
	for _, s := range state.Sessions {
		all[s.ID] = s
	}
	return all
}

// restart returns to the start state with another -git.
func (m *mock) restart(git string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gitStart = git
	m.reset()
}

func TestGitSessions(t *testing.T) {
	m, _, _ := mayServers(t, model.FullControl())

	// The default is busy: each problem is on a session of its own.
	busy := m.sessions()
	notes := map[string]string{}
	for id, s := range busy {
		if s.Note != "" {
			notes[id] = s.Note
		}
	}
	want := map[string]string{"s_1": "Conflicts", "s_2": "Checks failed", "s_3": "Tests failed"}
	if len(notes) != len(want) {
		t.Errorf("notes: %v", notes)
	}
	for id, note := range want {
		if notes[id] != note {
			t.Errorf("%s: note %q, want %q", id, notes[id], note)
		}
	}
	if r := busy["s_1"].Repo; r.Op != "rebase" || r.Conflicts != 3 || r.Branch != "" {
		t.Errorf("s_1: %+v", r)
	}
	if r := busy["s_2"].Repo; r.PR == nil || r.PR.Failed != 1 {
		t.Errorf("s_2: %+v", r)
	}
	if test := busy["s_3"].Test; test == nil || test.OK || test.Edited {
		t.Errorf("s_3: %+v", test)
	}

	m.restart("clean")
	for id, s := range m.sessions() {
		if s.Note != "" || s.Repo == nil || s.Repo.Failed || s.Repo.Changed+s.Repo.Conflicts > 0 && id != "s_2" {
			t.Errorf("clean %s: %q %+v", id, s.Note, s.Repo)
		}
	}
	m.restart("failed")
	failed := m.sessions()
	for id, s := range failed {
		if s.Repo == nil || !s.Repo.Failed {
			t.Errorf("failed %s: %+v", id, s.Repo)
		}
	}
	if r := failed["s_1"].Repo; r.Branch != "" || r.Commit != "" || r.At != 0 {
		t.Errorf("no older values: %+v", r)
	}
	if r := failed["s_2"].Repo; r.Branch == "" || r.At == 0 || r.Changed == 0 {
		t.Errorf("older values: %+v", r)
	}
	m.restart("none")
	for id, s := range m.sessions() {
		if s.Note != "" || s.Repo != nil || s.Test != nil {
			t.Errorf("none %s: %+v", id, s)
		}
	}
	if m.config.Config.Settings.Git != (model.GitSettings{Show: true}) {
		t.Errorf("with -git none the settings are the default: %+v", m.config.Config.Settings.Git)
	}
}

// The page shows the age of a pull request from 20 minutes on, and none of a
// repository whose At is 0.
func TestGitPullRequestAge(t *testing.T) {
	m, _, _ := mayServers(t, model.FullControl())
	age := func(at int64) time.Duration { return time.Since(time.UnixMilli(at)) }
	for _, git := range []string{"clean", "busy"} {
		m.restart(git)
		for id, s := range m.sessions() {
			if s.Repo != nil && s.Repo.PR != nil && (s.Repo.PR.At == 0 || age(s.Repo.PR.At) >= 20*time.Minute) {
				t.Errorf("%s %s: not fresh: %d", git, id, s.Repo.PR.At)
			}
		}
	}
	m.restart("failed")
	failed := m.sessions()
	if r := failed["s_2"].Repo; r.PR == nil || age(r.PR.At) < 35*time.Minute || r.PR.Failed == 0 || r.PR.Running == 0 {
		t.Errorf("s_2: an old pull request with failed and running checks: %+v", r.PR)
	}
	if r := failed["s_1"].Repo; !r.Failed || r.At != 0 || r.PR != nil {
		t.Errorf("s_1: a first failure: %+v", r)
	}
}

func TestGitRepo(t *testing.T) {
	const refused = `{"error":"forbidden","message":"Not allowed on this phone"}`
	const plain = `{"error":"forbidden","message":"Needs an encrypted connection"}`
	const none = `{"error":"notfound","message":"No pull request"}`
	m, phone, _ := mayServers(t, model.FullControl())
	get := func(id string) (int, string) {
		t.Helper()
		resp := request(t, context.Background(), "GET", phone.URL+"/api/repo?id="+id, "")
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, strings.TrimSpace(string(body))
	}
	expect := func(when, id string, status int, body string) {
		t.Helper()
		if got, answer := get(id); got != status || answer != body {
			t.Errorf("%s: %d %s", when, got, answer)
		}
	}
	set := func(may model.List[string], private string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.devices[0].May, m.private = may, private
	}

	expect("without the right", "s_2", http.StatusForbidden, refused)
	set(model.Rights(), "missing")
	expect("unencrypted", "s_2", http.StatusForbidden, plain)
	set(model.Rights(), "on")
	expect("no pull request", "s_3", http.StatusNotFound, none)
	expect("no session", "s_99", http.StatusNotFound, none)

	status, body := get("s_2")
	var detail model.RepoDetail
	if err := json.Unmarshal([]byte(body), &detail); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s %v", status, body, err)
	}
	var states []string
	for _, check := range detail.Checks {
		states = append(states, check.State)
	}
	want := slices.Concat([]string{"failed", "running", "running"}, slices.Repeat([]string{"passed"}, 12))
	if detail.Title == "" || !slices.Equal(states, want) {
		t.Errorf("detail: %q %v", detail.Title, states)
	}
	// Titles and names are only here, never in the sessions of the stream.
	sessions, err := json.Marshal(m.sessions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sessions), detail.Title) || strings.Contains(string(sessions), detail.Checks[0].Name) {
		t.Errorf("the state has a title or a name: %s", sessions)
	}

	// The own-certificate connection counts as encrypted too.
	m.mu.Lock()
	m.private, m.own.state = "missing", "on"
	m.mu.Unlock()
	if status, body := get("s_2"); status != http.StatusOK {
		t.Errorf("with -own on: %d %s", status, body)
	}
}

func TestGitOpenPullRequest(t *testing.T) {
	m, phone, _ := mayServers(t, model.FullControl())
	open := func(id string) int {
		t.Helper()
		return request(t, context.Background(), "POST", phone.URL+"/api/session",
			`{"rid":"r","sessionId":"`+id+`","op":"pr"}`).StatusCode
	}
	if status := open("s_2"); status != http.StatusOK {
		t.Errorf("with a pull request: %d", status)
	}
	if status := open("s_3"); status != http.StatusNotFound {
		t.Errorf("without one: %d", status)
	}
	m.mu.Lock()
	m.devices[0].May = model.List[string]{model.MaySessions, model.MayRead}
	m.mu.Unlock()
	if status := open("s_2"); status != http.StatusForbidden {
		t.Errorf("without keys: %d", status)
	}
}

func TestGitSettingsAndStatus(t *testing.T) {
	m, _, admin := mayServers(t, model.FullControl())
	status := func() (status model.GitStatus) {
		t.Helper()
		if code := adminRequest(t, "GET", admin.URL+"/admin/git", "", &status); code != http.StatusOK {
			t.Fatalf("GET /admin/git: %d", code)
		}
		return status
	}
	save := func(git model.GitSettings) {
		t.Helper()
		var envelope model.ConfigEnvelope
		adminRequest(t, "GET", admin.URL+"/admin/config", "", &envelope)
		envelope.Config.Settings.Git = git
		body, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		m.mu.Lock()
		before := m.state.Rev
		m.mu.Unlock()
		if code := adminRequest(t, "PUT", admin.URL+"/admin/config", string(body), nil); code != http.StatusOK {
			t.Fatalf("PUT: %d", code)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.state.Rev == before {
			t.Errorf("%+v: the state was not sent again", git)
		}
	}
	use := func(github string) model.GitStatus {
		m.mu.Lock()
		m.githubStart = github
		m.mu.Unlock()
		return status()
	}

	for _, state := range []string{"waiting", "missing", "signedout", "failed"} {
		if got := use(state); got != (model.GitStatus{Git: true, GitHub: state}) {
			t.Errorf("%s: %+v", state, got)
		}
	}
	if got := use("nogit"); got != (model.GitStatus{GitHub: "off"}) {
		t.Errorf("nogit: %+v", got)
	}
	if got := use("ok"); !got.Git || got.GitHub != "ok" || got.At == 0 {
		t.Errorf("ok: %+v", got)
	}

	// Without GitHub there is no pull request, and with it no note about checks.
	save(model.GitSettings{Show: true})
	if got := status(); got != (model.GitStatus{Git: true, GitHub: "off"}) {
		t.Errorf("GitHub off: %+v", got)
	}
	if s := m.sessions()["s_2"]; s.Repo == nil || s.Repo.PR != nil || s.Note != "" {
		t.Errorf("GitHub off: %q %+v", s.Note, s.Repo)
	}
	// Without the status the test result stays.
	save(model.GitSettings{})
	if s := m.sessions()["s_3"]; s.Repo != nil || s.Test == nil || s.Note != "Tests failed" {
		t.Errorf("status off: %q %+v", s.Note, s.Repo)
	}
	save(model.GitSettings{Show: true, GitHub: true})
	if s := m.sessions()["s_2"]; s.Repo == nil || s.Repo.PR == nil || s.Note != "Checks failed" {
		t.Errorf("both on again: %q %+v", s.Note, s.Repo)
	}
}
