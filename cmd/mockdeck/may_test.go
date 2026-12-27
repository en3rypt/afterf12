package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/model"
)

func TestParseMay(t *testing.T) {
	for value, want := range map[string]model.List[string]{
		"full": model.FullControl(), "view": {}, "keys": {"keys"}, "approve,keys": {"approve", "keys"},
	} {
		if got, err := parseMay(value); err != nil || got == nil || !slices.Equal(got, want) {
			t.Errorf("-may %q: %v, %v", value, got, err)
		}
	}
	for _, value := range []string{"", "all", "keys,keys", "keys,", "view,keys"} {
		if _, err := parseMay(value); err == nil {
			t.Errorf("-may %q was taken", value)
		}
	}
	err := run(context.Background(), "127.0.0.1:0", "127.0.0.1:0", webDir, dataDir, "ok", "missing", "off", "all", "off")
	if err == nil || !strings.Contains(err.Error(), "-may must be") {
		t.Errorf("run = %v", err)
	}
}

// mayServers serves both ports of a mock whose phone has the rights.
func mayServers(t *testing.T, may model.List[string]) (m *mock, phone, admin *httptest.Server) {
	t.Helper()
	fx, err := loadFixtures(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	m = newMock(fx, webDir)
	m.mayStart = may
	m.reset()
	phone = httptest.NewServer(m.phoneHandler())
	t.Cleanup(phone.Close)
	admin = httptest.NewServer(m.adminHandler())
	t.Cleanup(admin.Close)
	return m, phone, admin
}

func adminRequest(t *testing.T, method, url, body string, into any) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer mock")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if into != nil {
		if err := model.DecodeStrict(resp.Body, into); err != nil {
			t.Fatalf("%s %s %s: %v", method, url, body, err)
		}
	}
	return resp.StatusCode
}

// stream opens the phone's events and reads hello and approvals. It returns
// what is left of the stream.
func stream(t *testing.T, url string) (model.Hello, model.Approvals, *bufio.Scanner) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	resp := request(t, ctx, "GET", url+"/api/events", "")
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	var hello model.Hello
	var approvals model.Approvals
	event := ""
	for lines.Scan() {
		if name, found := strings.CutPrefix(lines.Text(), "event: "); found {
			event = name
		}
		data, found := strings.CutPrefix(lines.Text(), "data: ")
		if !found {
			continue
		}
		var err error
		switch event {
		case model.EvHello:
			err = json.Unmarshal([]byte(data), &hello)
		case model.EvApprovals:
			if !strings.Contains(data, `"items":[`) {
				t.Errorf("approvals without a list: %s", data)
			}
			err = json.Unmarshal([]byte(data), &approvals)
		}
		if err != nil {
			t.Fatal(err)
		}
		if event == model.EvApprovals {
			return hello, approvals, lines
		}
	}
	t.Fatalf("the stream ended: %v", lines.Err())
	return hello, approvals, lines
}

func TestMayOnThePhonePort(t *testing.T) {
	requests := []struct{ need, method, path, body string }{
		{"keys", "POST", "/api/press", `{"rid":"r","keyId":"k_lock","held":true}`},
		{"keys", "POST", "/api/slide", `{"rid":"r","keyId":"k_slider","value":40}`},
		{"keys", "POST", "/api/session", `{"rid":"r","sessionId":"s_0","op":"jump"}`},
		{"sessions", "POST", "/api/session", `{"rid":"r","sessionId":"s_0","op":"stop","held":true}`},
		{"sessions", "POST", "/api/session", `{"rid":"r","sessionId":"s_0","op":"prompt","promptId":"p"}`},
		{"sessions", "POST", "/api/session", `{"rid":"r","sessionId":"s_0","op":"ack"}`},
		{"approve", "POST", "/api/approval", `{"rid":"r","id":"a_none","decision":"deny"}`},
		{"macros", "POST", "/api/run/cancel", `{"rid":"r","runId":"r_none"}`},
		{"macros", "GET", "/api/run?id=r_none", ""},
	}
	for _, may := range []model.List[string]{{}, {"keys"}, {"macros"}, {"approve"}, {"sessions"}, model.FullControl()} {
		t.Run(strings.Join(may, "+"), func(t *testing.T) {
			t.Parallel()
			m, phone, _ := mayServers(t, may)
			check := func(need, method, path, body string) {
				t.Helper()
				resp := request(t, context.Background(), method, phone.URL+path, body)
				answer, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				refused := resp.StatusCode == http.StatusForbidden
				if refused == slices.Contains(may, need) {
					t.Errorf("%s %s %s: %d %s", method, path, body, resp.StatusCode, answer)
				}
				want := `{"error":"forbidden","message":"Not allowed on this phone"}`
				if refused && strings.TrimSpace(string(answer)) != want {
					t.Errorf("%s %s: %s", method, path, answer)
				}
			}
			for _, r := range requests {
				check(r.need, r.method, r.path, r.body)
			}
			// Every kind of key that the Mac acts on, by the need the layout names.
			seen := map[string]bool{}
			for id, key := range m.keys {
				if key.Need == "" || seen[key.Kind] {
					continue
				}
				seen[key.Kind] = true
				check(key.Need, "POST", "/api/press", `{"rid":"r","keyId":"`+id+`","held":true}`)
			}
			// An unknown key is not found, whatever the rights.
			unknown := request(t, context.Background(), "POST", phone.URL+"/api/press", `{"rid":"r","keyId":"k_none"}`)
			if unknown.StatusCode != http.StatusNotFound {
				t.Errorf("unknown key: %d", unknown.StatusCode)
			}

			m.trigger("1")
			hello, approvals, _ := stream(t, phone.URL)
			if hello.Device.May == nil || !slices.Equal(hello.Device.May, may) {
				t.Errorf("hello: %v", hello.Device.May)
			}
			if got := len(approvals.Items) > 0; got != slices.Contains(may, model.MayApprove) {
				t.Errorf("approvals: %d items", len(approvals.Items))
			}
		})
	}
}

func TestMayChanges(t *testing.T) {
	m, phone, admin := mayServers(t, model.FullControl())
	device := admin.URL + "/admin/devices/" + pairedPhone
	_, _, lines := stream(t, phone.URL)
	ended := func() {
		t.Helper()
		for lines.Scan() {
		}
		if err := lines.Err(); err != nil {
			t.Fatalf("the stream did not end: %v", err)
		}
	}

	for _, body := range []string{``, `{}`, `{"name":"a","may":[]}`, `{"may":null}`, `{"may":["write"]}`,
		`{"may":["keys","keys"]}`, `{"name":""}`, `{"may":[],"other":1}`} {
		if status := adminRequest(t, "PATCH", device, body, nil); status != http.StatusBadRequest {
			t.Errorf("PATCH %s: %d", body, status)
		}
	}
	if status := adminRequest(t, "PATCH", admin.URL+"/admin/devices/d_none", `{"may":[]}`, nil); status != 404 {
		t.Errorf("unknown phone: %d", status)
	}

	list := func() (devices []model.DeviceView) {
		t.Helper()
		adminRequest(t, "GET", admin.URL+"/admin/devices", "", &devices)
		return devices
	}
	if status := adminRequest(t, "PATCH", device, `{"may":["keys"]}`, nil); status != http.StatusOK {
		t.Fatalf("PATCH: %d", status)
	}
	ended()
	if got := list(); !slices.Equal(got[0].May, []string{"keys"}) || got[0].Name != "iPhone" {
		t.Errorf("list: %+v", got)
	}
	var hello model.Hello
	hello, _, lines = stream(t, phone.URL)
	if !slices.Equal(hello.Device.May, []string{"keys"}) {
		t.Errorf("hello: %v", hello.Device.May)
	}
	// A rename leaves the rights and the stream alone.
	if status := adminRequest(t, "PATCH", device, `{"name":"Work"}`, nil); status != http.StatusOK {
		t.Fatalf("rename: %d", status)
	}
	if got := list(); got[0].Name != "Work" || !slices.Equal(got[0].May, []string{"keys"}) {
		t.Errorf("list: %+v", got)
	}
	m.mu.Lock()
	open := len(m.subscribers)
	m.mu.Unlock()
	if open == 0 {
		t.Error("the rename ended the stream")
	}
	// The reset returns to -may and ends the stream of a phone whose rights go back.
	m.trigger("0")
	ended()
	if got := list(); !slices.Equal(got[0].May, model.FullControl()) {
		t.Errorf("after the reset: %+v", got)
	}
}

func TestMayOfAnOffer(t *testing.T) {
	m, _, admin := mayServers(t, model.FullControl())
	for _, body := range []string{`{}`, `{"may":null}`, `{"may":["write"]}`, `{"may":`, `{"may":[],"x":1}`, `[]`} {
		if status := adminRequest(t, "POST", admin.URL+"/admin/pair", body, nil); status != http.StatusBadRequest {
			t.Errorf("POST %s: %d", body, status)
		}
	}
	for body, want := range map[string]model.List[string]{
		``: model.FullControl(), `{"may":[]}`: {}, `{"may":["keys","approve"]}`: {"keys", "approve"},
	} {
		var offer model.PairOffer
		if status := adminRequest(t, "POST", admin.URL+"/admin/pair", body, &offer); status != http.StatusOK {
			t.Fatalf("POST %s: %d", body, status)
		}
		m.mu.Lock()
		m.offers[offer.PairID].created = time.Now().Add(-pairAfter)
		m.mu.Unlock()
		var status model.PairStatus
		adminRequest(t, "GET", admin.URL+"/admin/pair?id="+offer.PairID, "", &status)
		if status.Device == nil || status.Device.May == nil || !slices.Equal(status.Device.May, want) {
			t.Errorf("POST %s: %+v", body, status.Device)
		}
	}
}

// A code that the editor takes back pairs no phone. One that the phone was
// quicker to use stays paired.
func TestEndOfAnOffer(t *testing.T) {
	m, _, admin := mayServers(t, model.FullControl())
	newOffer := func() string {
		t.Helper()
		var offer model.PairOffer
		if status := adminRequest(t, "POST", admin.URL+"/admin/pair", "", &offer); status != http.StatusOK {
			t.Fatalf("POST: %d", status)
		}
		return offer.PairID
	}
	answer := func(method, id string) (status model.PairStatus) {
		t.Helper()
		if code := adminRequest(t, method, admin.URL+"/admin/pair?id="+id, "", &status); code != http.StatusOK {
			t.Fatalf("%s: %d", method, code)
		}
		return status
	}
	// age makes the offer old enough for the mock's phone to use it.
	age := func(id string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.offers[id].created = time.Now().Add(-pairAfter)
	}
	phones := func() int {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.devices)
	}
	before := phones()

	ended := newOffer()
	if got := answer("DELETE", ended); got.Status != "expired" || got.Device != nil {
		t.Errorf("DELETE: %+v", got)
	}
	age(ended)
	if got := answer("GET", ended); got.Status != "expired" || got.Device != nil || phones() != before {
		t.Errorf("after the end: %+v, %d phones", got, phones())
	}

	quicker := newOffer()
	age(quicker)
	got := answer("DELETE", quicker)
	if got.Status != "paired" || got.Device == nil || phones() != before+1 {
		t.Fatalf("DELETE after the phone: %+v, %d phones", got, phones())
	}
	if again := answer("DELETE", quicker); again.Status != "paired" || again.Device == nil ||
		again.Device.ID != got.Device.ID || phones() != before+1 {
		t.Errorf("DELETE of a used code: %+v, %d phones", again, phones())
	}

	if status := adminRequest(t, "DELETE", admin.URL+"/admin/pair?id=p_none", "", nil); status != http.StatusNotFound {
		t.Errorf("unknown code: %d", status)
	}
}
