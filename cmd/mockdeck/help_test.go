package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"deck/internal/model"
	"deck/internal/recent"
)

// helpMock is a mock with -help, and both its servers. The phone's takes
// requests without a signature as the mock's paired phone.
func helpMock(t *testing.T, state string, start ...func(*mock) error) (phone, admin *httptest.Server) {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(fx, webDir)
	for _, set := range append(start, withHelp(state)) {
		if err := set(m); err != nil {
			t.Fatal(err)
		}
	}
	m.reset()
	phone = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Deck-Auth", "v1 "+pairedPhone+" 0 n s")
		m.phoneHandler().ServeHTTP(w, r)
	}))
	t.Cleanup(phone.Close)
	admin = httptest.NewServer(m.adminHandler())
	t.Cleanup(admin.Close)
	return phone, admin
}

func helpView(t *testing.T, admin *httptest.Server) model.HelpView {
	t.Helper()
	var view model.HelpView
	if status := adminRequest(t, "GET", admin.URL+"/admin/help", "", &view); status != http.StatusOK {
		t.Fatalf("GET /admin/help: %d", status)
	}
	return view
}

func whats(list []recent.Arrival) []string {
	var all []string
	for _, a := range list {
		all = append(all, a.What)
	}
	return all
}

func TestHelpStates(t *testing.T) {
	for _, state := range helpStates {
		_, admin := helpMock(t, state)
		v := helpView(t, admin)
		if v.Now == 0 || v.Network != (model.HelpNetwork{OK: true, Address: "192.168.0.10"}) ||
			v.Page != (model.HelpPage{OK: true}) || len(v.Phones) != 2 || v.Phones[0].Device != pairedPhone {
			t.Errorf("%s: %+v", state, v)
			continue
		}
		first := model.HelpPhone{Device: pairedPhone, Online: true, Profile: "main"}
		var arrivals []string
		switch state {
		case "none":
			first.Profile = ""
		case "expired":
			arrivals = []string{"expired", "page"}
		case "used":
			arrivals = []string{"used", "page", "paired"}
			if v.Arrivals[0].Made != v.Arrivals[2].Made || v.Arrivals[2].Device != pairedPhone {
				t.Errorf("used: %+v", v.Arrivals)
			}
		case "fixed":
			arrivals = []string{"paired", "expired", "page"}
		case "hold":
			if len(v.Presses) != 3 || v.Presses[0].Result != recent.ResultHold || v.Presses[0].Key != "k_start" {
				t.Errorf("hold: %+v", v.Presses)
			}
		case "closed":
			first = model.HelpPhone{Device: pairedPhone, Left: v.Phones[0].Left}
			if first.Left == 0 || len(v.Asked) != 1 || v.Asked[0].Way != recent.WayComputer || v.Asked[0].Phones != 0 {
				t.Errorf("closed: %+v %+v", v.Phones[0], v.Asked)
			}
			var claude model.ClaudeStatus
			if adminRequest(t, "GET", admin.URL+"/admin/claude?scope=user", "", &claude); !claude.Installed {
				t.Error("closed: no agent")
			}
		case "unsigned":
			var push []model.PushPhone
			adminRequest(t, "GET", admin.URL+"/admin/push", "", &push)
			var config model.ConfigEnvelope
			adminRequest(t, "GET", admin.URL+"/admin/config", "", &config)
			var own model.OwnView
			adminRequest(t, "GET", admin.URL+"/admin/own", "", &own)
			if own.State != "on" || !config.Config.Settings.Push.On || len(push) != 1 || push[0].Device != pairedPhone {
				t.Errorf("unsigned: own %s, %+v", own.State, push)
			}
		case "pinned":
			first.Profile, first.Pinned = "meeting", true
		}
		if v.Phones[0] != first {
			t.Errorf("%s: phone %+v, want %+v", state, v.Phones[0], first)
		}
		if got := whats(v.Arrivals); !slices.Equal(got, arrivals) {
			t.Errorf("%s: arrivals %v, want %v", state, got, arrivals)
		}
		var listed []recent.Arrival
		adminRequest(t, "GET", admin.URL+"/admin/arrivals", "", &listed)
		if !slices.Equal(listed, []recent.Arrival(v.Arrivals)) {
			t.Errorf("%s: the two lists of arrivals differ", state)
		}
	}
}

// The check of the page follows the flags of the connection.
func TestHelpPage(t *testing.T) {
	for _, row := range []struct {
		pair  string
		want  model.HelpPage
		onNet bool
	}{
		{"nonetwork", model.HelpPage{Message: "Connect this computer to Wi-Fi first"}, false},
		{"port", model.HelpPage{Message: "Port 47800 is in use", Cause: "port"}, true},
	} {
		_, admin := helpMock(t, "none", withPhones(row.pair, "missing", "none"))
		if v := helpView(t, admin); v.Page != row.want || v.Network.OK != row.onNet {
			t.Errorf("-pair %s: %+v %+v", row.pair, v.Page, v.Network)
		}
	}
	if err := withHelp("gone")(&mock{}); err == nil {
		t.Error("an unknown value was taken")
	}
}

// What the mock's phone does is told as the program tells it.
func TestHelpFollowsThePhone(t *testing.T) {
	phone, admin := helpMock(t, "none")
	send := func(path, body string, want int) {
		t.Helper()
		if status := adminRequest(t, "POST", phone.URL+path, body, nil); status != want {
			t.Errorf("%s %s: %d, want %d", path, body, status, want)
		}
	}
	send("/api/shown", `{"rid":"1","profile":"meeting","pinned":true}`, http.StatusOK)
	send("/api/shown", `{"rid":"2","profile":"none","pinned":false}`, http.StatusBadRequest)
	send("/api/press", `{"rid":"3","keyId":"k_off_app","held":false}`, http.StatusConflict)
	send("/api/press", `{"rid":"4","keyId":"k_lock","held":false}`, http.StatusOK)
	v := helpView(t, admin)
	if got := v.Phones[0]; got.Profile != "meeting" || !got.Pinned {
		t.Errorf("phone %+v", got)
	}
	if len(v.Presses) != 2 || v.Presses[0].Result != recent.ResultOK || v.Presses[0].Key != "k_lock" ||
		v.Presses[1].Result != recent.ResultOff || v.Presses[1].Message == "" || v.Presses[1].Device != pairedPhone {
		t.Errorf("presses %+v", v.Presses)
	}
	if status := adminRequest(t, "POST", admin.URL+"/admin/log/open", "", nil); status != http.StatusOK {
		t.Errorf("log: %d", status)
	}
	// A removed phone has no line.
	adminRequest(t, "DELETE", admin.URL+"/admin/devices/"+pairedPhone, "", nil)
	if v = helpView(t, admin); len(v.Presses) != 0 || len(v.Phones) != 1 {
		t.Errorf("after removing: %+v", v)
	}
}
