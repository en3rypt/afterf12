package httpd

// The way in: why a phone is turned away, the mark of the page's files, the end
// of the certificate, what the setup port serves, what is sent of a page file,
// and what a page about work is told.

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"deck/internal/actions"
	"deck/internal/cert"
	"deck/internal/model"
	"deck/web"
)

// TestRule179: every refusal has its word, and nothing about a code or a
// signature says more than before.
func TestRule179(t *testing.T) {
	want := func(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || w.Body.String() != body+"\n" {
			t.Errorf("%d %q, want %d %q", w.Code, w.Body, status, body)
		}
	}
	const (
		address = `{"error":"forbidden","message":"This address isn't allowed","cause":"address"}`
		network = `{"error":"forbidden","message":"Only this network can connect","cause":"network"}`
	)

	t.Run("turned away", func(t *testing.T) {
		own := newOwn(t, lanIP)
		own.open = true
		r := newRig(t, withOwn(own))
		for name, h := range map[string]struct {
			handler http.Handler
			request func() *http.Request
		}{
			"phone": {r.phone, func() *http.Request { return phoneRequest("GET", "/", "") }},
			"setup": {r.setupPage(), func() *http.Request { return setupRequest("GET", "/") }},
		} {
			funnel := h.request()
			funnel.Header.Set(funnelHeader, "?1")
			want(t, serve(h.handler, funnel), 403, address)
			far := h.request()
			far.RemoteAddr = "8.8.8.8:1"
			want(t, serve(h.handler, far), 403, network)
			named := h.request()
			named.Host = "evil.example:47800"
			want(t, serve(h.handler, named), 403, address)
			foreign := h.request()
			foreign.Header.Set("Origin", "http://evil.example")
			// A page of another site is no phone to help.
			want(t, serve(h.handler, foreign), 403, `{"error":"forbidden","message":"This page isn't allowed"}`)
			if t.Failed() {
				t.Fatal(name)
			}
		}
	})

	t.Run("no room", func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("Phone")
		for i := range 8 {
			sub, err := r.hub.Subscribe(strings.Repeat("x", i+1))
			if err != nil {
				t.Fatal(err)
			}
			defer sub.Close()
		}
		want(t, serve(r.phone, signed(d, "GET", "/api/events", "")), 429,
			`{"error":"limited","message":"Too many phones connected","cause":"full"}`)
	})

	// The same bytes as ever for an unknown phone, a wrong code, a used one and
	// one whose time is over.
	t.Run("codes and signatures", func(t *testing.T) {
		r := newRig(t)
		const unpaired = `{"error":"auth","message":"This phone isn't paired"}`
		unknown := device{id: model.NewID("d"), key: make([]byte, 32)}
		want(t, serve(r.phone, signed(unknown, "GET", "/api/events", "")), 401, unpaired)

		refused := func(id string, secret []byte) {
			t.Helper()
			code, body := r.pairWith(id, secret, pairBody(id, "Phone"))
			if code != 401 || string(body) != unpaired+"\n" {
				t.Errorf("%d %q", code, body)
			}
		}
		id, _ := r.offer()
		refused(id, make([]byte, 16)) // wrong
		id, secret := r.offer()
		if code, body := r.pairWith(id, secret, pairBody(id, "Phone")); code != 200 {
			t.Fatalf("%d %q", code, body)
		}
		refused(id, secret) // used
		id, secret = r.offer()
		r.pairing.End(id)
		refused(id, secret) // run out
		for range 10 - 4 {
			refused(id, secret)
		}
		want(t, serve(r.phone, phoneRequest("GET", "/", "")), 429,
			`{"error":"limited","message":"Too many attempts","cause":"attempts"}`)
	})
}

// firstEvent opens a stream and returns what it sends first: the hello.
func (r *rig) firstEvent(req *http.Request) model.Hello {
	r.t.Helper()
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	w := &flushed{httptest.NewRecorder(), cancel}
	r.phone.ServeHTTP(w, req.WithContext(ctx))
	body := w.Body.String()
	data, ok := strings.CutPrefix(body, "event: hello\ndata: ")
	data, _, _ = strings.Cut(data, "\n")
	if !ok {
		r.t.Fatalf("status %d, body %q", w.Code, body)
	}
	var hello model.Hello
	if err := model.DecodeStrict(strings.NewReader(data), &hello); err != nil {
		r.t.Fatal(err)
	}
	return hello
}

// flushed ends the request as soon as something of the answer is sent.
type flushed struct {
	*httptest.ResponseRecorder
	sent context.CancelFunc
}

func (f *flushed) Flush() { f.sent() }

func TestPageMark(t *testing.T) {
	files := func() fstest.MapFS {
		f := pages()
		f["phone/index.html"] = page(`<html data-page="%PAGE%"><head></head><title>%NAME%</title></html>`)
		return f
	}
	marked := regexp.MustCompile(`data-page="([0-9a-f]{16})"`)
	// mark is the mark of a program with these files: the same in the hello, in
	// the page and in the page of an installed app.
	mark := func(t *testing.T, f fstest.MapFS) string {
		t.Helper()
		private := &fakePrivate{host: tailHost}
		r := newRig(t, with(private), func(d *Deps) { d.Static = f })
		req := proxyRequest("GET", "/", "")
		req.Header.Set("User-Agent", chromeAndroid)
		installed := serve(r.phone, req).Body.String()
		private.set("")
		plain := serve(r.phone, phoneRequest("GET", "/", "")).Body.String()
		a, b := marked.FindStringSubmatch(plain), marked.FindStringSubmatch(installed)
		if a == nil || b == nil || a[1] != b[1] || !strings.Contains(installed, `rel="manifest"`) {
			t.Fatalf("pages %q and %q", plain, installed)
		}
		d := r.addDevice("Phone")
		if hello := r.firstEvent(signed(d, "GET", "/api/events", "")); hello.Page != a[1] {
			t.Errorf("hello %q, page %q", hello.Page, a[1])
		}
		return a[1]
	}
	first := mark(t, files())
	if again := mark(t, files()); again != first {
		t.Errorf("the same files: %s and %s", first, again)
	}
	for name, change := range map[string]func(f fstest.MapFS){
		"one byte":    func(f fstest.MapFS) { f["extra/mono.css"] = page(".dk[data-look=\"mono\"] { --r: 5px; }\n") },
		"a new file":  func(f fstest.MapFS) { f["extra/new.js"] = page("export const b = 1;\n") },
		"a file gone": func(f fstest.MapFS) { delete(f, "shared/tokens.css") },
	} {
		f := files()
		change(f)
		if got := mark(t, f); got == first {
			t.Errorf("%s leaves the mark", name)
		}
	}
	// What is not sent to the phone changes nothing.
	f := files()
	f["admin/admin.js"] = page("export const other = true;\n")
	f["extra/mono.css"] = page("/* why */" + string(f["extra/mono.css"].Data))
	if got := mark(t, f); got != first {
		t.Errorf("a file of the editor and a comment change the mark")
	}
}

// The end of the own certificate is told over it, in its last 30 days.
func TestEnds(t *testing.T) {
	own := newOwn(t, lanIP)
	private := &fakePrivate{}
	r := newRig(t, withOwn(own), with(private))
	d := r.addDevice("Phone")
	own.set(ownTag)
	day := 24 * time.Hour
	hello := func(left time.Duration) (int64, int64) {
		own.made.Ends = time.Now().Add(left)
		return r.firstEvent(signedTLS(d, "GET", "/api/events", "")).Ends, model.Ms(own.made.Ends)
	}
	for _, c := range []struct {
		name string
		left time.Duration
		told bool
	}{
		{"31 days", 31 * day, false},
		{"30 days", 30*day - time.Minute, true},
		{"the last", time.Minute, true},
		{"over", -time.Minute, false},
	} {
		got, ends := hello(c.left)
		if want := map[bool]int64{true: ends}[c.told]; got != want {
			t.Errorf("%s: ends %d, want %d", c.name, got, want)
		}
	}

	// Only over the certificate, and not while the private connection is on.
	own.made.Ends = time.Now().Add(day)
	own.set("")
	if got := r.firstEvent(signed(d, "GET", "/api/events", "")).Ends; got != 0 {
		t.Errorf("over Wi-Fi: %d", got)
	}
	own.set(ownTag)
	private.set(tailHost)
	req := proxyRequest("GET", "/api/events", "")
	req.Header.Set("X-Deck-Auth", signature(d.id, d.key, "GET", "/api/events", "", time.Now()))
	if got := r.firstEvent(req).Ends; got != 0 {
		t.Errorf("over the private connection: %d", got)
	}
}

// TestRule180: the setup port serves the shared files, its own and the two of
// the frame, and no answer of it holds a fingerprint.
func TestRule180(t *testing.T) {
	own := newOwn(t, lanIP)
	own.open = true
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	setup := r.setupPage()

	var served []string
	for path := range setup.files {
		served = append(served, path)
		if !strings.HasPrefix(path, "/s/shared/") && !strings.HasPrefix(path, "/s/setup/") &&
			path != "/" && path != "/s/extra/frame.js" && path != "/s/extra/frame.css" {
			t.Errorf("serves %s", path)
		}
	}
	entries, err := fs.ReadDir(web.FS, "extra")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		path := "/s/extra/" + e.Name()
		status := http.StatusNotFound
		if e.Name() == "frame.js" || e.Name() == "frame.css" {
			status = http.StatusOK
		}
		if w := serve(setup, setupRequest("GET", path)); w.Code != status {
			t.Errorf("%s: status %d, want %d", path, w.Code, status)
		}
	}

	fingerprint := cert.Fingerprint(own.made.Authority)
	pairs := regexp.MustCompile(`(?i)[0-9a-f]{2}(:[0-9a-f]{2}){5}`)
	for _, path := range append(served, "/about", "/"+certFile) {
		body := serve(setup, setupRequest("GET", path)).Body.String()
		for _, mark := range []string{fingerprint, strings.ReplaceAll(fingerprint, ":", "")} {
			if strings.Contains(strings.ToUpper(body), mark) {
				t.Errorf("%s holds the fingerprint", path)
			}
		}
		if path != "/"+certFile && !strings.HasSuffix(path, ".png") && pairs.MatchString(body) {
			t.Errorf("%s holds what looks like a fingerprint", path)
		}
	}
	about := decode[model.SetupInfo](t, serve(setup, setupRequest("GET", "/about")))
	if about.Left != int(fakeLeft/time.Second) {
		t.Errorf("left = %d", about.Left)
	}
}

func TestWithoutComments(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"a.js", "// why\nconst a = 1; // kept\n\t  // why\n", "\nconst a = 1; // kept\n\n"},
		{"a.js", "  /* kept */\nconst u = 'http://x';\n// last", "  /* kept */\nconst u = 'http://x';\n"},
		{"a.js", "// why\r\nx\r\n", "\r\nx\r\n"},
		{"a.css", "/* why */\na { color: red; } /* why\nmore */\nb {}\n", "\na { color: red; } \n\nb {}\n"},
		{"a.css", "a {}\n/* open\n", "a {}\n\n"},
		{"a.css", "// not one\n", "// not one\n"},
		{"a.html", "<!-- kept -->\n// kept\n/* kept */\n", "<!-- kept -->\n// kept\n/* kept */\n"},
		{"a.mp4", "//\n/**/", "//\n/**/"},
	} {
		if got := string(withoutComments(c.name, []byte(c.in))); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestRule181, with web's TestNoFalseComments: what is sent of a script or a
// stylesheet is the file without its comment lines and nothing less, and every
// line keeps its number.
func TestRule181(t *testing.T) {
	r := newRig(t, func(d *Deps) { d.Static = web.FS })
	blocks := regexp.MustCompile(`(?s)/\*.*?\*/`)
	shorter := 0
	for name, files := range map[string]static{"phone": r.phone.files, "editor": r.admin.files, "setup": r.setupPage().files} {
		for url, a := range files {
			file, ok := strings.CutPrefix(url, "/s/")
			if !ok {
				continue
			}
			source, err := fs.ReadFile(web.FS, file)
			if err != nil {
				t.Fatal(err)
			}
			want := string(source)
			switch {
			case strings.HasSuffix(file, ".js"):
				lines := strings.Split(want, "\n")
				for i, line := range lines {
					if strings.HasPrefix(strings.TrimLeft(line, " \t"), "//") {
						lines[i] = ""
					}
				}
				want = strings.Join(lines, "\n")
			case strings.HasSuffix(file, ".css"):
				want = blocks.ReplaceAllStringFunc(want, func(c string) string {
					return strings.Repeat("\n", strings.Count(c, "\n"))
				})
			}
			if string(a.data) != want || strings.Count(want, "\n") != bytes.Count(source, []byte("\n")) {
				t.Errorf("%s: %s is not sent as the file without its comments", name, file)
			}
			if a.etag != newAsset(a.data, a.kind, false).etag {
				t.Errorf("%s: %s has the ETag of other bytes", name, file)
			}
			if len(a.data) < len(source) {
				shorter++
			}
		}
	}
	if shorter < 20 {
		t.Errorf("only %d files are shorter than their source", shorter)
	}
}

// TestRule176: a phone is told what keys start and what a run does, and never a
// prompt, a folder, a command, an address or what is copied.
func TestRule176(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("commands are run by zsh")
	}
	t.Setenv("ZDOTDIR", t.TempDir())
	r := newRig(t)
	s := server(t, r.phone)
	d := r.addDevice("Phone")
	marks := []string{"PROMPT-MARK", "FOLDER-MARK", "COMMAND-MARK", "ADDRESS-MARK", "CLIP-MARK"}
	folder := t.TempDir() + "/FOLDER-MARK"
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	r.change(func(c *model.Config) {
		c.Projects[0].Path = folder
		c.Macros[1].Project = c.Projects[0].ID
		c.Macros[1].Steps = model.List[model.Step]{
			{Type: model.StepShell, Script: "true # COMMAND-MARK", Cwd: folder},
			{Type: model.StepURLOpen, URL: "http://ADDRESS-MARK.invalid/"},
			{Type: model.StepClipboard, Text: "CLIP-MARK"},
		}
		key := &c.Profiles[0].Pages[0].Keys[0]
		key.ID, key.Label, key.Icon = "k_marked", "Start", model.Icon{Type: model.IconAuto}
		key.Action = model.Action{
			Type: model.ActClaudeNew, Project: c.Projects[0].ID, Mode: model.ModeTerminal, Prompt: "PROMPT-MARK",
		}
	})
	config, _ := r.store.Config()
	r.hub.SetLayout(actions.BuildLayout(config, 1, func(string) string { return "" }))
	id, err := r.macros.Start(config.Macros[1], config.Projects)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if detail, _ := r.macros.Tail(id); detail.Status != model.RunRunning {
			if detail.Status != model.RunOK {
				t.Fatalf("the run: %+v", detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run did not end")
		}
	}
	r.hub.Update(func(state *model.State) { state.Runs = r.macros.Runs() })

	var told []string
	st := openStream(t, s, d)
	for range 5 {
		e := st.next(t)
		told = append(told, e.name+" "+e.data)
	}
	w := serve(r.phone, signed(d, "GET", "/api/run?id="+id, ""))
	wantOK(t, w)
	told = append(told, "run "+w.Body.String())
	all := strings.Join(told, "\n")
	for _, mark := range marks {
		if strings.Contains(all, mark) {
			t.Errorf("a phone got %s:\n%s", mark, all)
		}
	}
	detail := decode[model.RunDetail](t, w)
	var labels []string
	for _, step := range detail.Steps {
		labels = append(labels, step.Label+"/"+step.Status)
	}
	if want := []string{"Running command/ok", "Opening page/ok", "Copying/ok"}; !slices.Equal(labels, want) {
		t.Errorf("steps = %v", labels)
	}
	if !strings.Contains(all, `"starts":[`) || !strings.Contains(all, `"key":"k_marked"`) {
		t.Errorf("no prepared session: %s", all)
	}

	// The output of a run needs the right to run macros, as before.
	devices := r.store.Devices()
	i := slices.IndexFunc(devices, func(m model.Device) bool { return m.ID == d.id })
	without := devices[i]
	without.May = model.List[string]{model.MayKeys, model.MaySessions}
	if err := r.store.PutDevice(without); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.store.May(d.id), without.May) {
		t.Fatalf("rights: %v", r.store.May(d.id))
	}
	wantError(t, serve(r.phone, signed(d, "GET", "/api/run?id="+id, "")), 403, "forbidden", "")
}
