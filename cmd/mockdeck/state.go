package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"deck/internal/actions"
	"deck/internal/model"
	"deck/internal/platform/fake"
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
	for name, v := range files {
		path := filepath.Join(dir, name+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := model.DecodeStrict(bytes.NewReader(data), v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return fx, nil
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
	safeStart    safeFlags          // the flags of safe.go; a reset returns to them
	safe         safeMock           // guarded by mu
	scriptStart  string             // the -script flag
	inputStart   string             // the -input flag; a reset returns to it
	inputAsked   bool               // the permission to send keys was asked for; guarded by mu
	tapRun       time.Duration      // a tapped script runs this long; tests shorten it
	slowRun      time.Duration      // with -script slow; tests shorten it
	reasonsStart int                // the -reasons flag; a reset returns to it
	seenAfter    time.Duration      // a setup is seen this long after it opens; tests shorten it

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
	repos       map[string]gitSession // by session ID
	failNext    bool
	downUntil   time.Time
	subscribers map[*subscriber]struct{}
}

// offer is one pairing code shown by the editor.
type offer struct {
	created time.Time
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
		scriptStart: "ok", inputStart: "off", tapRun: scriptTap, slowRun: scriptSlow, safeStart: defaultSafeFlags(),
		storySecond: time.Second, storyAfter: time.After, opened: make(chan struct{}),
		subscribers: map[*subscriber]struct{}{}}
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
	m.toolNext, m.askNext = 0, 0
	switch audio := &m.state.Audio; m.audioStart {
	case "muted":
		audio.Muted = true
	case "none": // as a Mac without an output tells it
		audio.Volume, audio.Muted, audio.HasVolume = 100, false, false
	}
	m.config = model.ConfigEnvelope{Rev: 1, Config: clone(m.fx.config)}
	// Pull requests are shown only with GitHub asked, so -git turns that on.
	if m.gitStart != "none" {
		m.config.Config.Settings.Git.GitHub = true
	}
	m.resetScript()
	m.resetInput()
	m.relayout()
	now := time.Now()
	m.devices = []model.DeviceView{
		{ID: pairedPhone, Name: "iPhone", CreatedAt: model.Ms(now.Add(-24 * time.Hour)), LastSeen: model.Ms(now), Online: true, May: m.mayStart},
		{ID: "d_fedcba9876543210", Name: "Old Android", CreatedAt: model.Ms(now.Add(-30 * 24 * time.Hour)), LastSeen: model.Ms(now.Add(-3 * 24 * time.Hour)), May: model.FullControl()},
	}
	m.offers = map[string]*offer{}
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
	m.downUntil = time.Time{}
	m.resetSafe(now)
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
	now := time.Now()
	a.ID = model.NewID("a")
	a.CreatedAt = model.Ms(now)
	a.ExpiresAt = model.Ms(now.Add(approvalLife))
	if s := m.session(sessionID); s != nil {
		a.SessionID, a.Session, a.Project = s.ID, s.Name, s.Project
	}
	m.approvals.Items = append(m.approvals.Items, a)
	m.publish(true, true)
	m.expireLater(a.ID)
}

// expireLater hands a request back to the computer when its time is up. The
// caller holds the lock.
func (m *mock) expireLater(id string) {
	gen := m.gen
	time.AfterFunc(approvalLife, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if i := m.findApproval(id); i >= 0 && gen == m.gen {
			m.removeApproval(i, model.StWaiting)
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
	macro, found := findMacro(m.fx.config, macroID)
	if !found {
		// A macro made in the editor is only in the saved configuration.
		macro, found = findMacro(m.config.Config, macroID)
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
	run := model.Run{ID: model.NewID("r"), MacroID: macroID, Status: model.RunRunning, Steps: len(macro.Steps)}
	if run.Steps > 0 {
		run.Step, run.Label = 1, "Step 1"
	}
	m.state.Runs = append(m.state.Runs, run)
	m.publish(true, false)
	go m.simulate(run.ID, macroID, run.Steps)
	return ok(model.ActionResponse{Status: "started", RunID: run.ID})
}

func (m *mock) simulate(runID, macroID string, steps int) {
	total := time.Duration(steps) * stepTime
	switch macroID {
	case "m_test":
		total = 3 * time.Second
	case "m_fail":
		total = 1500 * time.Millisecond
	}
	each := total / time.Duration(max(steps, 1))
	for step := 2; step <= steps; step++ {
		time.Sleep(each)
		if !m.updateRun(runID, func(r *model.Run) { r.Step, r.Label = step, fmt.Sprintf("Step %d", step) }) {
			return
		}
	}
	time.Sleep(each)
	m.updateRun(runID, func(r *model.Run) {
		r.Status, r.EndedAt = model.RunOK, model.Ms(time.Now())
		if macroID == "m_fail" {
			r.Status, r.Error = model.RunFailed, "Exit code 1"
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
	if !m.updateRun(id, func(r *model.Run) { r.Status, r.EndedAt = model.RunCancelled, model.Ms(time.Now()) }) {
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
	if r.Status == model.RunFailed {
		code := 1
		detail.ExitCode = &code
		for line := 1; line <= 20; line++ {
			detail.Tail = append(detail.Tail, fmt.Sprintf("line %d", line))
		}
	}
	return model.MacroRunView{Run: r, Detail: detail}, true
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
		m.downUntil = time.Now().Add(downTime)
		m.closeStreams("")
	case "5":
		m.failNext = true
	case "6":
		if len(m.approvals.Items) > 0 {
			m.removeApproval(0, model.StBusy)
		}
	case "7":
		m.moreTalk()
	case "8": // the Mac forgets the registrations for notifications
		m.push.phones = nil
	case "9": // and has a new key, as after its switch was off while no deck saw it
		m.push.key = newPushKey()
	default:
		return m.safeTrigger(digit)
	}
	return true
}
