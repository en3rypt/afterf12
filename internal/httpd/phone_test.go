package httpd

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/agent"
	"deck/internal/auth"
	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/platform"
)

// flushWriter is a response that can be read while it is being written.
type flushWriter struct {
	header http.Header
	body   syncBuffer
}

func (f *flushWriter) Header() http.Header         { return f.header }
func (f *flushWriter) Write(p []byte) (int, error) { return f.body.Write(p) }
func (f *flushWriter) WriteHeader(int)             {}
func (f *flushWriter) Flush()                      {}

func TestStreamOrder(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("Pixel")
	s := server(t, r.phone)
	st := openStream(t, s, d)
	if st.status != http.StatusOK {
		t.Fatalf("status = %d", st.status)
	}
	for name, want := range map[string]string{
		"Content-Type":            "text/event-stream",
		"Cache-Control":           "no-store",
		"X-Accel-Buffering":       "no",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "",
	} {
		if got := st.header.Get(name); got == "" || want != "" && got != want {
			t.Errorf("%s = %q", name, got)
		}
	}
	var names []string
	var first event
	for i := range 5 {
		e := st.next(t)
		if i == 0 {
			first = e
		}
		names = append(names, e.name)
	}
	if got := strings.Join(names, " "); got != "hello layout state approvals widgets" {
		t.Errorf("events = %s", got)
	}
	var hello model.Hello
	if err := model.DecodeStrict(strings.NewReader(first.data), &hello); err != nil {
		t.Fatal(err)
	}
	want := model.Hello{
		Inst: r.store.Inst(), Name: brand.Name, Host: "macbook", OS: "macos", Version: brand.Version,
		Now: hello.Now, Start: hello.Start,
		Device: model.HelloDevice{ID: d.id, Name: "Pixel", May: model.FullControl()}, KeepAwake: true,
		Page: r.phone.page,
	}
	if !reflect.DeepEqual(hello, want) || time.Since(time.UnixMilli(hello.Now)).Abs() > time.Minute ||
		hello.Start == 0 || hello.Start > hello.Now {
		t.Errorf("hello = %+v", hello)
	}
	if seen := r.store.Devices()[0].LastSeen; seen == 0 {
		t.Error("the stream did not mark the phone as seen")
	}

	// Later changes follow.
	r.hub.SetApprovals([]model.Approval{{ID: "a1"}})
	if e := st.next(t); e.name != model.EvApprovals || !strings.Contains(e.data, `"a1"`) {
		t.Errorf("event = %+v", e)
	}
	st.stop()
	for deadline := time.Now().Add(time.Minute); r.hub.Phones() != 0; {
		if time.Now().After(deadline) {
			t.Fatal("the stream was not given up")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("Pixel")
		ctx, cancel := context.WithCancel(context.Background())
		req := signed(d, "GET", "/api/events", "")
		local := req.Context().Value(http.LocalAddrContextKey)
		req = req.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, local))

		w := &flushWriter{header: http.Header{}}
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.phone.ServeHTTP(w, req)
		}()
		beats := func() int {
			synctest.Wait()
			return strings.Count(w.body.String(), ": hb\n\n")
		}
		if n := beats(); n != 0 {
			t.Fatalf("%d heartbeats at once", n)
		}
		for i, step := range []struct {
			sleep time.Duration
			want  int
		}{
			{15*time.Second - time.Millisecond, 0},
			{time.Millisecond, 1},
			{15 * time.Second, 2},
			{15 * time.Second, 3},
		} {
			time.Sleep(step.sleep)
			if n := beats(); n != step.want {
				t.Errorf("step %d: %d heartbeats, want %d", i, n, step.want)
			}
		}
		if got := strings.Count(w.body.String(), "event: "); got != 5 {
			t.Errorf("%d events", got)
		}
		cancel()
		<-done
	})
}

// slowApps holds OpenApp until it is let go.
type slowApps struct {
	platform.Platform
	started chan struct{}
	release chan struct{}
}

func (s slowApps) OpenApp(ctx context.Context, id string) error {
	s.started <- struct{}{}
	<-s.release
	return s.Platform.OpenApp(ctx, id)
}

func TestDedupe(t *testing.T) {
	press := func(rid string) string { return `{"rid":"` + rid + `","keyId":"k_app1","held":false}` }

	t.Run("replay", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			one, two := r.addDevice("1"), r.addDevice("2")
			count := func() int { return len(r.fake.CallsTo("OpenApp")) }

			first := r.post(one, "/api/press", press("same"))
			wantOK(t, first)
			r.fake.Fail("OpenApp", errors.New("boom"))
			again := r.post(one, "/api/press", press("same"))
			if again.Code != first.Code || again.Body.String() != first.Body.String() || count() != 1 {
				t.Errorf("replay: %d %s after %d calls", again.Code, again.Body, count())
			}
			// Another phone's request ID is its own, and a failure is kept too.
			failed := r.post(two, "/api/press", press("same"))
			wantError(t, failed, 500, "failed", "Didn't work")
			r.fake.Fail("OpenApp", nil)
			wantError(t, r.post(two, "/api/press", press("same")), 500, "failed", "Didn't work")
			if count() != 2 {
				t.Errorf("%d calls", count())
			}
			time.Sleep(2*time.Minute - time.Second)
			r.post(one, "/api/press", press("same"))
			if count() != 2 {
				t.Errorf("%d calls before 2 minutes", count())
			}
			time.Sleep(time.Second)
			wantOK(t, r.post(one, "/api/press", press("same")))
			if count() != 3 {
				t.Errorf("%d calls after 2 minutes", count())
			}
		})
	})

	t.Run("in flight", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			slow := slowApps{started: make(chan struct{}, 4), release: make(chan struct{})}
			r := newRig(t, func(d *Deps) {
				slow.Platform = d.Platform
				d.Platform = slow
			})
			d := r.addDevice("1")
			answers := make(chan string, 2)
			send := func() { answers <- r.post(d, "/api/press", press("x")).Body.String() }
			go send()
			<-slow.started
			go send()
			synctest.Wait()
			if len(answers) != 0 {
				t.Fatal("answered while the first was running")
			}
			close(slow.release)
			first, second := <-answers, <-answers
			if first != second || first != "{\"status\":\"ok\"}\n" {
				t.Errorf("answers = %q and %q", first, second)
			}
			if n := len(r.fake.CallsTo("OpenApp")); n != 1 {
				t.Errorf("%d calls", n)
			}
		})
	})

	t.Run("request ID", func(t *testing.T) {
		r := newRig(t)
		d := r.addDevice("1")
		for _, body := range []string{press(""), press(strings.Repeat("a", 41)), `{"keyId":"k_app1"}`, `{"rid":1}`, `nonsense`, ``} {
			wantError(t, r.post(d, "/api/press", body), 400, "invalid", "The request isn't valid")
		}
		wantOK(t, r.post(d, "/api/press", press(strings.Repeat("é", 40))))
		if n := len(r.fake.CallsTo("OpenApp")); n != 1 {
			t.Errorf("%d calls", n)
		}
	})

	t.Run("at most 256", func(t *testing.T) {
		var seen dedupe
		for i := range maxReplays + 10 {
			e, first := seen.begin("d", strconv.Itoa(i))
			if !first {
				t.Fatal("not first")
			}
			seen.finish(e, 200, nil)
		}
		if n := len(seen.devices["d"]); n != maxReplays {
			t.Errorf("%d kept", n)
		}
		if _, first := seen.begin("d", strconv.Itoa(maxReplays)); first {
			t.Error("a recent one was dropped")
		}
		if _, first := seen.begin("d", "0"); !first {
			t.Error("the oldest one was kept")
		}
	})
}

func TestActionRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		one, two := r.addDevice("1"), r.addDevice("2")
		press := func(d device, i int) int {
			return r.post(d, "/api/press", `{"rid":"`+strconv.Itoa(i)+`","keyId":"k_app1","held":false}`).Code
		}
		for i := range 30 {
			if code := press(one, i); code != 200 {
				t.Fatalf("press %d: status %d", i, code)
			}
		}
		wantError(t, r.post(one, "/api/press", `{"rid":"x","keyId":"k_app1"}`), 429, "limited", "Too many presses")
		if code := press(two, 0); code != 200 {
			t.Errorf("another phone: status %d", code)
		}
		time.Sleep(time.Second)
		if code := press(one, 31); code != 200 {
			t.Errorf("a second later: status %d", code)
		}
	})
}

func TestPhoneAPI(t *testing.T) {
	r := newRig(t)
	d := r.addDevice("1")

	w := serve(r.phone, phoneRequest("GET", "/ping", ""))
	wantOK(t, w)
	ping := decode[model.PingResponse](t, w)
	if !ping.OK || ping.Inst != r.store.Inst() || ping.Local != "macbook.local" || ping.Now == 0 {
		t.Errorf("ping = %+v", ping)
	}

	started := decode[model.ActionResponse](t, r.post(d, "/api/press", `{"rid":"1","keyId":"k_start","held":true}`))
	if started.Status != "started" || started.RunID == "" {
		t.Fatalf("press = %+v", started)
	}
	busy := decode[model.ActionResponse](t, r.post(d, "/api/press", `{"rid":"2","keyId":"k_start","held":true}`))
	if busy.Status != "busy" {
		t.Errorf("press = %+v", busy)
	}
	get := func(id string) *http.Request { return signed(d, "GET", "/api/run?id="+id, "") }
	detail := decode[model.RunDetail](t, serve(r.phone, get(started.RunID)))
	if detail.ID != started.RunID || detail.Status != model.RunRunning {
		t.Errorf("run = %+v", detail)
	}
	wantError(t, serve(r.phone, get("nope")), 404, "notfound", "No such run")
	wantOK(t, r.post(d, "/api/run/cancel", `{"rid":"3","runId":"`+started.RunID+`"}`))
	for deadline := time.Now().Add(time.Minute); r.macros.Runs()[0].Status == model.RunRunning; {
		if time.Now().After(deadline) {
			t.Fatal("not cancelled")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Cancelling an ended run is no error.
	wantOK(t, r.post(d, "/api/run/cancel", `{"rid":"4","runId":"`+started.RunID+`"}`))
	wantError(t, r.post(d, "/api/run/cancel", `{"rid":"5","runId":"nope"}`), 404, "notfound", "No such run")

	wantError(t, r.post(d, "/api/press", `{"rid":"6","keyId":"nope"}`), 404, "notfound", "This key no longer exists")
	wantError(t, r.post(d, "/api/press", `{"rid":"7","keyId":"k_start"}`), 409, "hold", "Hold to run")
	wantError(t, r.post(d, "/api/press", `{"rid":"8","keyId":"k_page"}`), 400, "invalid", "")
	wantError(t, r.post(d, "/api/session", `{"rid":"9","sessionId":"nope","op":"jump"}`), 404, "notfound", "")
	wantError(t, r.post(d, "/api/approval", `{"rid":"10","id":"nope","decision":"allow"}`), 410, "gone", "Already answered")

	big := `{"rid":"11","keyId":"` + strings.Repeat("a", 64<<10) + `"}`
	wantError(t, r.post(d, "/api/press", big), 400, "invalid", "The request is too large")

	wantError(t, serve(r.phone, signed(d, "GET", "/api/press", "")), 404, "notfound", "")
	wantError(t, serve(r.phone, signed(d, "GET", "/api/nope", "")), 404, "notfound", "")
}

func TestPairNameTaken(t *testing.T) {
	r := newRig(t)
	pair := func(name string) model.PairResponse {
		t.Helper()
		id, secret := r.offer()
		body, err := json.Marshal(model.PairRequest{PairID: id, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		code, data := r.pairWith(id, secret, string(body))
		if code != 200 {
			t.Fatalf("pair %q: %d %s", name, code, data)
		}
		var made model.PairResponse
		if err := model.DecodeStrict(bytes.NewReader(data), &made); err != nil {
			t.Fatal(err)
		}
		// The stored key is the one both sides derive from the secret.
		key, ok := r.store.DeviceKey(made.DeviceID)
		if !ok || made.Inst != r.store.Inst() || !strings.HasPrefix(made.DeviceID, "d_") || len(made.DeviceID) != 18 {
			t.Fatalf("made = %+v", made)
		}
		wantOK(t, r.post(device{made.DeviceID, key}, "/api/press", `{"rid":"1","keyId":"k_app1"}`))
		if status, got := r.pairing.Status(id); status != "paired" || got != made.DeviceID {
			t.Errorf("status = %s %s", status, got)
		}
		return made
	}
	for i, want := range []string{"Android phone", "Android phone 2", "Android phone 3"} {
		if got := pair("  Android phone ").Name; got != want {
			t.Errorf("phone %d is called %q, want %q", i, got, want)
		}
	}
	long := strings.Repeat("é", 40)
	if got := pair(long).Name; got != long {
		t.Errorf("name = %q", got)
	}
	if got := pair(long).Name; got != strings.Repeat("é", 38)+" 2" {
		t.Errorf("name = %q", got)
	}

	id, secret := r.offer()
	for name, message := range map[string]string{"  ": "Enter a name", strings.Repeat("a", 41): "Use at most 40 characters"} {
		code, data := r.pairWith(id, secret, pairBody(id, name))
		if code != 400 || !strings.Contains(string(data), message) {
			t.Errorf("name %q: %d %s", name, code, data)
		}
	}
	// The header must name the offer the body names.
	if code, _ := r.pairWith(id, secret, pairBody("p_other", "x")); code != 401 {
		t.Errorf("another pair ID: status %d", code)
	}
	if code, _ := r.pairWith(id, secret, pairBody(id, "Kept")); code != 200 {
		t.Errorf("the offer was used up by refused requests: status %d", code)
	}
}

func TestRange(t *testing.T) {
	r := newRig(t)
	req := phoneRequest("GET", "/s/phone/awake.mp4", "")
	req.Header.Set("Range", "bytes=2-5")
	req.Header.Set("Accept-Encoding", "gzip")
	w := serve(r.phone, req)
	if w.Code != http.StatusPartialContent || w.Body.String() != "2345" {
		t.Errorf("status %d, body %q", w.Code, w.Body)
	}
	for name, want := range map[string]string{
		"Content-Range": "bytes 2-5/16", "Content-Type": "video/mp4", "Content-Encoding": "",
		"Cache-Control": "no-cache", "Accept-Ranges": "bytes",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	whole := phoneRequest("GET", "/s/phone/awake.mp4", "")
	whole.Header.Set("Accept-Encoding", "gzip")
	w = serve(r.phone, whole)
	if w.Code != 200 || w.Body.String() != "0123456789abcdef" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("whole file: %d %q", w.Code, w.Body)
	}
}

func TestETag(t *testing.T) {
	r := newRig(t)
	for path, file := range map[string]string{
		"/s/shared/tokens.css": "shared/tokens.css",
		"/s/phone/app.js":      "phone/app.js",
		"/s/phone/awake.mp4":   "phone/awake.mp4",
	} {
		data := pages()[file].Data
		sum := sha256.Sum256(data)
		tag := `"` + hex.EncodeToString(sum[:])[:16] + `"`

		w := serve(r.phone, phoneRequest("GET", path, ""))
		wantOK(t, w)
		if w.Header().Get("ETag") != tag || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: headers %v", path, w.Header())
		}
		if !bytes.Equal(w.Body.Bytes(), data) {
			t.Errorf("%s: body %q", path, w.Body)
		}

		again := phoneRequest("GET", path, "")
		again.Header.Set("If-None-Match", tag)
		if w := serve(r.phone, again); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
			t.Errorf("%s again: status %d, %d bytes", path, w.Code, w.Body.Len())
		}
	}

	req := phoneRequest("GET", "/s/phone/app.js", "")
	req.Header.Set("Accept-Encoding", "br, gzip")
	w := serve(r.phone, req)
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("headers = %v", w.Header())
	}
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, z); got != string(pages()["phone/app.js"].Data) {
		t.Errorf("unzipped = %q", got)
	}
	refused := phoneRequest("GET", "/s/phone/app.js", "")
	refused.Header.Set("Accept-Encoding", "gzip;q=0")
	if got := serve(r.phone, refused).Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q", got)
	}
	head := serve(r.phone, phoneRequest("HEAD", "/s/phone/app.js", ""))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Errorf("HEAD: %d, %d bytes", head.Code, head.Body.Len())
	}
}

func TestNamePlaceholder(t *testing.T) {
	r := newRig(t)
	for h, req := range map[http.Handler]*http.Request{
		r.phone: phoneRequest("GET", "/", ""),
		r.admin: adminRequest("GET", "/", ""),
	} {
		w := serve(h, req)
		wantOK(t, w)
		body := w.Body.String()
		if strings.Contains(body, "%NAME%") || !strings.Contains(body, "<title>"+brand.Name+"</title>") {
			t.Errorf("index = %q", body)
		}
		if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
	}
	// Only the two index pages are changed.
	w := serve(r.phone, phoneRequest("GET", "/s/phone/app.js", ""))
	if !strings.Contains(w.Body.String(), "%NAME%") {
		t.Error("a script was changed")
	}

	for _, path := range []string{
		"/s/phone/index.html", "/s/phone/INDEX.HTML", "/s/phone/", "/s/phone", "/s/", "/s/phone/notes.txt",
		"/s/phone/.hidden.js", "/s/admin/admin.js", "/favicon.ico", "/sw.js", "/index.html",
		"/s/shared/../phone/app.js", "/phone/app.js",
	} {
		wantError(t, serve(r.phone, phoneRequest("GET", path, "")), 404, "notfound", "Not found")
	}
	wantError(t, serve(r.admin, adminRequest("GET", "/s/phone/app.js", "")), 404, "notfound", "")
	wantError(t, serve(r.phone, phoneRequest("POST", "/", "")), 404, "notfound", "")
	for h, req := range map[http.Handler]*http.Request{
		r.phone: phoneRequest("GET", "/s/shared/tokens.css", ""),
		r.admin: adminRequest("GET", "/s/admin/admin.js", ""),
	} {
		wantOK(t, serve(h, req))
	}
}

func TestIconNames(t *testing.T) {
	r := newRig(t)
	icons := r.deps.Icons
	const notes = "com.apple.Notes"
	url := icons.URL(notes)
	name, ok := strings.CutPrefix(url, "/icon/")
	if !ok || !iconName.MatchString(name) {
		t.Fatalf("url = %q", url)
	}
	for h, req := range map[http.Handler]*http.Request{
		r.phone: phoneRequest("GET", url, ""),
		r.admin: adminRequest("GET", url, ""),
	} {
		w := serve(h, req)
		wantOK(t, w)
		sum := sha256.Sum256(w.Body.Bytes())
		if name != hex.EncodeToString(sum[:])[:16]+".png" {
			t.Errorf("%s does not follow from the content", name)
		}
		if w.Header().Get("Content-Type") != "image/png" ||
			w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("headers = %v", w.Header())
		}
	}

	if got := icons.URL("no.such.app"); got != "" {
		t.Errorf("unknown app: %q", got)
	}
	// A drawn icon is not drawn again, also not after a restart.
	r.fake.Fail("IconPNG", errors.New("boom"))
	if got := icons.URL(notes); got != url {
		t.Errorf("second call: %q", got)
	}
	if got := NewIcons(r.fake, icons.dir).URL(notes); got != url {
		t.Errorf("after a restart: %q", got)
	}
	if got := icons.URL("com.apple.iCal"); got != "" {
		t.Errorf("failed drawing: %q", got)
	}

	if err := os.WriteFile(filepath.Join(icons.dir, "ABCDEFABCDEFABCD.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(icons.dir, "other.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/icon/index.json", "/icon/other.png", "/icon/ABCDEFABCDEFABCD.png", "/icon/0123456789abcdef.png",
		"/icon/../icons/" + name, "/icon/" + name + "/", "/icon/",
	} {
		wantError(t, serve(r.phone, phoneRequest("GET", path, "")), 404, "notfound", "")
	}
}

func TestQRSVG(t *testing.T) {
	got := qrSVG([][]bool{{false, false}, {true, false}})
	want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" shape-rendering="crispEdges">` +
		`<rect width="10" height="10" fill="#fff"/><path fill="#000" d="M4 5h1v1h-1z"/></svg>`
	if got != want {
		t.Errorf("svg = %s", got)
	}
	decoder := xml.NewDecoder(strings.NewReader(got))
	for {
		if _, err := decoder.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPickAddrs(t *testing.T) {
	ip := func(s string) net.Addr {
		prefix := netip.MustParsePrefix(s)
		return &net.IPNet{IP: prefix.Addr().AsSlice(), Mask: net.CIDRMask(prefix.Bits(), prefix.Addr().BitLen())}
	}
	up := func(name string, addrs ...net.Addr) netInterface {
		return netInterface{name: name, flags: net.FlagUp, addrs: addrs}
	}
	list := []netInterface{
		{name: "lo0", flags: net.FlagUp | net.FlagLoopback, addrs: []net.Addr{ip("10.9.9.9/8")}},
		up("utun3", ip("10.0.0.1/8")),
		up("bridge100", ip("192.168.64.1/24")),
		up("awdl0", ip("10.0.0.2/8")),
		up("llw0", ip("10.0.0.3/8")),
		up("vmnet8", ip("172.16.1.1/24")),
		up("anpi0", ip("10.0.0.4/8")),
		up("tap0", ip("10.5.0.1/8")),
		up("en1", ip("fd00::1/64"), ip("169.254.1.1/16"), ip("8.8.8.8/24"), ip("192.168.1.7/24")),
		{name: "en2", addrs: []net.Addr{ip("192.168.2.2/24")}},
		up("en0", ip("::ffff:192.168.0.10/128")),
	}
	var got []string
	for _, a := range pickAddrs(list) {
		got = append(got, a.String())
	}
	if want := "192.168.1.7 192.168.0.10 10.5.0.1"; strings.Join(got, " ") != want {
		t.Errorf("addresses = %v, want %s", got, want)
	}
}

func TestAddrsRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := 0
		c := addrCache{read: func() []netip.Addr { reads++; return nil }}
		c.get()
		time.Sleep(5*time.Second - time.Millisecond)
		c.get()
		if reads != 1 {
			t.Errorf("%d reads within 5 s", reads)
		}
		time.Sleep(time.Millisecond)
		c.get()
		if reads != 2 {
			t.Errorf("%d reads after 5 s", reads)
		}
	})
}

func TestServerLimits(t *testing.T) {
	s := NewServer(http.NotFoundHandler())
	if s.ReadHeaderTimeout != 5*time.Second || s.IdleTimeout != 120*time.Second ||
		s.MaxHeaderBytes != 16<<10 || s.WriteTimeout != 0 || s.ReadTimeout != 0 {
		t.Errorf("server = %+v", s)
	}
}

func TestStatusOf(t *testing.T) {
	for code, want := range map[string]int{
		model.ErrAuth: 401, model.ErrClock: 401, model.ErrForbidden: 403, model.ErrNotFound: 404,
		model.ErrHold: 409, model.ErrConflict: 409, model.ErrGone: 410, model.ErrInvalid: 400,
		model.ErrLimited: 429, model.ErrUnsupported: 501, model.ErrFailed: 500,
	} {
		if got := statusOf(code); got != want {
			t.Errorf("statusOf(%q) = %d, want %d", code, got, want)
		}
	}
}

// The whole path with a real listener: pair, stream and press.
func TestOverTheNetwork(t *testing.T) {
	r := newRig(t)
	s := server(t, r.phone)
	id, encoded, _ := r.pairing.New(model.FullControl(), auth.PairLife)
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	send := func(signer string, key []byte, path, body string) (int, string) {
		req, err := http.NewRequest("POST", s.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Deck-Auth", signature(signer, key, "POST", path, body, time.Now()))
		req.Header.Set("Origin", s.URL)
		resp, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode, readAll(t, resp.Body)
	}
	code, body := send(id, secret, "/api/pair", pairBody(id, "Phone"))
	if code != 200 {
		t.Fatalf("pair: %d %s", code, body)
	}
	var made model.PairResponse
	if err := json.Unmarshal([]byte(body), &made); err != nil {
		t.Fatal(err)
	}
	key, ok := r.store.DeviceKey(made.DeviceID)
	if !ok {
		t.Fatal("no key")
	}
	openStream(t, s, device{made.DeviceID, key}).ready(t)
	code, body = send(made.DeviceID, key, "/api/press", `{"rid":"1","keyId":"k_app1","held":false}`)
	if code != 200 || body != "{\"status\":\"ok\"}\n" {
		t.Errorf("press: %d %q", code, body)
	}
}

// A hook whose connection closes was answered at the computer.
func TestHookDisconnect(t *testing.T) {
	r := newRig(t)
	s := server(t, r.admin)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := `{"session_id":"s","cwd":"/tmp","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`
	req, err := http.NewRequestWithContext(ctx, "POST", s.URL+"/hook/v1/PermissionRequest", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Deck-Hook", r.store.HookToken())
	done := make(chan error, 1)
	go func() {
		resp, err := s.Client().Do(req)
		if err == nil {
			resp.Body.Close()
		}
		done <- err
	}()
	var pending model.Approval
	select {
	case pending = <-r.pending:
	case <-time.After(time.Minute):
		t.Fatal("no approval")
	}
	cancel()
	<-done
	for deadline := time.Now().Add(2 * time.Second); ; {
		err := r.broker.Decide(pending.ID, model.Decision{Choice: "nonsense"})
		if errors.Is(err, agent.ErrGone) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("still pending after the connection closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
