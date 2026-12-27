package httpd

// Notifications on a locked phone, spec 74.5, 78.5 and 86.3: signing a phone up,
// the test message, the worker and what the editor is told. The key and the
// registrations are in the store, and the program sends. No address, key or text
// of a message is ever logged or answered.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"deck/internal/model"
	"deck/internal/push"
	"deck/internal/store"
)

// Push is what the servers need of the sending of notifications.
type Push interface {
	// Check reports whether a registration can be signed up.
	Check(sub push.Subscription) error
	// Changed follows each registration that was made or removed.
	Changed()
	// Test sends the test message to a phone that has signed up, after the given
	// time. It reports false, and sends nothing, if one was asked for that phone
	// within the last minute.
	Test(device string, after time.Duration) bool
	// Status returns when a message to the phone was last accepted, in ms, 0 for
	// never, and why the last one was not, "" for no problem.
	Status(device string) (at int64, problem string)
}

const (
	workerPath = "/sw.js"
	// workerFile is the same file as the pages' folders serve it. The worker is
	// served at the root too, since it may only care for addresses below its own.
	workerFile = "/s/extra/sw.js"

	maxPushText   = 1024            // characters of each text of a registration
	phoneTestWait = 5 * time.Second // so that the phone can be locked

	msgPushOff  = "Notifications are off on the computer"
	msgTestWait = "Wait a minute before the next test"
)

var (
	errPushOff  = &apiError{model.ErrConflict, msgPushOff}
	errTestWait = &apiError{model.ErrConflict, msgTestWait}
)

// pushOn reports whether notifications are on and can be sent.
func (d Deps) pushOn() bool { return d.Push != nil && d.Store.PushKey() != nil }

// signedUp reports whether the phone has a registration.
func (d Deps) signedUp(device string) bool {
	return slices.ContainsFunc(d.Store.PushPhones(), func(p push.Phone) bool { return p.Device == device })
}

// pushChanged follows a registration that was made or removed.
func (d Deps) pushChanged() {
	if d.Push != nil {
		d.Push.Changed()
	}
}

// testPush asks for the test message to the phone. The phone's and the editor's
// port share the limit.
func (d Deps) testPush(device string, after time.Duration) error {
	switch {
	case !d.pushOn():
		return errPushOff
	case !d.signedUp(device):
		return errNoPhone
	case !d.Push.Test(device, after):
		return errTestWait
	}
	return nil
}

// pushKey is the key a phone signs up with: "" while notifications are off and
// over a connection that is not encrypted, as secret says.
func (p *phone) pushKey(secret bool) string {
	if !secret {
		return ""
	}
	if key := p.d.Store.PushKey(); key != nil {
		return key.Public()
	}
	return ""
}

// signUp is POST /api/push: it keeps the registration of the calling phone, in
// place of an earlier one. Any paired phone may, since nothing of the work is
// told, but only over an encrypted connection.
func (p *phone) signUp(secret bool) func(context.Context, caller, model.PushRequest) (any, error) {
	return func(_ context.Context, by caller, req model.PushRequest) (any, error) {
		switch {
		case !secret:
			return nil, &apiError{model.ErrForbidden, msgNotEncrypted}
		case !p.d.pushOn():
			return nil, errPushOff
		}
		sub := push.Subscription{Endpoint: req.Endpoint, P256dh: req.P256dh, Auth: req.Auth}
		if max(len(sub.Endpoint), len(sub.P256dh), len(sub.Auth)) > maxPushText || p.d.Push.Check(sub) != nil {
			return nil, errBadRequest
		}
		found, err := p.d.Store.PutPushPhone(push.Phone{Device: by.device, Subscription: sub, Done: req.Done})
		switch {
		case errors.Is(err, store.ErrPushOff):
			return nil, errPushOff
		case err != nil:
			return nil, err
		case !found: // removed while it asked
			return nil, &apiError{model.ErrAuth, msgNotPaired}
		}
		p.d.pushChanged()
		p.log.Info("phone signed up for notifications", "device", by.device)
		return done, nil
	}
}

// signOff is POST /api/push/off.
func (p *phone) signOff(_ context.Context, by caller, _ model.UnpairRequest) (any, error) {
	if err := p.d.Store.DeletePushPhone(by.device); err != nil {
		return nil, err
	}
	p.d.pushChanged()
	return done, nil
}

// testMessage is POST /api/push/test.
func (p *phone) testMessage(_ context.Context, by caller, _ model.UnpairRequest) (any, error) {
	if err := p.d.testPush(by.device, phoneTestWait); err != nil {
		return nil, err
	}
	return done, nil
}

// worker is GET /sw.js: only over an encrypted connection and while
// notifications are on.
func (p *phone) worker(w http.ResponseWriter, r *http.Request, secret bool) {
	file := p.files[workerFile]
	if file == nil || p.pushKey(secret) == "" || !(static{workerPath: file}).serve(w, r) {
		writeError(w, model.ErrNotFound, msgNotFound)
	}
}

// listPush is GET /admin/push: the phones that have signed up.
func (a *admin) listPush(w http.ResponseWriter, _ *http.Request) {
	phones := model.List[model.PushPhone]{}
	for _, registered := range a.d.Store.PushPhones() {
		device, ok := a.device(registered.Device)
		if !ok {
			continue
		}
		view := model.PushPhone{Device: device.ID, Name: device.Name}
		if a.d.Push != nil {
			view.At, view.Error = a.d.Push.Status(device.ID)
		}
		phones = append(phones, view)
	}
	writeJSON(w, http.StatusOK, phones)
}

// pushTestRequest is the body of POST /admin/push/test.
type pushTestRequest struct {
	Device string `json:"device"`
}

func (a *admin) testPush(w http.ResponseWriter, r *http.Request) {
	var req pushTestRequest
	if !a.read(w, r, &req) {
		return
	}
	a.answer(w, done, a.d.testPush(req.Device, 0))
}
