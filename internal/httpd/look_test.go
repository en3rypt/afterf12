package httpd

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"deck/internal/actions"
	"deck/internal/model"
	"deck/web"
)

// The three files that a page loads only when it needs them.
var extraFiles = map[string]string{
	"/s/extra/mono.css":   "text/css; charset=utf-8",
	"/s/extra/frame.js":   "text/javascript; charset=utf-8",
	"/s/extra/session.js": "text/javascript; charset=utf-8",
}

// Each page serves its own folders under /s/ and no other: the phone and the
// editor have the extra files, the setup page only the two of the frame.
func TestPageFolders(t *testing.T) {
	own := newOwn(t, lanIP)
	own.open = true
	r := newRig(t, withOwn(own), func(d *Deps) { d.Static = web.FS })
	setup := r.setupPage()

	all := []string{"admin", "extra", "phone", "setup", "shared"}
	for _, tc := range []struct {
		name    string
		handler http.Handler
		files   static
		request func(method, target string) *http.Request
		folders []string
	}{
		{"phone", r.phone, r.phone.files,
			func(m, p string) *http.Request { return phoneRequest(m, p, "") }, []string{"shared", "phone", "extra"}},
		{"editor", r.admin, r.admin.files,
			func(m, p string) *http.Request { return adminRequest(m, p, "") }, []string{"shared", "admin", "extra"}},
		{"setup", setup, setup.files, setupRequest,
			[]string{"shared", "setup", "extra/frame.js", "extra/frame.css"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ask := func(method, path string) *httptest.ResponseRecorder {
				return serve(tc.handler, tc.request(method, path))
			}
			want := []string{"/"}
			for _, dir := range all {
				entries, err := fs.ReadDir(web.FS, dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					if _, known := contentType(e.Name()); !known || e.Name() == indexFile {
						continue
					}
					path := "/s/" + dir + "/" + e.Name()
					if slices.Contains(tc.folders, dir) || slices.Contains(tc.folders, dir+"/"+e.Name()) {
						want = append(want, path)
						wantOK(t, ask("GET", path))
					} else {
						wantError(t, ask("GET", path), http.StatusNotFound, "notfound", "Not found")
					}
				}
			}
			var got []string
			for path := range tc.files {
				got = append(got, path)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("files = %v, want %v", got, want)
			}

			for path, kind := range extraFiles {
				w := ask("GET", path)
				if !slices.Contains(tc.folders, "extra") && !slices.Contains(tc.folders, strings.TrimPrefix(path, "/s/")) {
					wantError(t, w, http.StatusNotFound, "notfound", "Not found")
					continue
				}
				data, err := fs.ReadFile(web.FS, strings.TrimPrefix(path, "/s/"))
				if err != nil {
					t.Fatal(err)
				}
				data = withoutComments(path, data)
				h := w.Header()
				if w.Code != http.StatusOK || h.Get("Content-Type") != kind || w.Body.String() != string(data) {
					t.Errorf("%s: %d %q, %d bytes", path, w.Code, h.Get("Content-Type"), w.Body.Len())
				}
				if h.Get("Cache-Control") != "no-cache" || h.Get("ETag") == "" || h.Get("X-Content-Type-Options") != "nosniff" {
					t.Errorf("%s: headers %v", path, h)
				}
				zipped := tc.request("GET", path)
				zipped.Header.Set("Accept-Encoding", "gzip")
				if got := serve(tc.handler, zipped).Header().Get("Content-Encoding"); got != "gzip" {
					t.Errorf("%s: Content-Encoding = %q", path, got)
				}
			}
			// Nothing outside the folders, however it is spelled.
			for _, path := range []string{
				"/s/extra", "/s/extra/", "/extra/mono.css", "/s/extra/../admin/admin.js", "/s/shared/../extra/mono.css",
				"/s/web/embed.go", "/s/embed.go",
			} {
				wantError(t, ask("GET", path), http.StatusNotFound, "notfound", "Not found")
			}
		})
	}
}

// A saved look reaches an open stream as a layout, without a reconnect. The
// store's watcher does what the program's does.
func TestSavedLookReachesStream(t *testing.T) {
	r := newRig(t)
	show := func(c model.Config, rev int) {
		r.hub.SetLayout(actions.BuildLayout(c, rev, r.deps.Icons.URL))
	}
	r.store.OnConfig(show)
	config, rev := r.store.Config()
	show(config, rev)

	st := openStream(t, server(t, r.phone), r.addDevice("Pixel"))
	layout := func(e event) model.Layout {
		t.Helper()
		if e.name != model.EvLayout {
			t.Fatalf("event = %s, want %s", e.name, model.EvLayout)
		}
		var l model.Layout
		if err := model.DecodeStrict(strings.NewReader(e.data), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	st.next(t) // hello
	seen := func(v model.LookView, want model.LookSettings) bool {
		theme := want.Theme
		if theme == model.ThemeMoss { // which has no files of its own
			theme = model.ThemeMade
		}
		return v.Theme == theme && (v.Sheet != "") == (theme == model.ThemeMade)
	}
	if got := layout(st.next(t)).Look; !seen(got, config.Settings.Look) {
		t.Errorf("first look = %+v", got)
	}
	st.next(t) // state
	st.next(t) // approvals
	st.next(t) // widgets

	for _, look := range []model.LookSettings{
		{Theme: model.ThemeMoss},
		config.Settings.Look, // and back to the default
	} {
		config, rev := r.store.Config()
		config.Settings.Look = look
		body, err := json.Marshal(model.ConfigEnvelope{Rev: rev, Config: config})
		if err != nil {
			t.Fatal(err)
		}
		wantOK(t, r.editor("PUT", "/admin/config", string(body)))
		if got := layout(st.next(t)).Look; !seen(got, look) {
			t.Errorf("look = %+v, want %+v", got, look)
		}
	}
}
