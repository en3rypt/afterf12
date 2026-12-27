package main

// Notifications on a locked phone, spec 74.5 and 78.5: the program's side of
// internal/push. No address, key or text of a message is ever logged.

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"time"

	"deck/internal/model"
	"deck/internal/push"
)

// testEvery is the least time between two test messages to a phone.
const testEvery = time.Minute

// notifier is what the program sends notifications with. It is httpd's Push.
type notifier struct {
	sender  *push.Sender
	watcher *push.Watcher
	changed func()

	mu     sync.Mutex
	tested map[string]time.Time // device → when a test was last asked for
}

// newNotifier connects the watcher and the sender with the store and the hub,
// which must be there. It sends nothing until the watcher runs.
func (a *app) newNotifier() *notifier {
	options := push.SenderOptions{Key: a.store.PushKey, Client: a.pushClient}
	switch {
	case a.opts.pushHost != "":
		// The flag's receiver is then the only address that may be contacted.
		options.Allowed = onlyPushHost(a.opts.pushHost)
	case a.opts.fake && a.pushClient == nil:
		// A program for tests contacts no push service, whatever a test signs up.
		options.Allowed = func(*url.URL) bool { return false }
	}
	sender := push.NewSender(options)
	return &notifier{
		sender: sender,
		watcher: push.New(push.Options{
			Phones: a.store.PushPhones,
			Online: a.hub.Online,
			// The poller is made after this and used once the watcher runs.
			Refresh: func(ctx context.Context) { a.poller.read(ctx) },
			Send:    sender.Send,
			Gone:    a.pushGone,
			Log:     a.log,
		}),
		changed: a.pushChanged,
		tested:  map[string]time.Time{},
	}
}

// onlyPushHost allows one stand-in for a push service, over plain HTTP.
func onlyPushHost(host string) func(*url.URL) bool {
	return func(u *url.URL) bool {
		return u.Scheme == "http" && u.Opaque == "" && u.User == nil && u.Host == host
	}
}

func (n *notifier) Check(sub push.Subscription) error { return n.sender.Check(sub) }

func (n *notifier) Changed() { n.changed() }

func (n *notifier) Test(device string, after time.Duration) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if last, ok := n.tested[device]; ok && now.Sub(last) < testEvery {
		return false
	}
	n.tested[device] = now
	n.watcher.Test(device, after)
	return true
}

func (n *notifier) Status(device string) (at int64, problem string) {
	return n.watcher.Status(device)
}

// signedUp reports whether a phone is to be told while it is locked: the switch
// is on and there is a registration. The store keeps none while it is off.
func (a *app) signedUp() bool { return len(a.store.PushPhones()) > 0 }

// pushGone drops a registration that its push service no longer knows.
func (a *app) pushGone(device string, sub push.Subscription) {
	if err := a.store.DeletePushSubscription(device, sub); err != nil {
		a.log.Error("notification registration not removed", "err", err)
		return
	}
	a.pushChanged()
}

// pushChanged follows a change of the registrations or of the switch.
func (a *app) pushChanged() {
	a.notify.watcher.Look()
	a.poller.refresh()
	a.keepForPush()
}

// keepForPush keeps the program responsive while someone is signed up and a
// session is not idle. macOS may otherwise delay a message by minutes while no
// phone is connected. The Mac may still go to sleep.
func (a *app) keepForPush() {
	a.keepAwake(func() {
		a.notifying = a.signedUp() && slices.ContainsFunc(a.table.View(),
			func(s model.Session) bool { return s.Status != model.StIdle })
	})
}
