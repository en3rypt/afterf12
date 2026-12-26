package httpd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"deck/internal/brand"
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

// events keeps a phone's live stream open.
func (p *phone) events(w http.ResponseWriter, r *http.Request, device string) {
	sub, err := p.d.Hub.Subscribe(device)
	if err != nil {
		status, body := encodeReply(p.log, nil, err)
		writeBody(w, status, body)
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

	hello, err := json.Marshal(p.hello(devices[i]))
	if err != nil || !send(frame(model.EvHello, hello)) {
		return
	}
	beat := time.Now().Add(heartbeat)
	for {
		ctx, cancel := context.WithDeadline(r.Context(), beat)
		event, data, err := sub.Next(ctx)
		cancel()
		switch {
		case err == nil:
			// Read again each time: the text of requests is only for a phone
			// that may answer them now.
			if event == model.EvApprovals && !model.Allows(p.d.Store.May(device), model.MayApprove) {
				if data, err = withoutItems(data); err != nil {
					p.log.Error("approvals not emptied", "err", err)
					return
				}
			}
			if !send(frame(event, data)) {
				return
			}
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

func (p *phone) hello(device model.Device) model.Hello {
	host := strings.TrimSuffix(p.d.Platform.Hostname(), ".local")
	if host == "" {
		host = "your computer"
	}
	config, _ := p.d.Store.Config()
	return model.Hello{
		Inst:      p.d.Store.Inst(),
		Name:      brand.Name,
		Host:      host,
		OS:        p.d.Platform.OS(),
		Version:   brand.Version,
		Now:       model.Ms(time.Now()),
		Device:    model.HelloDevice{ID: device.ID, Name: device.Name, May: p.d.Store.May(device.ID)},
		KeepAwake: config.Settings.KeepAwake,
	}
}
