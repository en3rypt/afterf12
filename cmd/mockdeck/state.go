package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"deck/internal/actions"
	"deck/internal/httpd"
	"deck/internal/model"
	"deck/internal/platform/fake"
	"deck/internal/recent"
	"deck/internal/talk"
)

const (
	stepTime     = 800 * time.Millisecond
	approvalLife = 45 * time.Second
	stopTime     = 3 * time.Second
	followTime   = 4 * time.Second // a session works this long on a follow-up
	downTime     = 10 * time.Second
	// The phone that the mock pairs. -may says what it may do.
	pairedPhone = "d_0123456789abcdef"
)

// The values of -audio.
var audioStates = []string{"ok", "muted", "none"}

// fixtures is everything replayed from the data folder.
type fixtures struct {
	hello     model.Hello
	state     model.State
	approvals model.Approvals
	config    model.Config
	tools     []model.Approval // trigger 1, in order
	asks      []model.Approval // trigger 2, in order
}

// The values of -run and -choose.
var (
	runStates    = append([]string{"ok", "running", "failed", "skipped"}, runShapes...)
	chooseStates = []string{"ok", "gaveup", "slow", "busy", "unsupported"}
)

// withMacros sets -run and -choose.
func withMacros(run, choose string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(runStates, run) {
			return fmt.Errorf("-run must be one of %s, not %q", strings.Join(runStates, ", "), run)
		}
		if !slices.Contains(chooseStates, choose) {
			return fmt.Errorf("-choose must be one of %s, not %q", strings.Join(chooseStates, ", "), choose)
		}
		m.runStart, m.chooseStart = run, choose
		return nil
	}
}

// How long a step of a test takes, as the editor shows it, by its place. They
// are the times of the design, whatever the mock takes. A wait that fails has
// used the whole of its time.
var stepMs = []int64{1200, 400, 2100, 300, 3900}

const (
	waitMs    = 30_000
	runningMs = 2000 // a step that is running has taken this long
)

// The output of the command that was left running, when a wait after it failed.
var leftLines = model.List[string]{"> web@1.4.0 dev", "> vite", "Error: Cannot find module 'vite'"}

// waits reports whether a step waits for something that a command may bring.
func waits(s model.Step) bool { return s.Type == model.StepWaitPort || s.Type == model.StepWaitHTTP }

// failingStep is the step, from 1, at which a run of -run failed stops: the
// first wait, or else the last step.
func failingStep(steps []model.Step) int {
	if i := slices.IndexFunc(steps, waits); i >= 0 {
		return i + 1
	}
	return len(steps)
}

// stepError is what a failed step of the mock says.
func stepError(s model.Step) string {
	switch s.Type {
	case model.StepWaitPort:
		return fmt.Sprintf("Port %d didn't open", s.Port)
	case model.StepWaitHTTP:
		return "Page didn't answer"
	}
	return "Exit code 1"
}

// skippedStep is the step, from 0, that -run skipped leaves out: the first
// command with a port, or else the first command.
func skippedStep(steps []model.Step) int {
	if i := slices.IndexFunc(steps, func(s model.Step) bool { return s.UnlessPort > 0 }); i >= 0 {
		return i
	}
	return slices.IndexFunc(steps, func(s model.Step) bool { return s.Type == model.StepShell })
}

// stepsOf is what the editor sees of each step of a run. The caller holds the
// lock.
func (m *mock) stepsOf(r model.Run) model.List[model.StepView] {
	steps := m.runSteps[r.ID]
	views := make(model.List[model.StepView], len(steps))
	for i, s := range steps {
		ms := stepMs[i%len(stepMs)]
		switch {
		case r.Status == model.RunOK && m.runStart == "skipped" && i == skippedStep(steps):
			views[i] = model.StepView{Status: model.StatusSkipped}
		case r.Status == model.RunOK || i+1 < r.Step:
			views[i] = model.StepView{Status: model.RunOK, Ms: ms}
		case i+1 > r.Step: // not started
		case r.Status == model.RunRunning:
			views[i] = model.StepView{Status: model.RunRunning, Ms: runningMs}
		case r.Status == model.RunCancelled:
			views[i] = model.StepView{Status: model.RunFailed, Ms: runningMs, Error: "Cancelled"}
		default:
			if waits(s) {
				ms = waitMs
			}
			views[i] = model.StepView{Status: model.RunFailed, Ms: ms, Error: r.Error}
		}
	}
	return views
}

// becauseOf is the command that was left running before the wait that a run
// failed at, or nil. The caller holds the lock.
func (m *mock) becauseOf(r model.Run) *model.Because {
	steps := m.runSteps[r.ID]
	if r.Status != model.RunFailed || r.Step < 1 || r.Step > len(steps) || !waits(steps[r.Step-1]) {
		return nil
	}
	for i := r.Step - 2; i >= 0; i-- {
		if steps[i].Type == model.StepShell && steps[i].Detach {
			return &model.Because{Step: i + 1, Lines: leftLines}
		}
	}
	return nil
}

func loadFixtures(dir string) (*fixtures, error) {
	toolNames := []string{"command-tap", "command-hold", "command-long", "diff", "mcp", "truncated"}
	askNames := []string{"question-single", "question-multi", "plan"}
	fx := &fixtures{
		tools: make([]model.Approval, len(toolNames)),
		asks:  make([]model.Approval, len(askNames)),
	}
	var defaults model.Config // loaded only to check it
	files := map[string]any{
		"events/hello":     &fx.hello,
		"events/state":     &fx.state,
		"events/approvals": &fx.approvals,
		"config/full":      &fx.config,
		"config/default":   &defaults,
	}
	for i, name := range toolNames {
		files["approvals/"+name] = &fx.tools[i]
	}
	for i, name := range askNames {
		files["approvals/"+name] = &fx.asks[i]
	}
	if err := readFixtures(dir, files); err != nil {
		return nil, err
	}
	return fx, nil
}

// readFixtures fills each value from its file in dir, which is named without
// ".json".
func readFixtures(dir string, files map[string]any) error {
	for name, v := range files {
		path := filepath.Join(dir, name+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := model.DecodeStrict(bytes.NewReader(data), v); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

// mock is the in-memory state behind both servers.
type mock struct {
	fx           *fixtures
	web          string
	policy       string             // the -policy flag; a reset keeps it
	privateStart string             // the -private flag; a reset returns to it
	switchTime   time.Duration      // of the private connection; tests shorten it
	ownStart     string             // the -own flag; a reset returns to it
	mayStart     model.List[string] // the -may flag; a reset returns to it
	codexStart   string             // the -codex flag; a reset returns to it
	gitStart     string             // the -git flag; a reset returns to it
	githubStart  string             // the -github flag
	audioStart   string             // the -audio flag; a reset returns to it
	pushStart    string             // the -push flag; a reset returns to it
	lag          time.Duration      // the -lag flag
	usageStart   string             // the -usage flag; a reset returns to it
	wrapStart    string             // the -wrap flag; a reset returns to it
	talkStart    string             // the -talk flag; a reset returns to it
	followStart  bool               // the -follow flag
	followGone   bool               // -follow gone
	safeStart    safeFlags          // the flags of safe.go; a reset returns to them
	safe         safeMock           // guarded by mu
	scriptStart  string             // the -script flag
	inputStart   string             // the -input flag; a reset returns to it
	runStart     string             // the -run flag
	chooseStart  string             // the -choose flag
	resetStart   string             // the -reset flag
	// The flags -pair, -cause and -arrivals.
	pairStart, causeStart, arrivalsStart string
	helpStart                            string        // the -help flag; a reset returns to it
	recent                               *recent.Log   // presses and what phones show; guarded by mu
	helpSeen                             helpMemory    // what -help says was seen; guarded by mu
	choosing                             atomic.Bool   // the window for choosing a folder is open
	inputAsked                           bool          // the permission to send keys was asked for; guarded by mu
	tapRun                               time.Duration // a tapped script runs this long; tests shorten it
	slowRun                              time.Duration // with -script slow; tests shorten it
	reasonsStart                         int           // the -reasons flag; a reset returns to it
	seenAfter                            time.Duration // a setup is seen this long after it opens; tests shorten it

	story       bool                                 // the -story flag
	storySecond time.Duration                        // one second of the story; tests shorten it
	storyAfter  func(time.Duration) <-chan time.Time // time.After; tests pace the story with it
	opened      chan struct{}                        // closed when the first stream has opened
	openedOnce  sync.Once

	talk *talk.Log   // the conversations, kept as the program keeps them
	keep atomic.Bool // the switch of the configuration that talk follows

	mu          sync.Mutex
	gen         int                      // changes on reset, so that older timers do nothing
	shown       model.Layout             // what the phones show of config
	keys        map[string]model.KeyView // every key of shown, by ID
	state       model.State              // session statuses here leave approvals out
	approvals   model.Approvals
	toolNext    int
	askNext     int
	config      model.ConfigEnvelope
	devices     []model.DeviceView
	claim       time.Duration          // of -claim; 0: a pairing answers the paired phone
	claims      map[string]*time.Timer // by device ID: paired, and no stream opened yet
	offers      map[string]*offer
	plans       map[string]string // plan ID → settings path
	installed   bool
	followHook  bool            // the waiting hook is there, as the editor shows it
	followPlans map[string]bool // by plan ID: the plan holds the waiting hook
	login       bool
	private     string // state of the private connection
	switching   bool   // the private connection is being switched
	own         ownMock
	codex       codexMock
	push        pushMock
	usage       usageMock
	script      scriptMock
	repos       map[string]gitSession   // by session ID
	runSteps    map[string][]model.Step // of each run, by ID, as it started
	runBegan    map[string]time.Time    // when each run started, by ID
	work        workFlags               // the flags of work.go
	way         wayFlags                // the flags of way.go
	wayNow      wayState                // of way.go; guarded by mu
	failNext    bool
	downUntil   time.Time
	subscribers map[*subscriber]struct{}

	design       bool               // -deck design
	shift        time.Duration      // of -now from the computer's clock
	started      int64              // what the phone is told the program started at
	calmStart    string             // the -calm flag
	waitsStart   string             // the -waits flag
	lookStart    string             // the -look flag
	stylesStart  int                // the -styles flag
	clockStart   string             // the -clock flag
	styles       []model.DeckStyle  // the samples, for -styles and -look made
	ask          askFlags           // -ask, -wait and -both
	end          endFlags           // -end, -last and the flags for answers
	ended        endedMock          // what became of requests; guarded by mu
	loseStart    int                // the -lose flag
	swallowStart int                // the -swallow flag
	presses      int                // requests of /api/press since the reset; guarded by mu
	seen         *httpd.Replays     // answered request IDs; guarded by mu
	since        map[string]stamped // by session ID; guarded by mu
}

// The values of -pair, -cause and -arrivals.
var (
	pairStates    = []string{"ok", "nonetwork", "port", "expired"}
	causeStates   = []string{"missing", "stopped", "nohttps", "renamed", "rule", "other"}
	arrivalStates = []string{"none", recent.Page, recent.Expired, recent.Used, recent.Removed}
)

// withPhones sets -pair, -cause and -arrivals.
func withPhones(pair, cause, arrivals string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(pairStates, pair) {
			return fmt.Errorf("-pair must be one of %s, not %q", strings.Join(pairStates, ", "), pair)
		}
		if !slices.Contains(causeStates, cause) {
			return fmt.Errorf("-cause must be one of %s, not %q", strings.Join(causeStates, ", "), cause)
		}
		if !slices.Contains(arrivalStates, arrivals) {
			return fmt.Errorf("-arrivals must be one of %s, not %q", strings.Join(arrivalStates, ", "), arrivals)
		}
		m.pairStart, m.causeStart, m.arrivalsStart = pair, cause, arrivals
		return nil
	}
}

// The values of -help.
var helpStates = []string{"none", "expired", "used", "hold", "closed", "unsigned", "pinned", "fixed"}

// withHelp sets -help.
func withHelp(state string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(helpStates, state) {
			return fmt.Errorf("-help must be one of %s, not %q", strings.Join(helpStates, ", "), state)
		}
		m.helpStart = state
		return nil
	}
}

// helpMemory is what -help says the program remembers, as of the last reset.
type helpMemory struct {
	arrivals []recent.Arrival // nil if -arrivals says it
	presses  []recent.Press
	asked    []recent.Asked
	left     int64 // when the mock's phone was last connected
}

// resetHelp returns to the state of -help. It is the last part of a reset. The
// caller holds the lock.
func (m *mock) resetHelp(now time.Time) {
	m.recent, m.helpSeen = recent.New(m.now), helpMemory{}
	if m.helpStart == "none" {
		return
	}
	ago := func(d time.Duration) int64 { return model.Ms(now.Add(-d)) }
	arrival := func(what, device string, d, made time.Duration) recent.Arrival {
		a := recent.Arrival{At: ago(d), What: what, Device: device}
		if made != 0 {
			a.Made = ago(made)
		}
		return a
	}
	page := func(d time.Duration) recent.Arrival { return arrival(recent.Page, "", d, 0) }
	shown := recent.Shown{Profile: m.config.Config.Profiles[0].ID}
	seen := &m.helpSeen
	switch m.helpStart {
	case "expired": // the code was made 6 minutes ago and tried 4 minutes later
		seen.arrivals = []recent.Arrival{
			arrival(recent.Expired, "", 2*time.Minute, 6*time.Minute), page(2*time.Minute + time.Second)}
	case "used": // by the mock's phone, a minute after it was made
		seen.arrivals = []recent.Arrival{
			arrival(recent.Used, "", 2*time.Minute, 7*time.Minute), page(2*time.Minute + time.Second),
			arrival(recent.Paired, pairedPhone, 6*time.Minute, 7*time.Minute)}
	case "fixed": // a code had run out, and the next one paired
		seen.arrivals = []recent.Arrival{
			arrival(recent.Paired, pairedPhone, 12*time.Second, 40*time.Second),
			arrival(recent.Expired, "", 2*time.Minute, 5*time.Minute), page(2*time.Minute + time.Second)}
	case "hold": // a key that needs a hold was tapped, and two keys worked
		press := func(key string, held bool, result, message string, d time.Duration) recent.Press {
			return recent.Press{At: ago(d), Device: pairedPhone, Key: key, Held: held, Result: result, Message: message}
		}
		seen.presses = []recent.Press{
			press("k_start", false, recent.ResultHold, "Hold to run", 20*time.Second),
			press("k_mic", false, recent.ResultOK, "", 80*time.Second),
			press("k_test", true, recent.ResultOK, "", 5*time.Minute)}
	case "closed": // the deck was closed, and then Claude asked
		m.devices[0].Online, m.installed = false, true
		seen.left = ago(5 * time.Minute)
		m.devices[0].LastSeen = seen.left
		seen.asked = []recent.Asked{{At: ago(2 * time.Minute), Source: model.SourceClaude, Way: recent.WayComputer}}
	case "unsigned": // encrypted and on, with one of the two phones signed up
		if m.own.state == "off" && m.private != "on" {
			m.own = ownMock{state: "on", tag: ownTag, ends: now.Add(ownValidity)}
		}
		m.config.Config.Settings.Push.On = true
		m.push.phones = []model.PushPhone{{Device: pairedPhone, At: ago(pushAge)}}
	case "pinned":
		shown = recent.Shown{Profile: m.config.Config.Profiles[len(m.config.Config.Profiles)-1].ID, Pinned: true}
	}
	m.recent.Showing(pairedPhone, shown)
}

// offer is one pairing code shown by the editor.
type offer struct {
	created time.Time
	life    time.Duration // longer for a code that is typed
	may     model.List[string]
	device  *model.DeviceView // set once paired
	ended   bool              // taken back before a phone used it
}

// subscriber is one open event stream.
type subscriber struct {
	device string
	wake   chan struct{} // something changed
	done   chan struct{} // closed to end the stream
}

func newMock(fx *fixtures, web string) *mock {
	m := &mock{fx: fx, web: web, policy: "ok", privateStart: "missing", switchTime: switchTime,
		ownStart: "off", seenAfter: pairAfter, mayStart: model.FullControl(), codexStart: "off",
		gitStart: "busy", githubStart: "ok", audioStart: "ok", pushStart: "off",
		usageStart: "normal", wrapStart: "off", talkStart: "long", followStart: true,
		scriptStart: "ok", inputStart: "off", runStart: "ok", chooseStart: "ok", resetStart: "ok", tapRun: scriptTap, slowRun: scriptSlow, safeStart: defaultSafeFlags(),
		pairStart: "ok", causeStart: "missing", arrivalsStart: "none", helpStart: "none",
		storySecond: time.Second, storyAfter: time.After, opened: make(chan struct{}),
		work:        workFlags{starts: -1, start: "ok", slow: slowStartTime},
		way:         wayFlags{ends: -1, slow: slowPairTime},
		subscribers: map[*subscriber]struct{}{}, started: model.Ms(time.Now())}
	m.talk = talk.New(m.keep.Load)
	m.reset()
	return m
}

func clone[T any](v T) T {
	data, err := json.Marshal(v)
	var out T
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		panic(err)
	}
	return out
}

// reset returns to the start state. Revisions keep counting up. The caller
// holds the lock.
func (m *mock) reset() {
	stateRev, approvalsRev := m.state.Rev, m.approvals.Rev
	m.gen++
	m.seen, m.presses, m.since = &httpd.Replays{}, 0, map[string]stamped{}
	m.state = clone(m.fx.state)
	m.approvals = clone(m.fx.approvals)
	if m.gen > 1 {
		m.state.Rev, m.approvals.Rev = stateRev, approvalsRev
	}
	// A session cannot ask for an answer while there is no approval.
	for i, s := range m.state.Sessions {
		if s.Status == model.StApproval || s.Status == model.StQuestion {
			m.state.Sessions[i].Status = model.StBusy
		}
	}
	now := m.now()
	m.rebase(now)
	m.toolNext, m.askNext = 0, 0
	switch audio := &m.state.Audio; m.audioStart {
	case "muted":
		audio.Muted = true
	case "none": // as a Mac without an output tells it
		audio.Volume, audio.Muted, audio.HasVolume = 100, false, false
	}
	m.config = model.ConfigEnvelope{Rev: 1, Config: clone(m.fx.config)}
	// Pull requests are shown only with GitHub asked, so -git turns that on.
	// -github off and -git off turn their setting off.
	if m.gitStart != "none" {
		m.config.Config.Settings.Git.GitHub = true
	}
	if m.githubStart == "off" {
		m.config.Config.Settings.Git.GitHub = false
	}
	if m.gitStart == "off" {
		m.config.Config.Settings.Git.Show = false
	}
	m.resetLook()
	m.resetStyles()
	m.resetScript()
	m.resetInput()
	m.relayout()
	m.devices = []model.DeviceView{
		{ID: pairedPhone, Name: "iPhone", CreatedAt: model.Ms(now.Add(-24 * time.Hour)), LastSeen: model.Ms(now), Online: true, May: m.mayStart},
		{ID: "d_fedcba9876543210", Name: "Old Android", CreatedAt: model.Ms(now.Add(-30 * 24 * time.Hour)), LastSeen: model.Ms(now.Add(-3 * 24 * time.Hour)), May: model.FullControl()},
	}
	m.offers = map[string]*offer{}
	m.claims = nil // a wait of before finds its phone gone
	m.runSteps, m.runBegan = map[string][]model.Step{}, map[string]time.Time{}
	m.resetWay(now)
	m.plans = map[string]string{}
	m.installed, m.login, m.failNext = false, false, false
	m.private, m.switching = m.privateStart, false
	m.resetOwn()
	m.resetCodex()
	m.resetPush(now)
	m.resetUsage(now)
	m.resetTalk()
	m.resetFollow()
	m.repos = gitSessions(m.gitStart, now)
	if m.design && m.gitStart == "busy" { // the default, which the sample replaces
		m.repos = designRepos(m.state.Sessions)
	}
	m.downUntil = time.Time{}
	m.resetSafe(now)
	m.resetHelp(now)
	m.resetEnded(now)
	m.resetPageOf(now) // after what is over is forgotten, before the requests get their time
	m.resetOpening(now)
	// A reset after the first stream starts the time of -end again.
	select {
	case <-m.opened:
		m.armEnd()
	default:
	}
}

// startOver returns to the start state, as trigger 0 does. The caller holds the
// lock and publishes.
func (m *mock) startOver() {
	// Streams of a phone whose rights go back end, as after a change.
	before := m.mayOf(pairedPhone)
	m.reset()
	if !slices.Equal(before, m.mayOf(pairedPhone)) {
		m.closeStreams(pairedPhone)
	}
}

// relayout builds the layout of the configuration as the program does, and
// sends it if it is another one. The caller holds the lock.
func (m *mock) relayout() {
	next := actions.BuildLayout(m.config.Config, m.shown.Rev, iconURL)
	m.preparedStarts(&next)
	if reflect.DeepEqual(next, m.shown) {
		return
	}
	next.Rev++
	m.shown = next
	m.keys = map[string]model.KeyView{}
	for _, profile := range next.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				m.keys[key.ID] = key
			}
		}
	}
	m.startKeys()
	m.publishWidgets() // there may be other script keys now
}

// iconURL is the address of the icon of one of the mock's apps, or "".
func iconURL(appID string) string {
	apps, _ := fake.New().InstalledApps() // a new fake never fails
	for _, a := range apps {
		if a.ID == appID {
			return "/icon/" + fake.Slug(a.Name) + ".png"
		}
	}
	return ""
}

// publish bumps the revision of each changed section and wakes the streams.
// The caller holds the lock.
func (m *mock) publish(state, approvals bool) {
	if state {
		m.state.Rev++
	}
	if approvals {
		m.approvals.Rev++
	}
	m.snapshot() // which notes since when a session has its new status
	for s := range m.subscribers {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (m *mock) subscribe(device string) *subscriber {
	s := &subscriber{device: device, wake: make(chan struct{}, 1), done: make(chan struct{})}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subscribers[s] = struct{}{}
	return s
}

func (m *mock) unsubscribe(s *subscriber) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.subscribers, s)
}

// closeStreams ends the streams of one device, or all of them for "". The
// caller holds the lock.
func (m *mock) closeStreams(device string) {
	for s := range m.subscribers {
		if device == "" || s.device == device {
			close(s.done)
			delete(m.subscribers, s)
		}
	}
}

// snapshot copies the state and approvals as they are sent. The caller holds
// the lock.
func (m *mock) snapshot() (model.State, model.Approvals) {
	state := m.state
	state.Setup = m.setupPort()
	if state.Setup != 0 && m.way.port != 0 {
		state.Setup = m.way.port // where -setup serves the page
	}
	state.Running = slices.Clone(m.state.Running)
	state.Sessions = slices.Clone(m.state.Sessions)
	state.Runs = slices.Clone(m.state.Runs)
	state.Usage = slices.Clone(m.state.Usage)
	m.fillGit(state.Sessions)
	for i, s := range state.Sessions {
		for _, a := range m.approvals.Items {
			if a.SessionID != s.ID {
				continue
			}
			if a.Kind == model.KindTool {
				state.Sessions[i].Status = model.StApproval
				break
			}
			state.Sessions[i].Status = model.StQuestion
		}
	}
	// Every status is final here, so canStop and canFollow always follow it.
	for i, s := range state.Sessions {
		// The program can't stop a Codex session.
		state.Sessions[i].CanStop = s.Source != model.SourceCodex && canStop(s.Kind, s.Status)
		state.Sessions[i].CanFollow = m.waits(s)
	}
	m.stamp(state.Sessions)
	approvals := m.approvals
	approvals.Items = slices.Clone(m.approvals.Items)
	approvals.Reasons = slices.Clone(m.config.Config.Reasons)
	return state, approvals
}

// canStop is the rule of section 14 item 8.
func canStop(kind, status string) bool {
	return kind == "background" || status == model.StBusy ||
		status == model.StApproval || status == model.StQuestion
}

// session returns the session with id, or nil. The caller holds the lock.
func (m *mock) session(id string) *model.Session {
	for i := range m.state.Sessions {
		if m.state.Sessions[i].ID == id {
			return &m.state.Sessions[i]
		}
	}
	return nil
}

func (m *mock) findApproval(id string) int {
	return slices.IndexFunc(m.approvals.Items, func(a model.Approval) bool { return a.ID == id })
}

// removeApproval drops approval i and gives its session a status. The caller
// holds the lock.
func (m *mock) removeApproval(i int, status string) {
	if s := m.session(m.approvals.Items[i].SessionID); s != nil {
		s.Status = status
	}
	m.approvals.Items = slices.Delete(m.approvals.Items, i, i+1)
	m.publish(true, true)
}

// inject adds the next approval of a cycle, moved to sessionID if that is set.
// The caller holds the lock.
func (m *mock) inject(cycle []model.Approval, next *int, sessionID string) {
	a := clone(cycle[*next%len(cycle)])
	*next++
	now := m.now()
	a.ID = model.NewID("a")
	a.CreatedAt = model.Ms(now)
	a.ExpiresAt = model.Ms(now.Add(m.life()))
	a.Both = a.Both || m.ask.both
	if s := m.session(sessionID); s != nil {
		a.SessionID, a.Session, a.Project = s.ID, s.Name, s.Project
	}
	m.approvals.Items = append(m.approvals.Items, a)
	m.publish(true, true)
	m.expireLater(a.ID, m.life())
}

// expireLater hands a request back to the computer after left, when its time is
// up. The caller holds the lock.
func (m *mock) expireLater(id string, left time.Duration) {
	gen := m.gen
	time.AfterFunc(left, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if i := m.findApproval(id); i >= 0 && gen == m.gen {
			m.endAs(i, "time")
		}
	})
}

func findMacro(c model.Config, id string) (model.Macro, bool) {
	for _, macro := range c.Macros {
		if macro.ID == id {
			return macro, true
		}
	}
	return model.Macro{}, false
}

// startRun begins a simulated run of a macro.
func (m *mock) startRun(macroID string) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The saved configuration, whose steps the editor shows; the fixtures for a
	// macro that has been removed from it.
	macro, found := findMacro(m.config.Config, macroID)
	if !found {
		macro, found = findMacro(m.fx.config, macroID)
	}
	if !found {
		return fail(model.ErrNotFound, "No such macro")
	}
	// What is switched off is so in the saved configuration.
	if saved, ok := findMacro(m.config.Config, macroID); ok && saved.Off {
		return switchedOff
	}
	for _, r := range m.state.Runs {
		if r.MacroID == macroID && r.Status == model.RunRunning {
			return ok(model.ActionResponse{Status: "busy"})
		}
	}
	m.state.Runs = slices.DeleteFunc(m.state.Runs, func(r model.Run) bool { return r.MacroID == macroID })
	// With a shape of -run every macro has the steps of the design's page.
	steps, shaped := clone(macro.Steps), slices.Contains(runShapes, m.runStart)
	if shaped {
		steps = sampleSteps(m.runStart)
	}
	run := model.Run{ID: model.NewID("r"), MacroID: macroID, Status: model.RunRunning, Steps: len(steps)}
	began := m.now()
	at := 1
	if m.runStart == "long" {
		at, began = longStep, began.Add(-longRan)
	}
	if run.Steps > 0 {
		run.Step, run.Label = at, stepLabel(steps[at-1])
	}
	m.state.Runs = append(m.state.Runs, run)
	m.runSteps[run.ID], m.runBegan[run.ID] = steps, began
	m.publish(true, false)
	failAt, failure := 0, ""
	switch {
	case m.runStart == "long":
		return ok(model.ActionResponse{Status: "started", RunID: run.ID}) // it stays where it is
	case m.runStart == "steps":
		failAt, failure = 3, "Timed out"
	case m.runStart == "silent":
		failAt, failure = 1, "Exit code 1"
	case shaped:
	case m.runStart == "failed" && run.Steps > 0:
		failAt = failingStep(steps)
		failure = stepError(steps[failAt-1])
	case macroID == "m_fail":
		failAt, failure = run.Steps, "Exit code 1"
	}
	each := stepTime
	switch {
	case m.work.step > 0:
		each = m.work.step
	case shaped:
	case macroID == "m_test":
		each = 3 * time.Second / time.Duration(max(run.Steps, 1))
	case macroID == "m_fail":
		each = 1500 * time.Millisecond / time.Duration(max(run.Steps, 1))
	}
	go m.simulate(run.ID, steps, each, failAt, failure, m.runStart == "running")
	return ok(model.ActionResponse{Status: "started", RunID: run.ID})
}

// simulate walks a run through its steps, each taking so long. failure is what it
// fails with at the step failAt, "" if it passes. With stays, it stays at its
// second step.
func (m *mock) simulate(runID string, steps []model.Step, each time.Duration, failAt int, failure string, stays bool) {
	last := len(steps)
	if failure != "" {
		last = failAt
	}
	if stays {
		last = min(len(steps), 2)
	}
	for step := 2; step <= last; step++ {
		time.Sleep(each)
		if !m.updateRun(runID, func(r *model.Run) { r.Step, r.Label = step, stepLabel(steps[step-1]) }) {
			return
		}
	}
	if stays && len(steps) > 0 {
		return
	}
	time.Sleep(each)
	m.updateRun(runID, func(r *model.Run) {
		r.Status, r.EndedAt = model.RunOK, model.Ms(m.now())
		if failure != "" {
			r.Status, r.Error = model.RunFailed, failure
		}
	})
}

// updateRun changes a run that is still running.
func (m *mock) updateRun(id string, change func(*model.Run)) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.findRun(id)
	if i < 0 || m.state.Runs[i].Status != model.RunRunning {
		return false
	}
	change(&m.state.Runs[i])
	m.publish(true, false)
	return true
}

func (m *mock) findRun(id string) int {
	return slices.IndexFunc(m.state.Runs, func(r model.Run) bool { return r.ID == id })
}

func (m *mock) cancelRun(id string) reply {
	if !m.updateRun(id, func(r *model.Run) { r.Status, r.EndedAt = model.RunCancelled, model.Ms(m.now()) }) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.findRun(id) < 0 {
			return fail(model.ErrNotFound, "No such run")
		}
	}
	return done
}

// runView returns a run and its output.
func (m *mock) runView(id string) (model.MacroRunView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.findRun(id)
	if i < 0 {
		return model.MacroRunView{}, false
	}
	r := m.state.Runs[i]
	detail := model.RunDetail{ID: r.ID, Status: r.Status, Error: r.Error}
	m.outputOf(r, &detail)
	return model.MacroRunView{Run: r, Detail: detail, Steps: m.stepsOf(r), Because: m.becauseOf(r)}, true
}

// trigger runs one of the test events and reports whether it exists.
func (m *mock) trigger(digit string) bool {
	if digit == "4" {
		m.startRun("m_start") // takes the lock itself
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch digit {
	case "0":
		m.startOver()
		m.publish(true, true)
	case "1":
		m.inject(m.fx.tools, &m.toolNext, "")
	case "2":
		m.inject(m.fx.asks, &m.askNext, "s_1")
	case "3":
		m.downUntil = m.now().Add(downTime)
		m.closeStreams("")
	case "5":
		m.failNext = true
	case "6":
		if len(m.approvals.Items) > 0 {
			m.endAs(0, "computer")
		}
	case "7":
		m.moreTalk()
	case "8": // the Mac forgets the registrations for notifications
		m.push.phones = nil
	case "9": // and has a new key, as after its switch was off while no deck saw it
		m.push.key = newPushKey()
	case "stream": // the stream of -stream is answered from now on
		m.wayNow.refusing = ""
	case "trust": // the check of -setup answers from now on
		m.wayNow.trusted = true
	case "closed": // the setup page of -setup closes
		m.wayNow.closed = true
	default:
		return m.safeTrigger(digit)
	}
	return true
}
