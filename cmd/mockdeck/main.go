// Command mockdeck serves web/ from disk and replays the fixtures, so that the
// pages can be built without the real program. Run it from the project root.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"deck/internal/model"
)

func main() {
	phoneAddr := flag.String("phone", "127.0.0.1:47900", "address of the phone page")
	adminAddr := flag.String("admin", "127.0.0.1:47901", "address of the editor")
	webDir := flag.String("web", "web", "folder with the pages")
	dataDir := flag.String("data", "internal/model/testdata", "folder with the fixtures")
	policy := flag.String("policy", "ok", "Claude policy shown by the editor: ok, managed or blocked")
	private := flag.String("private", "missing",
		"private connection shown by the editor: ready, missing, stopped, nohttps, busy, on, broken, working or left")
	own := flag.String("own", "off",
		"own-certificate connection shown by the editor: "+
			"off, setup, seen, closed, android, iphone, on, moved, ended or broken")
	may := flag.String("may", "full",
		"what the mock's paired phone may do: full, view or some of keys,macros,approve,sessions,read,type")
	codex := flag.String("codex", "off", "Codex as the mock has it: missing, blocked, managed, off, waiting or on")
	git := flag.String("git", "busy", "Git status of the mock's sessions: none, clean, busy or failed")
	github := flag.String("github", "ok",
		"GitHub as the editor shows it while asked: ok, waiting, missing, signedout, failed or nogit (no git)")
	audio := flag.String("audio", "ok", "sound of the mock's Mac: ok, muted or none (no volume control)")
	lag := flag.Int("lag", 0, "milliseconds until /api/slide is answered")
	story := flag.Bool("story", false, "change the sessions at set seconds, once a stream has opened, to try alerts")
	usage := flag.String("usage", "normal", "usage limits of the mock's agents: none, normal, high or old")
	talk := flag.String("talk", "long", "conversations of the mock's sessions: off, empty, long or hostile")
	wrap := flag.String("wrap", "off",
		"status line as the editor shows it: off, noline (off, and there is none), on, edited or unusable")
	follow := flag.String("follow", "on",
		"waits for a stored prompt: on (every finished Claude session waits) or off")
	reasons := flag.Int("reasons", 0, "stored reasons for a denial: 0, 3 or 12")
	scripts := flag.String("script", "ok", "what the mock's script keys show: ok, bad, old, failed, long, empty or slow")
	notify := flag.String("push", "off", "notifications on a locked phone: off, on or refused (by the push service)")
	input := flag.String("input", "off",
		"keys that type and press shortcuts, as the editor shows them: off, no, asked, ok, adhoc or terminal")
	historyState := flag.String("history", "full", "what was changed lately, at the start: full or none")
	backup := flag.String("backup", "own", "what a file for restoring is: own, other, newer or damaged")
	save := flag.String("save", "ok", "how a save ends: ok, full (disk), denied or slow")
	refuse := flag.String("refuse", "",
		"a path of the configuration, such as profiles[0].pages[0].name, that a save may not change")
	signin := flag.String("signin", "ok",
		"the editor's sign-in: ok, or ended by the first save with the program restarted or the token old")
	newer := flag.Bool("newer", false, "the settings are of a newer version: every route of the editor says so")
	kept := flag.Bool("kept", false,
		"the settings could not be read at the start: the first sign-in says under which name they were kept")
	reset := flag.String("reset", "ok",
		"how starting again ends: ok, or with the message that the phones or the history couldn't be removed")
	runs := flag.String("run", "ok",
		"how a macro's test goes: ok, running (stays at step 2), failed (at its first wait) or skipped")
	choose := flag.String("choose", "ok",
		"the window for choosing a folder: ok, gaveup, slow (3 s), busy or unsupported")
	pair := flag.String("pair", "ok",
		"how asking for a phone's code ends: ok, nonetwork, port (taken) or expired (the code has run out)")
	cause := flag.String("cause", "missing",
		"why a broken private connection is: missing, stopped, nohttps, renamed, rule or other")
	arrivals := flag.String("arrivals", "none", "what a phone did lately: none, page, expired, used or removed")
	help := flag.String("help", "none",
		"what the help guide finds: none, expired, used, hold, closed, unsigned, pinned or fixed")
	deck := flag.String("deck", "full",
		"the deck at the start: full (the fixtures), design (the design's sample) or sessions (its page of sessions)")
	now := flag.String("now", "",
		"the time the mock says it is, such as 16:32, on the day of the design's sample; it runs on from there")
	var calm calmFlag
	flag.Var(&calm, "calm", "nothing waits at the start; -calm=first for a deck where nothing ever waited")
	waits := flag.String("waits", "", "what waits while no request does: computer (a session at the computer)")
	look := flag.String("look", "",
		"the look at the start: tide, graphite, mono, contrast, midnight, moss, paper or made (a style of one's own)")
	styles := flag.Int("styles", 0, "styles of one's own at the start: 0, 2 or 12")
	clock := flag.String("clock", "", `the clock of the deck at the start: "" (as the phone), 12 or 24`)
	lose := flag.Int("lose", 0, "the press of this number is carried out and its connection cut without an answer")
	swallow := flag.Int("swallow", 0, "the press of this number is cut off without being carried out")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, *phoneAddr, *adminAddr, *webDir, *dataDir, *policy, *private, *own, *may, *codex,
		withGit(*git, *github), withAudio(*audio, *lag), withStory(*story),
		withUsage(*usage, *wrap), withTalk(*talk), withFollow(*follow, *reasons), withScript(*scripts),
		withPush(*notify), withInput(*input),
		withSafe(*historyState, *backup, *save, *refuse, *signin, *newer), withKept(*kept), withReset(*reset),
		withMacros(*runs, *choose), withPhones(*pair, *cause, *arrivals), withHelp(*help),
		withDeck(*deck, *dataDir), withNow(*now), withStart(calm, *waits, *look),
		withStyles(*styles, *clock, *dataDir), withCut(*lose, *swallow))
	if err != nil {
		slog.Error("Mock server failed", "error", err)
		os.Exit(1)
	}
}

// withGit sets -git and -github.
func withGit(git, github string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(gitStates, git) {
			return fmt.Errorf("-git must be none, clean, busy or failed, not %q", git)
		}
		if !slices.Contains(githubStates, github) {
			return fmt.Errorf("-github must be ok, waiting, missing, signedout, failed or nogit, not %q", github)
		}
		m.gitStart, m.githubStart = git, github
		return nil
	}
}

// withAudio sets -audio and -lag.
func withAudio(audio string, lag int) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(audioStates, audio) {
			return fmt.Errorf("-audio must be ok, muted or none, not %q", audio)
		}
		if lag < 0 {
			return fmt.Errorf("-lag must not be negative, not %d", lag)
		}
		m.audioStart, m.lag = audio, time.Duration(lag)*time.Millisecond
		return nil
	}
}

func run(ctx context.Context, phoneAddr, adminAddr, webDir, dataDir, policy, private, own, may, codex string,
	options ...func(*mock) error) error {
	if !slices.Contains([]string{"ok", "managed", "blocked"}, policy) {
		return fmt.Errorf("-policy must be ok, managed or blocked, not %q", policy)
	}
	if !slices.Contains(privateStates, private) {
		return fmt.Errorf("-private must be ready, missing, stopped, nohttps, busy, on, broken, working or left, not %q",
			private)
	}
	if !slices.Contains(ownStates, own) {
		return fmt.Errorf("-own must be off, setup, seen, closed, android, iphone, on, moved, ended or broken, not %q",
			own)
	}
	if !slices.Contains(codexStates, codex) {
		return fmt.Errorf("-codex must be missing, blocked, managed, off, waiting or on, not %q", codex)
	}
	rights, err := parseMay(may)
	if err != nil {
		return err
	}
	fx, err := loadFixtures(dataDir)
	if err != nil {
		return err
	}
	m := newMock(fx, webDir)
	m.policy = policy
	m.privateStart, m.private = private, private
	m.ownStart = own
	m.mayStart = rights
	m.codexStart = codex
	for _, option := range options {
		if err := option(m); err != nil {
			return err
		}
	}
	m.reset()

	phone, err := net.Listen("tcp", phoneAddr)
	if err != nil {
		return err
	}
	defer phone.Close()
	admin, err := net.Listen("tcp", adminAddr)
	if err != nil {
		return err
	}
	defer admin.Close()

	fmt.Printf("Phone:  http://%s/#p=p_mock.%s\n", phone.Addr(), model.NewToken(16))
	fmt.Printf("Admin:  http://%s/#c=mock\n", admin.Addr())
	fmt.Printf("Signing: http://%s/signing.html\n", admin.Addr())

	failed := make(chan error, 2)
	serve := func(l net.Listener, h http.Handler) *http.Server {
		s := &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 5 * time.Second,
			// Ending ctx ends the open streams.
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
		go func() { failed <- s.Serve(l) }()
		return s
	}
	servers := []*http.Server{serve(phone, m.phoneHandler()), serve(admin, m.adminHandler())}
	go m.readTriggers(os.Stdin)
	if m.story {
		go m.tellStory(ctx)
	}

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	deadline, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, s := range servers {
		if err := s.Shutdown(deadline); err != nil {
			return err
		}
	}
	return nil
}

// readTriggers runs the trigger typed on each line.
func (m *mock) readTriggers(r io.Reader) {
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		text := strings.TrimSpace(lines.Text())
		if text != "" && !m.trigger(text) {
			slog.Warn("Unknown trigger", "input", text)
		}
	}
}
