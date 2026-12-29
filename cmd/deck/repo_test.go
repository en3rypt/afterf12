package main

// Git and GitHub in the whole program (rule 62, spec 48.2 and 52.4). Git runs
// only on repositories made here, with HOME an empty folder. gh is always a
// script, and PATH holds no folder with a real one.

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/repo"
	"deck/internal/store"
)

// resolved is t.TempDir with links resolved.
func resolved(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeFile writes a file and the folders it is in.
func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// marked is a stand-in program that leaves a file beside itself if it is run.
const marked = "#!/bin/sh\n: >\"$0.ran\"\nexit 1\n"

// standInPath sets PATH to a folder with stand-ins for git and gh and the
// system's folders, so that no test can reach a real gh. It returns the folder.
func standInPath(t *testing.T) string {
	t.Helper()
	dir := resolved(t)
	writeFile(t, filepath.Join(dir, "git"), marked, 0o700)
	writeFile(t, filepath.Join(dir, "gh"), marked, 0o700)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return dir
}

func wantNotRun(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"git.ran", "gh.ran"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("a program that was looked up in the PATH was run: %s", name)
		}
	}
}

// realGit returns a Git that the sandbox can run, or skips the test. It asks
// neither /usr/bin/git nor xcode-select.
func realGit(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the sandbox exists on macOS only")
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("there is no sandbox-exec here")
	}
	git := program(inPath(os.Getenv("PATH"), "git"))
	if git == "" || (&gitFinder{system: systemGit}).isSystem(git) {
		git = program("/Library/Developer/CommandLineTools/usr/bin/git")
	}
	if git == "" {
		t.Skip("there is no git besides the system's")
	}
	return git
}

// newRepository makes a repository in dir with one commit on the branch and one
// file that is not tracked.
func newRepository(t *testing.T, git, dir, branch string) {
	t.Helper()
	home := resolved(t)
	writeFile(t, filepath.Join(dir, "tracked"), "text\n", 0o600)
	for _, args := range [][]string{
		{"init", "-q", "-b", branch},
		{"add", "tracked"},
		{"commit", "-q", "-m", "first"},
		{"remote", "add", "origin", "https://remote-q4marker.invalid/owner/name.git"},
	} {
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		cmd.Env = []string{
			"HOME=" + home, "PATH=/usr/bin:/bin", "LC_ALL=C",
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir),
			"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid",
			"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid",
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	writeFile(t, filepath.Join(dir, "new"), "text\n", 0o600)
}

// claudeEvent calls a hook of the running program that is answered at once.
func claudeEvent(t *testing.T, g *agent, event, session, cwd string, fields map[string]any) {
	t.Helper()
	header, err := os.ReadFile(filepath.Join(g.data, "hook.hdr"))
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(strings.TrimSpace(string(header)), ": ")
	body := map[string]any{"session_id": session, "cwd": cwd, "hook_event_name": event}
	for k, v := range fields {
		body[k] = v
	}
	status, data := call(t, http.MethodPost, g.editor+"/hook/v1/"+event, mustJSON(t, body), name, token)
	if status != http.StatusOK {
		t.Fatalf("%s: %d %s", event, status, data)
	}
}

// ranTests reports a test command of the session that passed.
func ranTests(t *testing.T, g *agent, session, cwd string) {
	t.Helper()
	claudeEvent(t, g, "PostToolUse", session, cwd, map[string]any{
		"tool_name":     "Bash",
		"tool_input":    map[string]any{"command": "go test ./..."},
		"tool_response": map[string]any{"interrupted": false},
	})
}

// gitSwitches saves the two settings of the editor's "Git" part.
func gitSwitches(t *testing.T, editor, token string, set model.GitSettings) {
	t.Helper()
	config := get[model.ConfigEnvelope](t, editor, token, "/admin/config")
	config.Config.Settings.Git = set
	saveConfig(t, editor, token, config)
}

// The log holds no branch, title, check name, address or folder (rule 62). One
// repository is read and has a pull request, gh fails on the second, and Git on
// the third; both failures name everything in what they print.
func TestRule62(t *testing.T) {
	git := realGit(t)
	logDuration(t)
	standInPath(t)
	const (
		branch = "branch-q4marker"
		title  = "title-q4marker"
		check  = "check-q4marker"
		url    = "https://address-q4marker.invalid/owner/name/pull/7"
	)
	root := resolved(t)
	good := filepath.Join(root, "good-q4marker")
	refused := filepath.Join(root, "refused-q4marker")
	broken := filepath.Join(root, "broken-q4marker")
	for _, dir := range []string{good, refused, broken} {
		newRepository(t, git, dir, branch)
	}
	// Git says where it is when it can't read the settings.
	writeFile(t, filepath.Join(broken, ".git", "config"), "[broken-q4marker\n", 0o600)

	gh := filepath.Join(resolved(t), "gh")
	writeFile(t, gh, `#!/bin/sh
case "$(/bin/pwd)" in
*/refused-q4marker) echo "`+title+` `+check+` `+url+` `+branch+` $(/bin/pwd)" >&2; exit 1 ;;
esac
echo '{"number":7,"title":"`+title+`","url":"`+url+`","state":"OPEN","statusCheckRollup":[`+
		`{"__typename":"CheckRun","name":"`+check+`","status":"COMPLETED","conclusion":"FAILURE"}]}'
`, 0o700)

	g := startAgent(t, "-git", git, "-gh", gh)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	gitSwitches(t, g.editor, token, model.GitSettings{Show: true, GitHub: true})
	p := pairPhone(t, g.editor, token)
	s := p.stream(t)
	for session, dir := range map[string]string{"sess-good": good, "sess-refused": refused, "sess-broken": broken} {
		claudeEvent(t, g, "UserPromptSubmit", session, dir, nil)
	}
	ranTests(t, g, "sess-good", good)

	// Everything that the log must not hold has reached the program.
	event(t, s, model.EvState, func(st model.State) bool {
		a, b, c := sessionIn(st, "sess-good"), sessionIn(st, "sess-refused"), sessionIn(st, "sess-broken")
		return a.Repo != nil && a.Repo.Branch == branch && a.Repo.Untracked == 1 &&
			a.Repo.PR != nil && a.Repo.PR.Number == 7 && a.Repo.PR.Failed == 1 &&
			a.Note == "Checks failed" && a.Test != nil && a.Test.OK && a.Test.Name == "go test" &&
			b.Repo != nil && b.Repo.PR == nil && c.Repo != nil && c.Repo.Failed
	})
	eventually(t, "both failures are logged", func() bool {
		log := g.stderr.String()
		return strings.Contains(log, "git status failed") && strings.Contains(log, "GitHub couldn't be asked")
	})
	if status := get[model.GitStatus](t, g.editor, token, "/admin/git"); !status.Git || status.At == 0 {
		t.Errorf("status: %+v", status)
	}
	// The row that opens the pull request on the Mac uses its address.
	body := mustJSON(t, model.SessionRequest{RID: model.NewID("q"), SessionID: "sess-good", Op: "pr"})
	status, data := call(t, http.MethodPost, p.base+"/api/session", body,
		"X-Deck-Auth", signature(p.id, p.key, http.MethodPost, "/api/session", body))
	if status != http.StatusOK {
		t.Errorf("open the pull request: %d %s", status, data)
	}

	g.end()
	file, err := os.ReadFile(filepath.Join(g.data, "logs", "afterf12.log"))
	if err != nil {
		t.Fatal(err)
	}
	for where, log := range map[string]string{"the log file": string(file), "stderr": g.stderr.String()} {
		for _, secret := range []string{"q4marker", root} {
			if strings.Contains(log, secret) {
				t.Errorf("%s holds %q:\n%s", where, secret, log)
			}
		}
	}
}

// The watcher is given the events, its values are in the state, and they follow
// the Git settings. In a made-up system, -git alone does not make the program
// look for gh.
func TestRepoSettings(t *testing.T) {
	git := realGit(t)
	logDuration(t)
	standIns := standInPath(t)
	dir := filepath.Join(resolved(t), "work")
	newRepository(t, git, dir, "main")

	g := startAgent(t, "-git", git)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	gitSwitches(t, g.editor, token, model.GitSettings{Show: true, GitHub: true})
	s := pairPhone(t, g.editor, token).stream(t)
	claudeEvent(t, g, "UserPromptSubmit", "sess-work", dir, nil)
	ranTests(t, g, "sess-work", dir)

	// shown waits for the state of the session.
	shown := func(ok func(model.Session) bool) {
		t.Helper()
		event(t, s, model.EvState, func(st model.State) bool { return ok(sessionIn(st, "sess-work")) })
	}
	untracked := func(n int) func(model.Session) bool {
		return func(x model.Session) bool { return x.Repo != nil && x.Repo.Untracked == n && x.Test != nil }
	}
	shown(untracked(1))
	if status := get[model.GitStatus](t, g.editor, token, "/admin/git"); !status.Git || status.GitHub != "missing" {
		t.Errorf("status: %+v", status)
	}

	gitSwitches(t, g.editor, token, model.GitSettings{})
	shown(func(x model.Session) bool { return x.Repo == nil && x.Test != nil })
	// Git runs again once the setting is back.
	writeFile(t, filepath.Join(dir, "another"), "text\n", 0o600)
	gitSwitches(t, g.editor, token, model.GitSettings{Show: true})
	shown(untracked(2))
	wantNotRun(t, standIns)
}

// The watcher is woken by the first phone and by a saved configuration that
// changes the Git settings, which it then reads already. Waking it is what has
// it call OnChange here: without sessions nothing else does, and no time passes.
func TestRepoWake(t *testing.T) {
	data, cache := t.TempDir(), t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		log := slog.New(slog.DiscardHandler)
		a := &app{ctx: t.Context(), opts: options{fake: true, dev: true}, log: log, platform: fake.New()}
		a.settingsPath = settingsPaths("", true, "")
		var err error
		if a.store, err = store.Open(data); err != nil {
			t.Fatal(err)
		}
		defer a.store.Close()
		a.assemble(cache)
		defer a.hub.Close()

		var told []model.GitSettings // what the watcher read when it was woken
		a.repos = repo.New(repo.Options{
			Git:      func() string { return "" },
			GH:       func() string { return "" },
			Sessions: func() []repo.Session { return nil },
			Active:   func() bool { return true },
			Settings: a.gitSettings,
			OnChange: func() { told = append(told, a.gitSettings()) },
		})
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			a.repos.Run(ctx)
		}()
		defer func() { cancel(); <-ended }()

		on := model.GitSettings{Show: true}
		both := model.GitSettings{Show: true, GitHub: true}
		var want []model.GitSettings
		check := func(what string, more ...model.GitSettings) {
			t.Helper()
			synctest.Wait()
			want = append(want, more...)
			if !slices.Equal(told, want) {
				t.Fatalf("%s: woken with %+v, want %+v", what, told, want)
			}
		}
		save := func(set model.GitSettings, rev int) {
			var c model.Config
			c.Settings.Git = set
			a.setLayout(c, rev)
		}
		save(on, 1)
		check("the start")
		save(on, 2)
		check("a save that changes something else")
		save(both, 4)
		check("changed settings", both)
		save(on, 3)
		check("an older save that arrives late")
		if got := a.gitSettings(); got != both {
			t.Errorf("after the older save: %+v", got)
		}
		a.phonesChanged(1)
		check("the first phone", both)
		a.phonesChanged(2)
		check("a second phone")
		a.phonesChanged(0)
		a.phonesChanged(1)
		check("the first phone again", both)
	})
}

// A made-up system without -git and -gh has a watcher that finds neither
// program: none is looked for and none is started, and test runs and their notes
// are kept (spec 57.4).
func TestRepoFake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	standIns := standInPath(t)
	// Nothing is looked for in place of a flag that is not given.
	flagged := filepath.Join(resolved(t), "program")
	writeFile(t, flagged, marked, 0o700)
	for name, c := range map[string]struct {
		opts    options
		git, gh string
	}{
		"-fake": {options{fake: true}, "", ""},
		"-git":  {options{fake: true, git: flagged}, flagged, ""},
		"-gh":   {options{fake: true, gh: flagged}, "", flagged},
		// Without -fake both are looked for, and a flag wins.
		"none":           {options{}, filepath.Join(standIns, "git"), filepath.Join(standIns, "gh")},
		"-git, not fake": {options{git: flagged}, flagged, filepath.Join(standIns, "gh")},
	} {
		a := &app{ctx: t.Context(), opts: c.opts, path: os.Getenv("PATH")}
		o := a.repoOptions()
		if git, gh := o.Git(), o.GH(); git != c.git || gh != c.gh {
			t.Errorf("%s: git %q, gh %q, want %q and %q", name, git, gh, c.git, c.gh)
		}
	}

	// The whole program, with a folder that looks like a repository.
	dir := filepath.Join(resolved(t), "work")
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n", 0o600)
	for _, sub := range []string{"objects", "refs"} {
		if err := os.Mkdir(filepath.Join(dir, ".git", sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	g := startAgent(t)
	token := signIn(t, g.editor, editorLine.FindStringSubmatch(g.stdout.String())[3])
	status := func(want model.GitStatus) {
		t.Helper()
		if got := get[model.GitStatus](t, g.editor, token, "/admin/git"); got != want {
			t.Errorf("status: %+v, want %+v", got, want)
		}
	}
	status(model.GitStatus{GitHub: "off"}) // as the settings start
	gitSwitches(t, g.editor, token, model.GitSettings{Show: true, GitHub: true})
	s := pairPhone(t, g.editor, token).stream(t)
	claudeEvent(t, g, "UserPromptSubmit", "sess-work", dir, nil)
	claudeEvent(t, g, "PostToolUseFailure", "sess-work", dir, map[string]any{
		"tool_name":  "Bash",
		"tool_input": map[string]any{"command": "go test ./..."},
		"error":      "Exit code 1",
	})
	event(t, s, model.EvState, func(st model.State) bool {
		x := sessionIn(st, "sess-work")
		if x.Repo != nil {
			t.Errorf("without Git: %+v", x.Repo)
		}
		return x.Test != nil && !x.Test.OK && x.Test.Name == "go test" && x.Note == "Tests failed"
	})
	status(model.GitStatus{GitHub: "missing"})
	wantNotRun(t, standIns)
}

// finder is a gitFinder with stand-ins for the system's git and xcode-select.
// answer is the file whose text the latter prints; without it, it fails.
func finder(t *testing.T) (f *gitFinder, root, answer string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	root = resolved(t)
	system := filepath.Join(root, "system", "git")
	writeFile(t, system, marked, 0o700)
	xcode := filepath.Join(root, "xcode-select")
	writeFile(t, xcode, "#!/bin/sh\n[ \"$1\" = -p ] && exec /bin/cat \"$0.answer\"\nexit 2\n", 0o700)
	return &gitFinder{ctx: t.Context(), system: system, xcode: xcode}, root, xcode + ".answer"
}

func pathOf(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }

// Which Git (48.2): the first in the PATH, with links resolved, and never the
// system's, in whose place the developer tools' is taken.
func TestFindGit(t *testing.T) {
	t.Run("first in the PATH", func(t *testing.T) {
		f, root, _ := finder(t)
		t.Chdir(root)
		writeFile(t, filepath.Join(root, "relative", "git"), marked, 0o700)
		writeFile(t, filepath.Join(root, "plain", "git"), marked, 0o600)
		if err := os.MkdirAll(filepath.Join(root, "folder", "git"), 0o700); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(root, "cellar", "git-2")
		writeFile(t, want, marked, 0o700)
		symlink(t, filepath.Join("..", "cellar", "git-2"), filepath.Join(root, "first", "git"))
		writeFile(t, filepath.Join(root, "second", "git"), marked, 0o700)
		f.path = pathOf("relative", "", filepath.Join(root, "none"), filepath.Join(root, "plain"),
			filepath.Join(root, "folder"), filepath.Join(root, "first"), filepath.Join(root, "second"))
		if got := f.find(); got != want {
			t.Errorf("found %q, want %q", got, want)
		}
		wantNotRun(t, filepath.Dir(want))
	})

	// Whatever leads to the system's git, the answer of xcode-select is taken.
	for name, make := range map[string]func(system, git string) error{
		"by name":         nil,
		"a symbolic link": os.Symlink,
		"another name":    os.Link,
	} {
		t.Run("system, "+name, func(t *testing.T) {
			f, root, answer := finder(t)
			f.path = filepath.Dir(f.system)
			if make != nil {
				f.path = filepath.Join(root, "bin")
				if err := os.Mkdir(f.path, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := make(f.system, filepath.Join(f.path, "git")); err != nil {
					t.Fatal(err)
				}
			}
			want := filepath.Join(root, "tools", "libexec", "git")
			writeFile(t, want, marked, 0o700)
			symlink(t, want, filepath.Join(root, "developer", "usr", "bin", "git"))
			writeFile(t, answer, filepath.Join(root, "developer")+"\n", 0o600)
			if got := f.find(); got != want {
				t.Errorf("found %q, want %q", got, want)
			}
			wantNotRun(t, filepath.Dir(f.system))
		})
	}

	t.Run("system, without developer tools", func(t *testing.T) {
		f, root, answer := finder(t)
		f.path = filepath.Dir(f.system)
		find := func(what string) {
			t.Helper()
			f.looked = time.Time{} // as if a minute had passed
			if got := f.find(); got != "" {
				t.Errorf("%s: found %q", what, got)
			}
		}
		find("xcode-select fails")
		writeFile(t, answer, filepath.Join(root, "empty")+"\n", 0o600)
		find("no git there")
		// Relative to the folder it runs in, this would be a git.
		t.Chdir(root)
		writeFile(t, filepath.Join(root, "developer", "usr", "bin", "git"), marked, 0o700)
		writeFile(t, answer, "developer\n", 0o600)
		find("a relative answer")
		symlink(t, f.system, filepath.Join(root, "back", "usr", "bin", "git"))
		writeFile(t, answer, filepath.Join(root, "back")+"\n", 0o600)
		find("the system's again")
		wantNotRun(t, filepath.Dir(f.system))
	})

	t.Run("the flag", func(t *testing.T) {
		f, root, _ := finder(t)
		named := filepath.Join(root, "named")
		writeFile(t, named, marked, 0o700)
		writeFile(t, filepath.Join(root, "bin", "git"), marked, 0o700)
		f.path, f.named = filepath.Join(root, "bin"), named
		if got := f.find(); got != named {
			t.Errorf("found %q, want %q", got, named)
		}
	})

	t.Run("kept", func(t *testing.T) {
		f, root, _ := finder(t)
		early, late := filepath.Join(root, "early", "git"), filepath.Join(root, "late", "git")
		f.path = pathOf(filepath.Dir(early), filepath.Dir(late))
		writeFile(t, late, marked, 0o700)
		if got := f.find(); got != late {
			t.Fatalf("found %q", got)
		}
		writeFile(t, early, marked, 0o700)
		if got := f.find(); got != late {
			t.Errorf("not kept: %q", got)
		}
		if err := os.Remove(late); err != nil {
			t.Fatal(err)
		}
		if got := f.find(); got != early {
			t.Errorf("after the file went: %q", got)
		}
	})

	t.Run("none", func(t *testing.T) {
		f, root, _ := finder(t)
		git := filepath.Join(root, "bin", "git")
		f.path = filepath.Dir(git)
		synctest.Test(t, func(t *testing.T) {
			want := func(what, path string) {
				t.Helper()
				if got := f.find(); got != path {
					t.Errorf("%s: %q, want %q", what, got, path)
				}
			}
			want("at first", "")
			writeFile(t, git, marked, 0o700)
			time.Sleep(gitLookGap - time.Nanosecond)
			want("within a minute", "")
			time.Sleep(time.Nanosecond)
			want("after a minute", git)
			// A file that is gone is looked for at once, then once a minute.
			if err := os.Remove(git); err != nil {
				t.Fatal(err)
			}
			want("gone", "")
			writeFile(t, git, marked, 0o700)
			want("just looked", "")
			time.Sleep(gitLookGap)
			want("a minute later", git)
		})
	})
}

// gh is looked for every time, with links resolved.
func TestFindGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	root := resolved(t)
	one, two := filepath.Join(root, "cellar", "gh-1"), filepath.Join(root, "cellar", "gh-2")
	writeFile(t, one, marked, 0o700)
	writeFile(t, two, marked, 0o700)
	bin := filepath.Join(root, "bin")
	want := func(what, path, named, gh string) {
		t.Helper()
		if got := findGH(path, named); got != gh {
			t.Errorf("%s: %q, want %q", what, got, gh)
		}
	}
	want("none", bin, "", "")
	symlink(t, one, filepath.Join(bin, "gh"))
	want("a link", bin, "", one)
	want("the flag", bin, two, two)
	want("a flag that names nothing", bin, filepath.Join(root, "none"), "")
	if err := os.Remove(filepath.Join(bin, "gh")); err != nil {
		t.Fatal(err)
	}
	symlink(t, two, filepath.Join(bin, "gh"))
	want("not kept", bin, "", two)
	wantNotRun(t, filepath.Dir(one))
}
