//go:build e2e

package e2e

// The tests of the Git status and of GitHub's pull requests (section 48). Git is
// the real one, but runs only on repositories made here, with HOME an empty
// folder. gh is always a script; the real one is never started.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// gitSessionID is the session that works in the test's repository.
const gitSessionID = "session-git"

// gitPeriod is how often a repository is read without an event (section 48.2).
const gitPeriod = time.Minute

// The parts of the state about repositories (section 48.5).
type (
	gitPR struct {
		Number    int    `json:"number"`
		State     string `json:"state"`
		Review    string `json:"review"`
		Conflicts bool   `json:"conflicts"`
		Passed    int    `json:"passed"`
		Failed    int    `json:"failed"`
		Running   int    `json:"running"`
		At        int64  `json:"at"`
	}
	gitView struct {
		Branch    string `json:"branch"`
		Commit    string `json:"commit"`
		Op        string `json:"op"`
		Worktree  bool   `json:"worktree"`
		Upstream  bool   `json:"upstream"`
		Ahead     int    `json:"ahead"`
		Behind    int    `json:"behind"`
		Changed   int    `json:"changed"`
		Untracked int    `json:"untracked"`
		Conflicts int    `json:"conflicts"`
		Stash     int    `json:"stash"`
		Failed    bool   `json:"failed"`
		At        int64  `json:"at"`
		PR        *gitPR `json:"pr"`
	}
	gitSessionView struct {
		ID   string   `json:"id"`
		Repo *gitView `json:"repo"`
		Note string   `json:"note"`
	}
	gitStateEvent struct {
		Sessions []gitSessionView `json:"sessions"`
	}
	gitStatusView struct {
		Git    bool   `json:"git"`
		GitHub string `json:"github"`
		At     int64  `json:"at"`
	}
)

// e2eGit returns a Git that the sandbox can run, or skips the test. It asks
// neither /usr/bin/git, which may open a dialog, nor xcode-select, and the
// program is given its path with links resolved, so it asks neither too.
func e2eGit(t *testing.T) string {
	t.Helper()
	// usable is file with links resolved if it is a program and not the
	// system's git, else "".
	usable := func(file string) string {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return ""
		}
		if _, err := exec.LookPath(real); err != nil {
			return ""
		}
		a, errA := os.Stat(real)
		b, errB := os.Stat("/usr/bin/git")
		if real == "/usr/bin/git" || errA != nil || errB == nil && os.SameFile(a, b) {
			return ""
		}
		return real
	}
	first := ""
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if file, err := exec.LookPath(filepath.Join(dir, "git")); err == nil {
			first = file
			break
		}
	}
	git := usable(first)
	if git == "" {
		git = usable("/Library/Developer/CommandLineTools/usr/bin/git")
	}
	if git == "" {
		t.Skip("there is no git besides the system's")
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("there is no sandbox-exec here")
	}
	return git
}

// gitRepository is a repository that the test made, with one commit on main.
type gitRepository struct {
	git, dir, home string
}

func resolvedDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func (r gitRepository) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// run runs Git in the repository, apart from every setting outside of it.
func (r gitRepository) run(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(r.git, args...)
	cmd.Dir = r.dir
	cmd.Env = []string{
		"HOME=" + r.home, "PATH=/usr/bin:/bin", "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(r.dir),
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// newGitRepository makes a repository with the tracked files "tracked" and
// "touched".
func newGitRepository(t *testing.T, git string) gitRepository {
	t.Helper()
	r := gitRepository{git: git, dir: filepath.Join(resolvedDir(t), "work"), home: resolvedDir(t)}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.write(t, "tracked", "text\n")
	r.write(t, "touched", "text\n")
	r.run(t, "init", "-q", "-b", "main")
	r.run(t, "add", "tracked", "touched")
	r.run(t, "commit", "-q", "-m", "first")
	r.run(t, "remote", "add", "origin", "https://remote.invalid/owner/name.git")
	return r
}

// commit is the first 7 characters of the commit that is checked out.
func (r gitRepository) commit(t *testing.T) string {
	t.Helper()
	return r.run(t, "rev-parse", "HEAD")[:7]
}

// index returns the bytes and the time of the index file.
func (r gitRepository) index(t *testing.T) ([]byte, time.Time) {
	t.Helper()
	path := filepath.Join(r.dir, ".git", "index")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return data, info.ModTime()
}

// ghStandIn is a script in place of gh. It notes its arguments, its environment
// and its folder, and prints a prepared answer.
type ghStandIn struct{ dir, bin string }

func newGH(t *testing.T, answer string) ghStandIn {
	t.Helper()
	dir := resolvedDir(t)
	g := ghStandIn{dir: dir, bin: filepath.Join(dir, "gh")}
	script := `#!/bin/sh
umask 077
dir="` + dir + `"
{ echo '--call--'; for a in "$@"; do printf '%s\n' "$a"; done; } >>"$dir/calls"
/usr/bin/env >"$dir/env"
/bin/pwd -P >"$dir/pwd"
exec /bin/cat "$dir/answer.json"
`
	if err := os.WriteFile(filepath.Join(dir, "answer.json"), []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(g.bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return g
}

// note returns what the stand-in wrote into a file, "" if it never ran.
func (g ghStandIn) note(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(g.dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// ghCall is one call with the exact arguments of section 48.3.
const ghCall = "--call--\npr\nview\n--json\nnumber,title,url,state,isDraft,reviewDecision,mergeable,statusCheckRollup\n"

// startGitDeck starts the program with Git and the stand-in for gh, installs the
// hooks and lists a session that works in the repository. The roster lists it,
// so that it stays listed however long the test takes.
func startGitDeck(t *testing.T, r gitRepository, gh ghStandIn) *deck {
	t.Helper()
	d := startDeck(t, "-git", r.git, "-gh", gh.bin)
	d.installHooks(t)
	roster, err := json.Marshal([]map[string]any{{
		"id": shortID, "cwd": r.dir, "kind": "background",
		"startedAt": time.Now().UnixMilli(), "sessionId": gitSessionID, "state": "working",
	}})
	if err != nil {
		t.Fatal(err)
	}
	d.setRoster(t, string(roster))
	return d
}

// gitEvent runs the hook of a new prompt of the session, which works in dir.
func (d *deck) gitEvent(t *testing.T, dir string) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"session_id": gitSessionID, "transcript_path": filepath.Join(d.home, "t.jsonl"), "cwd": dir,
		"hook_event_name": "UserPromptSubmit", "permission_mode": "default", "prompt": "Go on",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "payload.json")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	wantOutput(t, d.runHook(t, d.settings, "UserPromptSubmit", path).finish(t, patience), nil)
}

// awaitRepo waits until the stream shows the session's repository as wanted.
func awaitRepo(t *testing.T, s *stream, what string, wanted func(gitView) bool) gitSessionView {
	t.Helper()
	find := func(st gitStateEvent) (gitSessionView, bool) {
		for _, session := range st.Sessions {
			if session.ID == gitSessionID && session.Repo != nil {
				return session, wanted(*session.Repo)
			}
		}
		return gitSessionView{}, false
	}
	session, _ := find(await(t, s, "state", what, func(st gitStateEvent) bool {
		_, ok := find(st)
		return ok
	}))
	return session
}

// TestGitStatus: the counts of a session's repository arrive in the stream, and
// reading them leaves the index file as it was.
func TestGitStatus(t *testing.T) {
	git := e2eGit(t)
	r := newGitRepository(t, git)
	// A file with a new time and the same text: a Git that may write would note
	// the time in the index.
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(r.dir, "touched"), past, past); err != nil {
		t.Fatal(err)
	}
	commit := r.commit(t)
	index, written := r.index(t)
	wantIndex := func(when string) {
		t.Helper()
		data, at := r.index(t)
		if !bytes.Equal(data, index) || !at.Equal(written) {
			t.Fatalf("%s: the index changed: same bytes %v, time %v, was %v", when, bytes.Equal(data, index), at, written)
		}
	}
	gh := newGH(t, "{}")

	d := startGitDeck(t, r, gh)
	s := d.pair(t).open(t)

	// want waits for the counts and checks the whole view.
	want := func(what string, view gitView) gitView {
		t.Helper()
		session := awaitRepo(t, s, what, func(v gitView) bool {
			return v.Changed == view.Changed && v.Untracked == view.Untracked
		})
		got := *session.Repo
		same := got
		same.At = 0
		if same != view || got.At <= 0 || session.Note != "" {
			t.Fatalf("%s: repo %+v, note %q, want %+v", what, got, session.Note, view)
		}
		return got
	}
	clean := want("the clean repository", gitView{Branch: "main", Commit: commit})
	wantIndex("after the first status")

	r.write(t, "tracked", "other text\n")
	r.write(t, "new", "text\n")
	d.gitEvent(t, r.dir)
	changed := want("a change and an event", gitView{Branch: "main", Commit: commit, Changed: 1, Untracked: 1})
	// The event brought this run: without one the next comes a period later.
	if gap := time.Duration(changed.At-clean.At) * time.Millisecond; gap >= gitPeriod {
		t.Errorf("the status after the event came %v after the one before", gap)
	}
	wantIndex("after the second status")

	if got := decode[gitStatusView](t, d.admin(t, "GET", "/admin/git", nil)); got != (gitStatusView{Git: true, GitHub: "off"}) {
		t.Errorf("status: %+v", got)
	}
	d.stop(t)
	wantIndex("after the program ended")
	if calls := gh.note(t, "calls"); calls != "" {
		t.Errorf("gh was called with GitHub off:\n%s", calls)
	}

	// The check can fail: a Git that is free to write does write here.
	r.run(t, "status", "--porcelain")
	if data, _ := r.index(t); bytes.Equal(data, index) {
		t.Error("an unguarded git status left the index too, so this test proves nothing about it")
	}
}

// TestGitHubSwitch: gh is called only with the switch on. The counts are in the
// stream; the title and the names of checks are given only by GET /api/repo, to
// a phone with the right to read, over TLS.
func TestGitHubSwitch(t *testing.T) {
	logTime(t)
	git := e2eGit(t)
	const (
		title    = "title-e2e-7c1d"
		passing  = "check-passing-e2e-7c1d"
		failing  = "check-failing-e2e-7c1d"
		external = "check-external-e2e-7c1d"
		address  = "https://address-e2e-7c1d.invalid/owner/name/pull/12"
		token    = "token-e2e-7c1d"
	)
	answer, err := json.Marshal(map[string]any{
		"number": 12, "title": title, "url": address, "state": "OPEN", "isDraft": false,
		"reviewDecision": "APPROVED", "mergeable": "MERGEABLE",
		// No check is running: that would have gh asked again after a minute.
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "name": passing, "status": "COMPLETED", "conclusion": "SUCCESS"},
			{"__typename": "CheckRun", "name": failing, "status": "COMPLETED", "conclusion": "FAILURE"},
			{"__typename": "StatusContext", "context": external, "state": "SUCCESS"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	secrets := []string{title, passing, failing, external, address}
	wantNone := func(what string, data []byte) {
		t.Helper()
		for _, secret := range secrets {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s holds %q: %s", what, secret, data)
			}
		}
	}

	// A variable of the program that gh must not get.
	t.Setenv("GH_TOKEN", token)
	r := newGitRepository(t, git)
	r.write(t, "one", "text\n")
	gh := newGH(t, string(answer))
	d := startGitDeck(t, r, gh)

	mayRead := append(slices.Clone(allRights), "read")
	untracked := func(n int) func(gitView) bool {
		return func(v gitView) bool { return v.Untracked == n }
	}
	withPR := func(n int) func(gitView) bool {
		return func(v gitView) bool { return v.Untracked == n && v.PR != nil }
	}
	detail := func(p *phone) (int, []byte) {
		t.Helper()
		return p.call(t, "GET", "/api/repo?id="+gitSessionID, nil)
	}
	// noSecrets ends a stream and looks through everything it gave.
	noSecrets := func(what string, s *stream) {
		t.Helper()
		s.cancel()
		for ev := range s.events {
			s.all = append(s.all, ev)
		}
		for _, ev := range s.all {
			wantNone(what+", event "+ev.name, ev.data)
		}
	}

	// Over plain Wi-Fi first, with the switch off.
	wifi := pairOffered(t, d.offerMay(t, mayRead...))
	plain := wifi.open(t)
	if got := awaitRepo(t, plain, "the counts", untracked(1)); got.Repo.PR != nil {
		t.Fatalf("a pull request with GitHub off: %+v", got.Repo.PR)
	}
	// A second run of Git, by when a gh that was wrongly started has noted it.
	r.write(t, "two", "text\n")
	d.gitEvent(t, r.dir)
	if got := awaitRepo(t, plain, "the counts after an event", untracked(2)); got.Repo.PR != nil {
		t.Fatalf("a pull request with GitHub off: %+v", got.Repo.PR)
	}
	if got := decode[gitStatusView](t, d.admin(t, "GET", "/admin/git", nil)); got != (gitStatusView{Git: true, GitHub: "off"}) {
		t.Errorf("status with the switch off: %+v", got)
	}
	if calls := gh.note(t, "calls"); calls != "" {
		t.Fatalf("gh was called with the switch off:\n%s", calls)
	}

	if was := d.setSetting(t, "git", "github", true); was != false {
		t.Fatalf("the switch was %v", was)
	}
	session := awaitRepo(t, plain, "the pull request", withPR(2))
	// wantPull checks the pull request of a state.
	wantPull := func(what string, got gitSessionView) {
		t.Helper()
		pr := *got.Repo.PR
		at := pr.At
		pr.At = 0
		want := gitPR{Number: 12, State: "open", Review: "approved", Passed: 2, Failed: 1}
		if pr != want || at <= 0 || got.Note != "Checks failed" {
			t.Fatalf("%s: pr %+v at %d, note %q, want %+v", what, pr, at, got.Note, want)
		}
	}
	wantPull("over Wi-Fi", session)

	// wantOneCall: once, with exactly these arguments.
	wantOneCall := func(when string) {
		t.Helper()
		if calls := gh.note(t, "calls"); calls != ghCall {
			t.Fatalf("%s: calls of gh:\n%swant:\n%s", when, calls, ghCall)
		}
	}
	wantOneCall("with the switch on")
	if got := gh.note(t, "pwd"); got != r.dir+"\n" {
		t.Errorf("gh ran in %q, want %q", got, r.dir)
	}
	wantGHEnvironment(t, gh.note(t, "env"), d.home)
	if got := decode[gitStatusView](t, d.admin(t, "GET", "/admin/git", nil)); !got.Git || got.GitHub != "ok" || got.At <= 0 {
		t.Errorf("status with the switch on: %+v", got)
	}

	// The right alone is not enough without encryption.
	status, data := detail(wifi)
	wantRefused(t, "read over plain Wi-Fi", status, data, "Needs an encrypted connection")
	wantNone("the refusal over plain Wi-Fi", data)

	// Over TLS. The switch to the certificate removes every phone.
	client, _, _ := d.goOwn(t)
	noSecrets("the plain stream", plain)
	pairTLS := func(may []string) *phone {
		t.Helper()
		return pairOffered(t, d.offerWith(t, d.tlsURL(""), client, map[string]any{"may": may}))
	}
	reader, other := pairTLS(mayRead), pairTLS(allRights)
	streams := map[string]*stream{"the reader": reader.open(t), "the other phone": other.open(t)}
	for who, s := range streams {
		if may := decode[helloEvent](t, s.last["hello"]).Device.May; slices.Contains(may, "read") != (who == "the reader") {
			t.Fatalf("%s has the rights %v", who, may)
		}
		wantPull(who, awaitRepo(t, s, who+" gets the pull request", withPR(2)))
	}

	status, data = detail(reader)
	if status != http.StatusOK {
		t.Fatalf("/api/repo with read over TLS: %d %s", status, data)
	}
	type check struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	got := decode[struct {
		Title  string  `json:"title"`
		Checks []check `json:"checks"`
	}](t, data)
	// Failed first, then the rest in GitHub's order.
	checks := []check{{failing, "failed"}, {passing, "passed"}, {external, "passed"}}
	if got.Title != title || !slices.Equal(got.Checks, checks) {
		t.Fatalf("/api/repo: %s", data)
	}

	status, data = detail(other)
	wantRefused(t, "/api/repo without read over TLS", status, data, "Not allowed on this phone")
	wantNone("the refusal without read", data)

	// One more state for both, after the title has been read.
	r.write(t, "three", "text\n")
	d.gitEvent(t, r.dir)
	for who, s := range streams {
		wantPull(who, awaitRepo(t, s, who+" gets the new counts", withPR(3)))
		noSecrets(who+"'s stream", s)
		// The fields of section 48.5 and no other.
		for _, ev := range s.all {
			if ev.name != "state" {
				continue
			}
			var st struct {
				Sessions []struct {
					Repo struct {
						PR map[string]any `json:"pr"`
					} `json:"repo"`
				} `json:"sessions"`
			}
			if err := json.Unmarshal(ev.data, &st); err != nil {
				t.Fatal(err)
			}
			for _, session := range st.Sessions {
				for _, field := range slices.Sorted(maps.Keys(session.Repo.PR)) {
					if !slices.Contains([]string{"number", "state", "review", "conflicts", "passed", "failed", "running", "at"}, field) {
						t.Errorf("%s: the pull request in the stream has the field %q", who, field)
					}
				}
			}
		}
	}

	d.stop(t)
	wantOneCall("at the end")
}

// wantGHEnvironment checks that gh got the environment of section 48.3 and
// nothing else. A failure names variables and shows none of their values.
func wantGHEnvironment(t *testing.T, env, home string) {
	t.Helper()
	got := map[string]string{}
	for line := range strings.Lines(env) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		got[name] = value
	}
	// The shell of the script sets these itself.
	for _, name := range []string{"PWD", "OLDPWD", "SHLVL", "_"} {
		delete(got, name)
	}
	want := map[string]string{
		"HOME":                            home,
		"LC_ALL":                          "C",
		"GH_PROMPT_DISABLED":              "1",
		"GH_NO_UPDATE_NOTIFIER":           "1",
		"GH_NO_EXTENSION_UPDATE_NOTIFIER": "1",
		"GH_TELEMETRY":                    "false",
		"NO_COLOR":                        "1",
		"GIT_TERMINAL_PROMPT":             "0",
		"GIT_OPTIONAL_LOCKS":              "0",
	}
	// The PATH is the program's, whatever that is.
	names := slices.Sorted(maps.Keys(got))
	if wanted := slices.Sorted(slices.Values(append(slices.Collect(maps.Keys(want)), "PATH"))); !slices.Equal(names, wanted) {
		t.Fatalf("gh got the variables %v, want %v", names, wanted)
	}
	if got["PATH"] == "" {
		t.Error("gh got an empty PATH")
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("gh got another value of %s than wanted", name)
		}
	}
}
