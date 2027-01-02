package httpd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/internal/brand"
	"deck/internal/hub"
	"deck/internal/model"
)

const (
	heartbeat  = 15 * time.Second
	writeLimit = 10 * time.Second // for each write of a stream
)

// frame is one event of a stream.
func frame(event string, data []byte) []byte {
	return []byte("event: " + event + "\ndata: " + string(data) + "\n\n")
}

// events keeps a phone's live stream open. secret says that it is encrypted.
func (p *phone) events(w http.ResponseWriter, r *http.Request, device string, secret bool) {
	// The phone holds its key, also if no stream can be given to it now.
	p.claims.claim(device)
	sub, err := p.d.Hub.Subscribe(device)
	if err != nil {
		if code, message := explain(p.log, err); errors.Is(err, hub.ErrFull) {
			writeRefused(w, code, message, model.CauseFull)
		} else {
			writeError(w, code, message)
		}
		return
	}
	defer sub.Close()

	// The phone may have been removed after its signature was checked and
	// before the stream was there to be closed.
	devices := p.d.Store.Devices()
	i := slices.IndexFunc(devices, func(d model.Device) bool { return d.ID == device })
	if i < 0 {
		writeError(w, model.ErrAuth, msgNotPaired)
		return
	}
	p.d.Store.Touch(device, time.Now())
	defer func() { p.d.Store.Touch(device, time.Now()) }()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")

	control := http.NewResponseController(w)
	// The last write of the response is made after this function returns.
	defer func() { _ = control.SetWriteDeadline(time.Time{}) }()
	send := func(data []byte) bool {
		// A writer that has no deadlines answers ErrNotSupported.
		_ = control.SetWriteDeadline(time.Now().Add(writeLimit))
		if _, err := w.Write(data); err != nil {
			return false
		}
		return control.Flush() == nil
	}

	var key string // the Push of the latest hello
	greet := func(d model.Device) bool {
		hello := p.hello(d, secret)
		hello.Ends = p.d.endsSoon(r)
		key = hello.Push
		data, err := json.Marshal(hello)
		return err == nil && send(frame(model.EvHello, data))
	}
	// Taken before the hello and the first list are sent, so that no save is
	// missed.
	saved := p.saves.next()
	if !greet(devices[i]) {
		return
	}
	var list []byte                      // the hub's latest list of requests
	var reasons model.List[model.Reason] // those that were sent with it
	var allowed model.List[model.AllowedRule]
	mayApprove := func() bool { return model.Allows(p.d.Store.May(device), model.MayApprove) }
	// sendList sends list: with what only a phone that may answer requests is
	// told, if it may now, else empty. The rights are read each time.
	sendList := func() bool {
		var data []byte
		var err error
		if mayApprove() {
			reasons, allowed = p.reasons(), p.d.Broker.Allowed()
			data, err = withMore(list, model.Approvals{Reasons: reasons, Last: p.d.Broker.Last(device), Allowed: allowed})
		} else {
			data, err = withoutItems(list)
		}
		if err != nil {
			p.log.Error("approvals not sent", "err", err)
			return false
		}
		return send(frame(model.EvApprovals, data))
	}
	beat := time.Now().Add(heartbeat)
	for {
		if saved.Err() != nil {
			saved = p.saves.next()
			// The switch of the notifications changes what the hello says, so it
			// is told anew.
			if key != p.pushKey(secret) {
				devices := p.d.Store.Devices()
				i := slices.IndexFunc(devices, func(d model.Device) bool { return d.ID == device })
				if i < 0 || !greet(devices[i]) {
					return
				}
			}
			// Changed reasons send the list again.
			if list != nil && mayApprove() && !slices.Equal(reasons, p.reasons()) && !sendList() {
				return
			}
		}
		// A session that ends takes its rules with it, though no request may
		// change.
		if len(allowed) > 0 && gone(allowed, p.d.Broker.Allowed()) && mayApprove() && !sendList() {
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), beat)
		stop := context.AfterFunc(saved, cancel) // a save ends the waiting
		event, data, err := sub.Next(ctx)
		stop()
		cancel()
		switch {
		case err == nil && event == model.EvApprovals:
			list = data
			if !sendList() {
				return
			}
		case err == nil && event == model.EvWidgets:
			// What the scripts print goes only to a phone that may run macros
			// now. The right is read each time, as for requests.
			if !model.Allows(p.d.Store.May(device), model.MayMacros) {
				if data, err = withoutWidgets(data); err != nil {
					p.log.Error("widgets not sent", "err", err)
					return
				}
			}
			if !send(frame(event, data)) {
				return
			}
		case err == nil:
			if !send(frame(event, data)) {
				return
			}
		case errors.Is(err, context.Canceled) && r.Context().Err() == nil:
			// The configuration was saved.
		case errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil:
			if !send([]byte(": hb\n\n")) {
				return
			}
			beat = time.Now().Add(heartbeat)
		default:
			return // the phone left or was removed
		}
	}
}

// withoutItems is an approvals event with the same revision and no requests.
func withoutItems(data []byte) ([]byte, error) {
	var head struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, err
	}
	return json.Marshal(model.Approvals{Rev: head.Rev})
}

// withoutWidgets is a widgets event with the same revision and no items.
func withoutWidgets(data []byte) ([]byte, error) {
	var head struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, err
	}
	return json.Marshal(model.Widgets{Rev: head.Rev, Items: map[string]model.WidgetView{}})
}

// gone reports whether a rule that was sent is no longer allowed.
func gone(sent, now []model.AllowedRule) bool {
	return slices.ContainsFunc(sent, func(r model.AllowedRule) bool { return !slices.Contains(now, r) })
}

// withMore is an approvals event with the reasons, the last request and the
// allowed rules of more added. The requests stay byte for byte.
func withMore(data []byte, more model.Approvals) ([]byte, error) {
	if len(more.Reasons) == 0 && more.Last == nil && len(more.Allowed) == 0 {
		return data, nil
	}
	var list struct {
		Rev     int                           `json:"rev"`
		Items   json.RawMessage               `json:"items"`
		Reasons model.List[model.Reason]      `json:"reasons,omitempty"`
		Last    *model.LastRequest            `json:"last,omitempty"`
		Allowed model.List[model.AllowedRule] `json:"allowed,omitempty"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	list.Reasons, list.Last, list.Allowed = more.Reasons, more.Last, more.Allowed
	return json.Marshal(list)
}

// reasons are the stored reasons for a denial.
func (p *phone) reasons() model.List[model.Reason] {
	config, _ := p.d.Store.Config()
	return config.Reasons
}

// saves tells the open streams that the configuration was saved. It is safe for
// concurrent use.
type saves struct {
	mu   sync.Mutex
	ctx  context.Context // done at the next save; nil until somebody asks
	done context.CancelFunc
}

// next returns a context that ends at the next save.
func (s *saves) next() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil {
		s.ctx, s.done = context.WithCancel(context.Background())
	}
	return s.ctx
}

// saved ends what next has returned.
func (s *saves) saved() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		s.done()
		s.ctx, s.done = nil, nil
	}
}

func (p *phone) hello(device model.Device, secret bool) model.Hello {
	host := strings.TrimSuffix(p.d.Platform.Hostname(), ".local")
	if host == "" {
		host = "your computer"
	}
	config, _ := p.d.Store.Config()
	key := p.pushKey(secret)
	// Typing needs an encrypted connection, so elsewhere the phone lacks the right.
	may := p.d.Store.May(device.ID)
	if !secret {
		may = without(may, model.MayType)
	}
	return model.Hello{
		Inst:      p.d.Store.Inst(),
		Name:      brand.Name,
		Host:      host,
		OS:        p.d.Platform.OS(),
		Version:   brand.Version,
		Now:       model.Ms(time.Now()),
		Start:     p.start,
		Device:    model.HelloDevice{ID: device.ID, Name: device.Name, May: may},
		KeepAwake: config.Settings.KeepAwake,
		Push:      key,
		Pushed:    key != "" && p.d.signedUp(device.ID),
		Page:      p.page,
	}
}
