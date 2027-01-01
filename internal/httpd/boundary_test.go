package httpd

// Rule 48: Claude's answers and events are those recorded before the boundary
// existed (spec 43.3).
//
// TestRule48 sends every hook test file through the editor's port while a phone
// is connected to the phone port, answers each request in every way it allows,
// and compares three things with the files of testdata/boundary: the bytes of
// the hook's reply, the approvals the phone was sent and the sessions the phone
// was sent. The cases that run into a time limit run in a synctest bubble, which
// has no ports: there the same handlers are called directly.
//
// The files are written only with this switch, and never otherwise:
//
//	go test -count=1 -run TestRule48 ./internal/httpd -record-boundary
//
// In a recording, approval IDs, times and the sessions' folder are replaced by
// fixed words (APPROVAL-1, NOW, NOW+45000ms, CWD). No port is part of it. The
// revision numbers of the stream are left out, because how many states are sent
// depends on timing; a snapshot is therefore taken only once the phone has the
// latest state. Nothing recorded needs sorting: approvals are listed oldest
// first, sessions by slot, the "always" choices and the options as Claude sent
// them, and the keys of answers are sorted by the JSON encoder. A block that is
// the same as an earlier one of its file is named instead of written again.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/actions"
	"deck/internal/agent"
	"deck/internal/claude"
	"deck/internal/model"
	"deck/internal/sessions"
)

var recordBoundary = flag.Bool("record-boundary", false,
	"write the files of testdata/boundary instead of comparing with them")

const (
	boundaryRecorded = "testdata/boundary"
	boundaryHooks    = "../model/testdata/hooks"
	boundaryFolder   = "/Users/me/Work/web" // the folder the hook test files name
	boundaryAgent    = "ag_1"               // the subagent of permission-subagent.json
	boundaryProcess  = 100                  // the process ID the hooks send
)

// boundaryExtras are the files for what no hook test file holds.
var boundaryExtras = map[string]func(*testing.T, *boundaryFile){
	"extra-questions.txt": boundaryQuestions,
	"extra-sessions.txt":  boundarySessions,
}

func TestRule48(t *testing.T) {
	entries, err := os.ReadDir(boundaryHooks)
	if err != nil {
		t.Fatal(err)
	}
	files := maps.Clone(boundaryExtras)
	for _, entry := range entries {
		if entry.IsDir() {
			continue // other agents have folders of their own
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		var head struct {
			Event string `json:"hook_event_name"`
		}
		if err := json.Unmarshal(boundaryHook(t, name), &head); err != nil {
			t.Fatal(err)
		}
		if head.Event == "PermissionRequest" {
			files[name+".txt"] = func(t *testing.T, f *boundaryFile) { boundaryPermission(t, f, name) }
		} else {
			files[name+".txt"] = func(t *testing.T, f *boundaryFile) { boundaryEvent(t, f, name, head.Event) }
		}
	}

	// A recorded file that no case makes would never be compared.
	recorded, err := os.ReadDir(boundaryRecorded)
	if err != nil && !*recordBoundary {
		t.Fatal(err)
	}
	for _, old := range recorded {
		if _, ok := files[old.Name()]; ok {
			continue
		}
		if !*recordBoundary {
			t.Errorf("%s/%s is recorded, but nothing makes it", boundaryRecorded, old.Name())
		} else if err := os.Remove(filepath.Join(boundaryRecorded, old.Name())); err != nil {
			t.Error(err)
		}
	}

	for name, record := range files {
		t.Run(strings.TrimSuffix(name, ".txt"), func(t *testing.T) {
			t.Parallel()
			f := &boundaryFile{seen: map[string]string{}}
			record(t, f)
			// With a part of the cases filtered out there is nothing to compare.
			if !t.Failed() && !f.partial {
				boundaryCompare(t, name, f.text.String())
			}
		})
	}
}

// boundaryCompare compares got with the recorded file, or writes it with the
// switch.
func boundaryCompare(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(boundaryRecorded, name)
	if *recordBoundary {
		if err := os.MkdirAll(boundaryRecorded, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("not recorded: %v", err)
	}
	if string(want) == got {
		return
	}
	a, b := strings.Split(string(want), "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	line := func(lines []string) string {
		if i < len(lines) {
			return strconv.Quote(lines[i])
		}
		return "(the file ends)"
	}
	where := ""
	for _, l := range b[:min(i, len(b))] {
		if strings.HasPrefix(l, "=== ") {
			where = l[4:]
		}
	}
	t.Errorf("%s differs from the recording, first at line %d, in case %q\n  recorded: %s\n  now:      %s",
		path, i+1, where, line(a), line(b))
}

// boundaryFile is one recording while it is made.
type boundaryFile struct {
	text    strings.Builder
	seen    map[string]string // a block to where it was first written
	partial bool              // a case was not run
}

// add runs one case as a subtest, with its own program.
func (f *boundaryFile) add(t *testing.T, name, hold string, run func(*boundary)) {
	t.Helper()
	ran := false
	t.Run(name, func(t *testing.T) {
		ran = true
		fmt.Fprintf(&f.text, "=== %s\n", name)
		run(newBoundary(t, f, name, hold, false))
		f.text.WriteString("\n")
	})
	f.partial = f.partial || !ran
}

// addTimed is add with a clock that does not wait, and without ports.
func (f *boundaryFile) addTimed(t *testing.T, name, hold string, run func(*boundary)) {
	t.Helper()
	ran := false
	t.Run(name, func(t *testing.T) {
		ran = true
		fmt.Fprintf(&f.text, "=== %s\n", name)
		synctest.Test(t, func(t *testing.T) { run(newBoundary(t, f, name, hold, true)) })
		f.text.WriteString("\n")
	})
	f.partial = f.partial || !ran
}

// boundary is one program with a phone connected to it.
type boundary struct {
	t     *testing.T
	r     *rig
	f     *boundaryFile
	name  string // of the case
	table *sessions.Table
	d     device
	cwd   string // stands in for boundaryFolder
	timed bool   // inside a synctest bubble, which has no ports
	rid   int
	ids   []string // approval IDs in the order they appeared

	mu    sync.Mutex
	items []model.Approval // the last list the broker published

	editorPort, phonePort *httptest.Server
	live                  *stream      // the phone's stream, through the port
	direct                *flushWriter // the phone's stream, when timed
	hangUp                func()       // ends the phone's stream
	state, approvals      string       // the last data of each event of live
}

// newBoundary makes a program whose parts are connected as cmd/deck connects
// them, and connects a phone with every right.
func newBoundary(t *testing.T, f *boundaryFile, name, hold string, timed bool) *boundary {
	t.Helper()
	r := newRig(t)
	b := &boundary{t: t, r: r, f: f, name: name, timed: timed, cwd: filepath.Join(t.TempDir(), "web")}
	if err := os.Mkdir(b.cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	config, rev := r.store.Config()
	config.Settings.Claude.Hold = hold
	if _, err := r.store.SaveConfig(config, rev); err != nil {
		t.Fatal(err)
	}

	var table *sessions.Table
	table = sessions.New(func() {
		r.hub.Update(func(s *model.State) { s.Sessions = table.View() })
	})
	b.table = table
	approvers := func() int {
		n := 0
		for _, id := range r.hub.Devices() {
			if model.Allows(r.store.May(id), model.MayApprove) {
				n++
			}
		}
		return n
	}
	r.broker = agent.NewBroker(agent.Options{
		Adapters: []agent.Adapter{claude.Adapter{}},
		Hold: func(string) string {
			config, _ := r.store.Config()
			return config.Settings.Claude.Hold
		},
		Phones:   approvers,
		Describe: table.Describe,
		OnChange: func(items []model.Approval) {
			r.hub.SetApprovals(items)
			table.SetApprovals(items)
			b.mu.Lock()
			defer b.mu.Unlock()
			b.items = items
		},
		OnEvent: table.Apply,
		Log:     r.deps.Log,
	})
	r.hub.OnPhones(func(int) { r.broker.PhonesChanged(approvers()) })

	r.deps.Broker = r.broker
	r.deps.Actions = actions.New(actions.Deps{
		Store:    r.store,
		Platform: r.deps.Platform,
		Macros:   r.macros,
		Broker:   r.broker,
		CLI:      r.deps.CLI,
		Sessions: table,
		RunDir:   t.TempDir(),
	})
	lan := r.phone.hosts.addrs.read
	r.phone = NewPhone(r.deps).(*phone)
	r.admin = NewAdmin(r.deps).(*admin)
	r.phone.hosts.addrs.read = lan
	r.admin.hosts.addrs.read = lan

	b.d = r.addDevice("Phone")
	if !timed {
		b.editorPort = server(t, r.admin)
		b.phonePort = server(t, r.phone)
	}
	b.connect()
	return b
}

// connect opens the phone's live stream.
func (b *boundary) connect() {
	b.t.Helper()
	if !b.timed {
		b.live = openStream(b.t, b.phonePort, b.d)
		if b.live.status != http.StatusOK {
			b.t.Fatalf("stream: status %d", b.live.status)
		}
		b.hangUp = b.live.stop
		for range 4 {
			b.take(b.live.next(b.t))
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := signed(b.d, http.MethodGet, "/api/events", "")
	req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, req.Context().Value(http.LocalAddrContextKey)))
	w := &flushWriter{header: http.Header{}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.r.phone.ServeHTTP(w, req)
	}()
	b.direct = w
	b.hangUp = func() {
		cancel()
		<-done
	}
	b.t.Cleanup(b.hangUp)
	synctest.Wait()
}

func (b *boundary) take(e event) {
	switch e.name {
	case model.EvState:
		b.state = e.data
	case model.EvApprovals:
		b.approvals = e.data
	}
}

// sent returns the approvals and the sessions the phone was sent last.
func (b *boundary) sent() (approvals, sessions json.RawMessage) {
	b.t.Helper()
	if b.timed {
		for _, frame := range strings.Split(b.direct.body.String(), "\n\n") {
			name, data, ok := strings.Cut(frame, "\ndata: ")
			if ok {
				b.take(event{strings.TrimPrefix(name, "event: "), data})
			}
		}
	} else {
		for drained := false; !drained; {
			select {
			case e, ok := <-b.live.events:
				if !ok {
					b.t.Fatal("the stream ended")
				}
				b.take(e)
			default:
				drained = true
			}
		}
	}
	var a struct {
		Items json.RawMessage `json:"items"`
	}
	var s struct {
		Sessions json.RawMessage `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(b.approvals), &a); err != nil {
		b.t.Fatalf("approvals %q: %v", b.approvals, err)
	}
	if err := json.Unmarshal([]byte(b.state), &s); err != nil {
		b.t.Fatalf("state %q: %v", b.state, err)
	}
	return a.Items, s.Sessions
}

func (b *boundary) pendingItems() []model.Approval {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.items
}

// settle waits until pending requests are held and the phone has been sent the
// latest of them and of the sessions. It is called only after what was done has
// had its effect in the program, or with a number of requests that shows it.
func (b *boundary) settle(pending int) {
	b.t.Helper()
	var why string
	current := func() bool {
		items := b.pendingItems()
		if len(items) != pending {
			why = fmt.Sprintf("%d requests are held, want %d", len(items), pending)
			return false
		}
		approvals, sessions := b.sent()
		var got []model.Approval
		if err := json.Unmarshal(approvals, &got); err != nil {
			b.t.Fatal(err)
		}
		if !slices.EqualFunc(got, items, func(x, y model.Approval) bool { return x.ID == y.ID }) {
			why = "the phone has other approvals: " + string(approvals)
			return false
		}
		want, err := json.Marshal(model.List[model.Session](b.table.View()))
		if err != nil {
			b.t.Fatal(err)
		}
		why = fmt.Sprintf("the phone has other sessions: %s, not %s", sessions, want)
		return bytes.Equal(sessions, want)
	}
	if b.timed {
		synctest.Wait()
		time.Sleep(100 * time.Millisecond) // the hub sends a state after 50 ms
		synctest.Wait()
		if !current() {
			b.t.Fatal(why)
		}
		return
	}
	for deadline := time.Now().Add(time.Minute); !current(); {
		if time.Now().After(deadline) {
			b.t.Fatal(why)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

var boundaryTimes = regexp.MustCompile(`"createdAt":([0-9]{10,}),"expiresAt":([0-9]{10,})|"(startedAt|since)":([0-9]{10,})`)

// write adds text to the recording, with what differs from run to run and from
// computer to computer replaced.
func (b *boundary) write(format string, args ...any) {
	b.f.text.WriteString(b.fixed(fmt.Sprintf(format, args...)))
}

func (b *boundary) fixed(s string) string {
	b.t.Helper()
	for i, id := range b.ids {
		s = strings.ReplaceAll(s, id, "APPROVAL-"+strconv.Itoa(i+1))
	}
	s = boundaryTimes.ReplaceAllStringFunc(s, func(found string) string {
		m := boundaryTimes.FindStringSubmatch(found)
		if m[3] != "" {
			return `"` + m[3] + `":"NOW"`
		}
		created, _ := strconv.ParseInt(m[1], 10, 64)
		expires, _ := strconv.ParseInt(m[2], 10, 64)
		return fmt.Sprintf(`"createdAt":"NOW","expiresAt":"NOW+%dms"`, expires-created)
	})
	s = strings.ReplaceAll(s, boundaryEscape(b.cwd), "CWD")
	s = strings.ReplaceAll(s, b.cwd, "CWD")
	if filepath.Separator == '\\' {
		s = strings.ReplaceAll(s, `\\`, "/")
	}
	secrets := []string{b.r.store.HookToken(), b.r.store.ControlToken(), filepath.Dir(b.cwd)}
	for _, device := range b.r.store.Devices() {
		secrets = append(secrets, device.Key)
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		secrets = append(secrets, home)
	}
	for _, secret := range secrets {
		if secret != "" && strings.Contains(s, secret) {
			b.t.Fatal("a recording would hold a secret or a path of this computer")
		}
	}
	return s
}

// boundaryEscape is s as it reads inside a JSON string.
func boundaryEscape(s string) string {
	quoted, err := json.Marshal(s)
	if err != nil {
		panic(err) // a string always encodes
	}
	return string(quoted[1 : len(quoted)-1])
}

// snapshot records what the phone was sent last, once it is up to date.
func (b *boundary) snapshot(point string, pending int) {
	b.t.Helper()
	b.settle(pending)
	for _, a := range b.pendingItems() {
		if !slices.Contains(b.ids, a.ID) {
			b.ids = append(b.ids, a.ID)
		}
	}
	approvals, sessions := b.sent()
	b.write("--- %s\n", point)
	b.block(point, "approvals sent", approvals)
	b.block(point, "sessions sent", sessions)
}

func (b *boundary) block(point, title string, data json.RawMessage) {
	b.t.Helper()
	// The bytes as sent, only laid out: the order of the fields is kept.
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(b.fixed(string(data))), "", "  "); err != nil {
		b.t.Fatal(err)
	}
	text := out.String()
	if first, ok := b.f.seen[text]; ok {
		b.write("%s: as in %s\n", title, first)
		return
	}
	if text != "[]" {
		b.f.seen[text] = fmt.Sprintf("%q, %s", b.name, point)
	}
	b.write("%s: %s\n", title, text)
}

// boundaryCall is a hook call under way.
type boundaryCall struct {
	done   chan struct{} // closed when the hook has its reply or has given up
	hangUp context.CancelFunc
	code   int
	kind   string // Content-Type
	body   string
	err    error
}

// hook sends a hook call to the editor's port, with the headers of the installed
// command.
func (b *boundary) hook(event, body string, process int) *boundaryCall {
	b.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	c := &boundaryCall{done: make(chan struct{}), hangUp: cancel}
	header := func(h http.Header) {
		h.Set("X-Deck-Hook", b.r.store.HookToken())
		h.Set("X-Deck-Ppid", strconv.Itoa(process))
		h.Set("X-Deck-Entry", "cli")
	}
	if b.timed {
		req := adminRequest(http.MethodPost, "/hook/v1/"+event, body)
		req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, req.Context().Value(http.LocalAddrContextKey)))
		header(req.Header)
		w := httptest.NewRecorder()
		go func() {
			defer close(c.done)
			b.r.admin.ServeHTTP(w, req)
			c.code, c.kind, c.body = w.Code, w.Header().Get("Content-Type"), w.Body.String()
		}()
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.editorPort.URL+"/hook/v1/"+event, strings.NewReader(body))
		if err != nil {
			b.t.Fatal(err)
		}
		header(req.Header)
		go func() {
			defer close(c.done)
			c.code, c.kind, c.body, c.err = boundaryDo(b.editorPort, req)
		}()
	}
	b.t.Cleanup(func() {
		cancel()
		<-c.done
	})
	return c
}

func boundaryDo(s *httptest.Server, req *http.Request) (code int, kind, body string, err error) {
	resp, err := s.Client().Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(data), err
}

// wait waits for the reply of a hook. When timed, the clock jumps to whatever
// gives it one.
func (b *boundary) wait(c *boundaryCall) {
	b.t.Helper()
	limit := time.Minute
	if b.timed {
		limit = time.Hour
	}
	select {
	case <-c.done:
	case <-time.After(limit):
		b.t.Fatal("the hook is still held")
	}
}

// reply waits for a hook's reply and records its bytes.
func (b *boundary) reply(label string, c *boundaryCall) {
	b.t.Helper()
	b.wait(c)
	if c.err != nil {
		b.t.Fatal(c.err)
	}
	body := c.body
	if body == "" {
		body = "(empty)"
	}
	b.write("%s: %d %q\n%s\n", label, c.code, c.kind, body)
}

// send sends a hook call that is answered at once and records its reply.
func (b *boundary) send(label, event, body string, process int) {
	b.t.Helper()
	b.reply(label, b.hook(event, body, process))
}

// ask sends a permission request and waits until it is the n-th one held.
func (b *boundary) ask(body string, n int) *boundaryCall {
	b.t.Helper()
	return b.askFrom(boundaryProcess, body, n)
}

// askFrom is ask by the session of another process. A session whose process
// another one has takes that one's place.
func (b *boundary) askFrom(process int, body string, n int) *boundaryCall {
	b.t.Helper()
	c := b.hook("PermissionRequest", body, process)
	for deadline := time.Now().Add(time.Minute); len(b.pendingItems()) != n; {
		select {
		case <-c.done:
			b.t.Fatalf("the hook was answered at once: %d %s", c.code, c.body)
		default:
		}
		if b.timed {
			synctest.Wait()
			if len(b.pendingItems()) != n {
				b.t.Fatal("the request isn't held")
			}
			break
		}
		if time.Now().After(deadline) {
			b.t.Fatal("no approval")
		}
		time.Sleep(time.Millisecond)
	}
	return c
}

// post sends a signed action of the phone and records the answer.
func (b *boundary) post(path string, fields map[string]any) {
	b.t.Helper()
	shown, err := json.Marshal(fields)
	if err != nil {
		b.t.Fatal(err)
	}
	b.rid++
	all := maps.Clone(fields)
	all["rid"] = "r" + strconv.Itoa(b.rid)
	body, err := json.Marshal(all)
	if err != nil {
		b.t.Fatal(err)
	}
	var code int
	var answer string
	if b.timed {
		w := b.r.post(b.d, path, string(body))
		code, answer = w.Code, w.Body.String()
	} else {
		req, err := http.NewRequest(http.MethodPost, b.phonePort.URL+path, bytes.NewReader(body))
		if err != nil {
			b.t.Fatal(err)
		}
		req.Header.Set("X-Deck-Auth", signature(b.d.id, b.d.key, http.MethodPost, path, string(body), time.Now()))
		if code, _, answer, err = boundaryDo(b.phonePort, req); err != nil {
			b.t.Fatal(err)
		}
	}
	b.write("phone sends %s: %s\nphone is told: %d %s\n", path, shown, code, strings.TrimSuffix(answer, "\n"))
}

// decide answers the approval with the ID from the phone.
func (b *boundary) decide(id string, decision map[string]any) {
	b.t.Helper()
	fields := maps.Clone(decision)
	fields["id"] = id
	b.post("/api/approval", fields)
}

// stop holds "Stop" on a session's tile.
func (b *boundary) stop(session string) {
	b.t.Helper()
	b.post("/api/session", map[string]any{"sessionId": session, "op": "stop", "held": true})
}

// releaseAll is the editor handing every request back to the computer.
func (b *boundary) releaseAll() {
	b.t.Helper()
	b.write("the editor releases every request\n")
	if b.timed {
		wantOK(b.t, b.r.editor(http.MethodPost, "/admin/release", ""))
		return
	}
	req, err := http.NewRequest(http.MethodPost, b.editorPort.URL+"/admin/release", nil)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+b.r.token())
	code, _, body, err := boundaryDo(b.editorPort, req)
	if err != nil || code != http.StatusOK {
		b.t.Fatalf("release: %d %s %v", code, body, err)
	}
}

// end records the reply of the held hook and what the phone is sent then.
func (b *boundary) end(c *boundaryCall) {
	b.t.Helper()
	b.reply("hook is told", c)
	b.snapshot("after", 0)
}

// body is a hook test file, about the case's folder.
func (b *boundary) body(name string) string {
	b.t.Helper()
	return strings.ReplaceAll(string(boundaryHook(b.t, name)), boundaryFolder, boundaryEscape(b.cwd))
}

// changed is body with some top level fields replaced.
func (b *boundary) changed(name string, fields map[string]any) string {
	b.t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(b.body(name)), &m); err != nil {
		b.t.Fatal(err)
	}
	maps.Copy(m, fields)
	data, err := json.Marshal(m)
	if err != nil {
		b.t.Fatal(err)
	}
	return string(data)
}

func boundaryHook(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(boundaryHooks, name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// boundaryID is the session ID of a hook test file, with every digit 1 replaced.
func boundaryID(digit string) string {
	return strings.ReplaceAll("11111111-1111-4111-8111-111111111111", "1", digit)
}

var boundarySession = boundaryID("1")

// boundaryPermission records every way to answer the request of one hook test
// file.
func boundaryPermission(t *testing.T, f *boundaryFile, name string) {
	// asked holds the request in a fresh program and lets then answer it.
	asked := func(then func(b *boundary, c *boundaryCall, a model.Approval)) func(*boundary) {
		return func(b *boundary) {
			b.t.Helper()
			c := b.ask(b.body(name), 1)
			b.snapshot("held", 1)
			then(b, c, b.pendingItems()[0])
		}
	}
	answered := func(title string, decision map[string]any) {
		f.add(t, title, model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
			b.decide(a.ID, decision)
			b.end(c)
		}))
	}
	// refused sends an answer that may be refused, then gives the request back.
	refused := func(b *boundary, c *boundaryCall, a model.Approval, decision map[string]any) {
		b.decide(a.ID, decision)
		if len(b.pendingItems()) == 0 {
			b.end(c)
			return
		}
		b.write("still held\n")
	}

	// The first case also tells which answers the request has.
	var shown model.Approval
	f.add(t, "give back", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
		shown = a
		b.decide(a.ID, map[string]any{"decision": "release"})
		b.end(c)
	}))
	if shown.ID == "" {
		f.partial = true
		return
	}

	switch shown.Kind {
	case model.KindQuestion:
		for i, o := range shown.Questions[0].Options {
			answered("answer "+strconv.Itoa(i+1), map[string]any{
				"decision": "answer", "answers": map[string]string{shown.Questions[0].Question: o.Label}})
		}
	default:
		answered("allow", map[string]any{"decision": "allow", "held": true})
		f.add(t, "allow without holding", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
			refused(b, c, a, map[string]any{"decision": "allow"})
		}))
		f.add(t, "allow, race mode", model.HoldRace, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
			b.decide(a.ID, map[string]any{"decision": "allow", "held": true})
			b.end(c)
		}))
	}
	for _, choice := range shown.Always {
		title := "always " + strconv.Itoa(choice.Index)
		answered(title, map[string]any{"decision": "always", "held": true, "suggestion": choice.Index})
		f.add(t, title+" without holding", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
			refused(b, c, a, map[string]any{"decision": "always", "suggestion": choice.Index})
		}))
	}

	answered("deny", map[string]any{"decision": "deny"})
	f.add(t, "a denial with a text of its own", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
		refused(b, c, a, map[string]any{"decision": "deny", "message": "Use <pnpm> & \"nothing else\"\nThanks"})
	}))
	// A stored reason is named by its ID, and the Mac says its text.
	f.add(t, "deny with a reason", model.HoldHandoff, func(b *boundary) {
		config, rev := b.r.store.Config()
		config.Reasons = model.List[model.Reason]{{ID: "rs_1", Text: `Use <pnpm> & "nothing else"`}}
		if _, err := b.r.store.SaveConfig(config, rev); err != nil {
			b.t.Fatal(err)
		}
		asked(func(b *boundary, c *boundaryCall, a model.Approval) {
			b.decide(a.ID, map[string]any{"decision": "deny", "reasonId": "rs_1"})
			b.end(c)
		})(b)
	})
	answered("deny and stop", map[string]any{"decision": "deny", "interrupt": true})

	f.add(t, "answers that are refused", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
		wrong := []map[string]any{
			{"decision": "nonsense", "held": true},
			{"decision": "always", "held": true},
			{"decision": "always", "held": true, "suggestion": 99},
			{"decision": "answer", "held": true},
			{"decision": "answer", "held": true, "answers": map[string]string{"Another?": "Yes"}},
		}
		if a.Kind == model.KindQuestion {
			wrong = append(wrong,
				map[string]any{"decision": "allow", "held": true},
				map[string]any{"decision": "answer", "answers": map[string]string{a.Questions[0].Question: "Angular"}})
		}
		for _, decision := range wrong {
			b.decide(a.ID, decision)
		}
		b.decide("unknown", map[string]any{"decision": "deny"})
		b.snapshot("still held", 1)
		b.decide(a.ID, map[string]any{"decision": "deny"})
		b.decide(a.ID, map[string]any{"decision": "deny"})
		b.end(c)
	}))
	f.add(t, "released by the editor", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, _ model.Approval) {
		b.releaseAll()
		b.end(c)
	}))
	f.add(t, "stopped from the session's tile", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, a model.Approval) {
		b.stop(a.SessionID)
		b.end(c)
	}))
	f.add(t, "the hook hangs up", model.HoldHandoff, asked(func(b *boundary, c *boundaryCall, _ model.Approval) {
		b.write("the hook closes its connection\n")
		c.hangUp()
		b.wait(c)
		b.snapshot("after", 0)
	}))

	for _, mode := range []string{model.HoldHandoff, model.HoldRace} {
		f.addTimed(t, "time limit, "+mode+" mode", mode, func(b *boundary) {
			start := time.Now()
			c := b.ask(b.body(name), 1)
			b.snapshot("held", 1)
			id := b.pendingItems()[0].ID
			b.wait(c)
			b.write("the hook is answered after %v\n", time.Since(start))
			b.end(c)
			b.decide(id, map[string]any{"decision": "deny"})
		})
	}
	f.addTimed(t, "the phone leaves", model.HoldHandoff, func(b *boundary) {
		c := b.ask(b.body(name), 1)
		b.snapshot("held", 1)
		start := time.Now()
		b.write("the phone's stream closes\n")
		b.hangUp()
		b.wait(c)
		b.write("the hook is answered after %v\n", time.Since(start))
		b.reply("hook is told", c)
		b.connect()
		b.snapshot("the phone returns", 0)
	})
}

// boundaryEvent records the reply to one hook test file that asks for nothing,
// and what it does to the sessions and to held requests, in each situation where
// that may differ.
func boundaryEvent(t *testing.T, f *boundaryFile, name, event string) {
	// start begins a session with a turn that is under way.
	start := func(b *boundary) {
		b.t.Helper()
		b.send("session-start", "SessionStart", b.body("session-start"), boundaryProcess)
		b.send("prompt-submit", "UserPromptSubmit", b.body("prompt-submit"), boundaryProcess)
		b.snapshot("working", 0)
	}
	sendIt := func(b *boundary, body string) {
		b.t.Helper()
		b.send(name, event, body, boundaryProcess)
	}
	sub := map[string]any{"agent_id": boundaryAgent, "agent_type": "Explore"}

	f.add(t, "with no session before", model.HoldHandoff, func(b *boundary) {
		sendIt(b, b.body(name))
		b.snapshot("after", 0)
	})
	f.add(t, "in a working session", model.HoldHandoff, func(b *boundary) {
		start(b)
		sendIt(b, b.body(name))
		b.snapshot("after", 0)
	})
	f.add(t, "after a finished turn", model.HoldHandoff, func(b *boundary) {
		start(b)
		b.send("stop", "Stop", b.body("stop"), boundaryProcess)
		b.snapshot("finished", 0)
		sendIt(b, b.body(name))
		b.snapshot("after", 0)
	})
	f.add(t, "after a request was given back", model.HoldHandoff, func(b *boundary) {
		start(b)
		c := b.ask(b.body("permission-bash"), 1)
		b.snapshot("held", 1)
		b.decide(b.pendingItems()[0].ID, map[string]any{"decision": "release"})
		b.end(c)
		sendIt(b, b.body(name))
		b.snapshot("after the event", 0)
	})

	held := func(request string, fields map[string]any) func(*boundary) {
		return func(b *boundary) {
			b.t.Helper()
			start(b)
			c := b.ask(b.body(request), 1)
			b.snapshot("held", 1)
			sendIt(b, b.changed(name, fields))
			// The list is published before the event is answered.
			if len(b.pendingItems()) == 0 {
				b.write("the request is no longer held\n")
				b.end(c)
				return
			}
			b.write("the request is still held\n")
			b.snapshot("after", 1)
		}
	}
	f.add(t, "with a request held", model.HoldHandoff, held("permission-bash", nil))
	f.add(t, "with a subagent's request held", model.HoldHandoff, held("permission-subagent", nil))
	f.add(t, "from the subagent, its request held", model.HoldHandoff, held("permission-subagent", sub))
	f.add(t, "from the subagent, the main request held", model.HoldHandoff, held("permission-bash", sub))

	stopping := func(fields map[string]any) func(*boundary) {
		return func(b *boundary) {
			b.t.Helper()
			start(b)
			b.stop(boundarySession)
			b.snapshot("stopping", 0)
			sendIt(b, b.changed(name, fields))
			b.snapshot("after", 0)
			// Whether the session is still to stop.
			b.send("then pre-tool-bash", "PreToolUse", b.body("pre-tool-bash"), boundaryProcess)
			b.send("then post-tool-bash", "PostToolUse", b.body("post-tool-bash"), boundaryProcess)
			b.snapshot("at the end", 0)
		}
	}
	f.add(t, "after the phone asked to stop", model.HoldHandoff, stopping(nil))
	f.add(t, "from the subagent, after the phone asked to stop", model.HoldHandoff, stopping(sub))
}

// boundaryQuestions records the kinds of question that the hook test files do
// not hold, made from the one they do.
func boundaryQuestions(t *testing.T, f *boundaryFile) {
	// with is permission-question.json with its questions changed.
	with := func(b *boundary, change func([]any) []any) string {
		b.t.Helper()
		var in struct {
			Input struct {
				Questions []any `json:"questions"`
			} `json:"tool_input"`
		}
		if err := json.Unmarshal([]byte(b.body("permission-question")), &in); err != nil {
			b.t.Fatal(err)
		}
		return b.changed("permission-question", map[string]any{
			"tool_input": map[string]any{"questions": change(in.Input.Questions)}})
	}
	multi := func(q []any) []any {
		q[0].(map[string]any)["multiSelect"] = true
		return q
	}
	two := func(q []any) []any {
		return append(multi(q), map[string]any{"question": "Which <test> runner?", "header": "Tests",
			"options": []any{map[string]any{"label": "Vitest"}, map[string]any{"label": "Jest, the old one"}}})
	}
	ask := func(title string, change func([]any) []any, answers ...map[string]string) {
		f.add(t, title, model.HoldHandoff, func(b *boundary) {
			c := b.ask(with(b, change), 1)
			b.snapshot("held", 1)
			id := b.pendingItems()[0].ID
			for _, a := range answers {
				b.decide(id, map[string]any{"decision": "answer", "answers": a})
				if len(b.pendingItems()) == 0 {
					b.end(c)
					return
				}
			}
			b.write("still held\n")
		})
	}
	const framework, runner = "Which framework?", "Which <test> runner?"
	ask("several choices, one picked", multi, map[string]string{framework: "Vue"})
	ask("several choices, two picked", multi,
		map[string]string{framework: "Svelte, React"}, // out of order, so refused
		map[string]string{framework: "React, Svelte"})
	ask("several choices, all picked", multi, map[string]string{framework: "React, Vue, Svelte"})
	ask("two questions", two,
		map[string]string{framework: "React"}, // one is not answered, so refused
		map[string]string{framework: "React, Vue", runner: "Jest, the old one"})

	f.add(t, "no question to show", model.HoldHandoff, func(b *boundary) {
		b.send("hook is told", "PermissionRequest", with(b, func([]any) []any { return []any{} }), boundaryProcess)
		b.snapshot("after", 0)
	})
}

// boundarySessions records what takes several sessions or several requests.
func boundarySessions(t *testing.T, f *boundaryFile) {
	other := func(digit string) map[string]any { return map[string]any{"session_id": boundaryID(digit)} }

	f.add(t, "a new session of the same process takes the slot", model.HoldHandoff, func(b *boundary) {
		b.send("first", "SessionStart", b.body("session-start"), 100)
		b.send("second", "SessionStart", b.changed("session-start", other("2")), 200)
		b.snapshot("two sessions", 0)
		b.send("third, of the first's process", "SessionStart", b.changed("session-start", other("3")), 100)
		b.snapshot("after", 0)
	})

	two := func(process int, second map[string]any) func(*boundary) (first, next *boundaryCall) {
		return func(b *boundary) (first, next *boundaryCall) {
			b.t.Helper()
			first = b.ask(b.body("permission-bash"), 1)
			next = b.askFrom(process, b.changed("permission-edit", second), 2)
			b.snapshot("held", 2)
			return first, next
		}
	}
	both := func(b *boundary, first, next *boundaryCall) {
		b.t.Helper()
		b.reply("first hook is told", first)
		b.reply("second hook is told", next)
		b.snapshot("after", 0)
	}
	f.add(t, "two sessions' requests, released by the editor", model.HoldHandoff, func(b *boundary) {
		first, next := two(200, other("2"))(b)
		b.releaseAll()
		both(b, first, next)
	})
	f.add(t, "two sessions' requests, the second answered first", model.HoldHandoff, func(b *boundary) {
		first, next := two(200, other("2"))(b)
		b.decide(b.pendingItems()[1].ID, map[string]any{"decision": "allow", "held": true})
		b.reply("second hook is told", next)
		b.snapshot("one left", 1)
		b.decide(b.pendingItems()[0].ID, map[string]any{"decision": "deny"})
		b.reply("first hook is told", first)
		b.snapshot("after", 0)
	})
	f.add(t, "two requests of one session, stopped from its tile", model.HoldHandoff, func(b *boundary) {
		first, next := two(boundaryProcess, nil)(b)
		b.stop(boundarySession)
		both(b, first, next)
		b.send("then pre-tool-bash", "PreToolUse", b.body("pre-tool-bash"), boundaryProcess)
	})
	f.add(t, "asked after the phone asked to stop", model.HoldHandoff, func(b *boundary) {
		b.send("prompt-submit", "UserPromptSubmit", b.body("prompt-submit"), boundaryProcess)
		b.snapshot("working", 0)
		b.stop(boundarySession)
		c := b.ask(b.body("permission-bash"), 1)
		b.snapshot("held", 1)
		b.decide(b.pendingItems()[0].ID, map[string]any{"decision": "allow", "held": true})
		b.end(c)
		b.send("then pre-tool-bash", "PreToolUse", b.body("pre-tool-bash"), boundaryProcess)
		b.snapshot("at the end", 0)
	})
}
