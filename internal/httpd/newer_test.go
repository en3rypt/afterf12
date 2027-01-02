package httpd

import (
	"net/http"
	"strings"
	"testing"

	"deck/internal/auth"
	"deck/internal/model"
)

// While the settings are of a newer version the editor's port serves the page,
// lets the editor in and tells it so, with the checks it always makes.
func TestNewerServer(t *testing.T) {
	const message = "The settings were made by a newer version of AfterF12, and this one is 0.1.0. " +
		"The file was left as it is, so your deck is still in it. Update AfterF12 to open it."
	tokens := auth.NewAdmin(nil)
	opened := 0
	h := NewNewer(NewerDeps{Static: pages(), Admin: tokens, ControlToken: "control",
		OpenEditor: func() { opened++ }, Version: "0.1.0"})

	if w := serve(h, adminRequest("GET", "/", "")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "editor") {
		t.Errorf("the page: %d %s", w.Code, w.Body)
	}
	if w := serve(h, adminRequest("GET", "/s/admin/admin.js", "")); w.Code != http.StatusOK ||
		w.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("a file of the page: %d", w.Code)
	}
	login := decode[model.LoginResponse](t, serve(h,
		adminRequest("POST", "/admin/login", `{"code":"`+tokens.NewCode()+`"}`)))
	if login.Token == "" || login.Start != tokens.Start() {
		t.Fatalf("sign-in %+v", login)
	}

	signed := func(method, path, body string) *http.Request {
		req := adminRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer "+login.Token)
		return req
	}
	routes := []string{"/admin", "/admin/", "/admin/config", "/admin/devices/d_1", "/admin/none"}
	for _, route := range safeRoutes {
		routes = append(routes, route.path)
	}
	for path := range NewAdmin(newRig(t).deps).(*admin).routes {
		_, p, _ := strings.Cut(path, " ")
		routes = append(routes, p)
	}
	for _, path := range routes {
		for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
			wantError(t, serve(h, signed(method, path, "")), http.StatusConflict, model.ErrNewer, message)
		}
		got := wantError(t, serve(h, adminRequest("GET", path, "")), http.StatusUnauthorized, model.ErrAuth, msgOpenFromMenu)
		if got.Start != tokens.Start() {
			t.Errorf("%s: start %q", path, got.Start)
		}
	}
	for _, path := range []string{"/hook/v1/PermissionRequest", "/hook/v1/codex/Stop", "/icon/x.png", "/nothing"} {
		wantError(t, serve(h, signed("POST", path, "{}")), http.StatusNotFound, model.ErrNotFound, msgNotFound)
	}

	second := adminRequest("POST", "/admin/open", "")
	wantError(t, serve(h, second), http.StatusUnauthorized, model.ErrAuth, msgOpenFromMenu)
	second = adminRequest("POST", "/admin/open", "")
	second.Header.Set(ControlHeader, "control")
	wantOK(t, serve(h, second))
	if opened != 1 {
		t.Errorf("opened %d times", opened)
	}

	for name, change := range map[string]func(*http.Request){
		"another host":     func(r *http.Request) { r.Host = "evil.example:47801" },
		"another origin":   func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"another site":     func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"through a proxy":  func(r *http.Request) { r.Header.Set("X-Forwarded-For", "10.0.0.1") },
		"from the network": func(r *http.Request) { r.RemoteAddr = "192.168.0.20:1" },
	} {
		for _, path := range []string{"/", "/admin/config"} {
			req := signed("GET", path, "")
			change(req)
			if w := serve(h, req); w.Code != http.StatusForbidden {
				t.Errorf("%s, %s: %d", name, path, w.Code)
			}
		}
	}
}
