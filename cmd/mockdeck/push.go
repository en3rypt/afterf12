package main

// Notifications on a locked phone as the mock has them. Nothing is ever sent and
// no push service is contacted. The key is made in memory at run time and signs
// nothing, and no address or key of a phone is kept.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"deck/internal/brand"
	"deck/internal/model"
	"deck/internal/push"
)

// The values of -push. "refused" is on, with push services that refuse every
// message.
var pushStates = []string{"off", "on", "refused"}

const (
	pushRefusal = "Refused (403, BadJwtToken)"
	// The mock's other phone has signed up, and was last sent a message so long
	// ago.
	signedUpPhone = "d_fedcba9876543210"
	pushAge       = 12 * time.Minute

	maxPushText = 1024
	testEvery   = time.Minute
)

// pushMock is the state of the notifications. Whether they are on is the switch
// of the configuration.
type pushMock struct {
	key      string            // the public key; kept over a reset
	phones   []model.PushPhone // those that have signed up, without their names
	tested   map[string]time.Time
	switches int // counts what may change the hello of an open stream
}

// withPush sets -push.
func withPush(state string) func(*mock) error {
	return func(m *mock) error {
		if !slices.Contains(pushStates, state) {
			return fmt.Errorf("-push must be off, on or refused, not %q", state)
		}
		m.pushStart = state
		return nil
	}
}

// newPushKey returns a public key such as a phone signs up with.
func newPushKey() string {
	private, err := push.NewPrivate()
	if err != nil {
		panic(err) // the system's random source
	}
	key, err := push.NewKey(private, brand.PushSubject)
	if err != nil {
		panic(err) // a key that was just made
	}
	return key.Public()
}

// resetPush returns to the state of -push. The caller holds the lock.
func (m *mock) resetPush(now time.Time) {
	on := m.pushStart != "off"
	m.config.Config.Settings.Push.On = on
	key := m.push.key
	if key == "" {
		key = newPushKey()
	}
	m.push = pushMock{key: key, tested: map[string]time.Time{}, switches: m.push.switches + 1}
	switch m.pushStart {
	case "on":
		m.push.phones = []model.PushPhone{{Device: signedUpPhone, At: model.Ms(now.Add(-pushAge))}}
	case "refused":
		m.push.phones = []model.PushPhone{{Device: signedUpPhone, Error: pushRefusal}}
	}
}

// followPush takes in the switch of a saved configuration, as the program does:
// off forgets the registrations, and on makes a new key. The caller holds the
// lock.
func (m *mock) followPush(old model.Settings) {
	on := m.config.Config.Settings.Push.On
	if on == old.Push.On {
		return
	}
	m.push.phones = nil
	if on {
		m.push.key = newPushKey()
	}
	m.push.switches++
	m.publish(false, false) // wakes the streams, which tell the hello again
}

// encrypted reports whether a request of the phone counts as encrypted. The mock
// speaks no TLS, so it does while -private or -own says that the connection is
// on. The caller holds the lock.
func (m *mock) encrypted() bool { return m.private == "on" || m.own.state == "on" }

// helloPush is what a hello says of notifications: nothing while they are off or
// the connection is plain. The caller holds the lock.
func (m *mock) helloPush(device string) (key string, pushed bool) {
	if !m.config.Config.Settings.Push.On || !m.encrypted() {
		return "", false
	}
	return m.push.key, m.pushIndex(device) >= 0
}

// pushIndex must be called with the lock held.
func (m *mock) pushIndex(device string) int {
	return slices.IndexFunc(m.push.phones, func(p model.PushPhone) bool { return p.Device == device })
}

// dropPush forgets the registration of a phone. The caller holds the lock.
func (m *mock) dropPush(device string) {
	m.push.phones = slices.DeleteFunc(m.push.phones, func(p model.PushPhone) bool { return p.Device == device })
}

var pushOff = fail(model.ErrConflict, "Notifications are off on the computer")

// signUp is POST /api/push. It refuses what the program refuses and keeps only
// that the phone has signed up.
func (m *mock) signUp(r *http.Request, req model.PushRequest) reply {
	sub := push.Subscription{Endpoint: req.Endpoint, P256dh: req.P256dh, Auth: req.Auth}
	// The program's own check of an address and of the two keys; it sends nothing.
	bad := max(len(sub.Endpoint), len(sub.P256dh), len(sub.Auth)) > maxPushText ||
		push.NewSender(push.SenderOptions{}).Check(sub) != nil
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case !m.encrypted():
		return fail(model.ErrForbidden, "Needs an encrypted connection")
	case !m.config.Config.Settings.Push.On:
		return pushOff
	case bad:
		return fail(model.ErrInvalid, "The request isn't valid")
	}
	// A new registration has not been sent anything yet.
	m.dropPush(deviceOf(r))
	m.push.phones = append(m.push.phones, model.PushPhone{Device: deviceOf(r)})
	return done
}

// signOff is POST /api/push/off.
func (m *mock) signOff(r *http.Request, _ model.UnpairRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropPush(deviceOf(r))
	return done
}

// phoneTest is POST /api/push/test.
func (m *mock) phoneTest(r *http.Request, _ model.UnpairRequest) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.testPush(deviceOf(r))
}

// editorTest is POST /admin/push/test.
func (m *mock) editorTest(_ *http.Request, req struct {
	Device string `json:"device"`
}) reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.testPush(req.Device)
}

// testPush answers a request for a test message as the program does, and notes at
// once what would come of it. The caller holds the lock.
func (m *mock) testPush(device string) reply {
	i := m.pushIndex(device)
	switch {
	case !m.config.Config.Settings.Push.On:
		return pushOff
	case i < 0:
		return fail(model.ErrNotFound, "No such phone")
	}
	now := time.Now()
	if last, ok := m.push.tested[device]; ok && now.Sub(last) < testEvery {
		return fail(model.ErrConflict, "Wait a minute before the next test")
	}
	m.push.tested[device] = now
	if m.pushStart == "refused" {
		m.push.phones[i].Error = pushRefusal
	} else {
		m.push.phones[i].At, m.push.phones[i].Error = model.Ms(now), ""
	}
	return done
}

// listPush is GET /admin/push.
func (m *mock) listPush(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	phones := model.List[model.PushPhone]{}
	for _, p := range m.push.phones {
		if i := m.findDevice(p.Device); i >= 0 {
			p.Name = m.devices[i].Name
			phones = append(phones, p)
		}
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, phones)
}

// serviceWorker is GET /sw.js: only over an encrypted connection and while
// notifications are on.
func (m *mock) serviceWorker(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	key, _ := m.helloPush("")
	m.mu.Unlock()
	if key == "" {
		write(w, fail(model.ErrNotFound, "Not found"))
		return
	}
	serveFile(w, r, filepath.Join(m.web, "extra", "sw.js"))
}
