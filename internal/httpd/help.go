package httpd

// What the editor's help guide is told: whether the page for phones answers, and
// what is remembered of phones and agents. None of it is logged or written.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"deck/internal/actions"
	"deck/internal/claudecli"
	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/recent"
)

const (
	// helpEvery is how often an answer of the help guide is made anew.
	helpEvery = time.Second
	// pageLimit is how long the page for phones has to answer.
	pageLimit = 2 * time.Second
	// openLimit is how long opening the folder of the log may take.
	openLimit = 5 * time.Second
	maxPing   = 4 << 10
)

// The values of HelpPage.Cause.
const (
	pagePort   = "port"
	pageClosed = "closed"
)

// Why the page for phones did not answer, as the editor shows it.
const (
	msgNoWiFi   = "Connect this computer to Wi-Fi first"
	msgClosed   = "The page opens when a code is shown"
	msgNoAnswer = "The page didn't answer"
	msgOtherOne = "Something else answered"
	msgBadCert  = "The certificate wasn't accepted"
)

// prune forgets the lines of phones that are not paired any more, however they
// were removed.
func (a *admin) prune() {
	a.d.Recent.Keep(func(device string) bool {
		_, paired := a.d.Store.DeviceKey(device)
		return paired
	})
}

// forgetHelp drops the answer that would be given again.
func (a *admin) forgetHelp() {
	a.helpMu.Lock()
	defer a.helpMu.Unlock()
	a.helpBody = nil
}

// getHelp answers at most once a second anew; a second question within that time
// gets the same answer.
func (a *admin) getHelp(w http.ResponseWriter, r *http.Request) {
	status, body := a.helpAnswer(context.WithoutCancel(r.Context()))
	writeBody(w, status, body)
}

func (a *admin) helpAnswer(ctx context.Context) (int, []byte) {
	a.helpMu.Lock()
	defer a.helpMu.Unlock()
	// A clock that was set back does not keep the old answer.
	if since := a.now().Sub(a.helpAt); a.helpBody != nil && since >= 0 && since < helpEvery {
		return http.StatusOK, a.helpBody
	}
	status, body := encodeReply(a.log, a.help(ctx), nil)
	if status == http.StatusOK {
		a.helpBody, a.helpAt = body, a.now()
	}
	return status, body
}

// help makes the checks and collects what is remembered.
func (a *admin) help(ctx context.Context) model.HelpView {
	a.prune()
	view := model.HelpView{Page: a.tryPage(ctx)}
	if addrs := a.hosts.addrs.get(); len(addrs) > 0 {
		view.Network = model.HelpNetwork{OK: true, Address: addrs[0].String()}
	}
	view.Arrivals = a.d.Recent.Arrivals()
	view.Presses = a.d.Recent.Presses()
	view.Asked = a.d.Recent.Requests()
	for _, d := range a.d.Store.Devices() {
		shown, left := a.d.Recent.Phone(d.ID)
		phone := model.HelpPhone{Device: d.ID, Online: a.d.Hub.Online(d.ID)}
		// Only a phone that is connected shows something now.
		if phone.Online {
			phone.Profile, phone.Pinned = shown.Profile, shown.Pinned
		} else {
			phone.Left = left
		}
		view.Phones = append(view.Phones, phone)
	}
	view.Now = model.Ms(a.now())
	return view
}

// tryPage asks for the page for phones at the address a phone would use, as
// GET /ping, and takes only this program's own answer.
func (a *admin) tryPage(ctx context.Context) model.HelpPage {
	if a.d.PhoneAt == nil {
		return model.HelpPage{}
	}
	url, err := a.d.PhoneAt()
	var taken *PortError
	switch {
	case errors.Is(err, ErrNoNetwork):
		return model.HelpPage{Message: msgNoWiFi}
	case errors.As(err, &taken):
		return model.HelpPage{Message: taken.Message, Cause: pagePort}
	case errors.Is(err, ErrNotOpen):
		return model.HelpPage{Message: msgClosed, Cause: pageClosed}
	case err != nil: // the connection's own state says why
		return model.HelpPage{}
	}
	// The private name has a certificate that this computer checks as any other.
	// With the own certificate it is the stored one that is checked against.
	var roots *x509.CertPool
	if a.d.privateHost() == "" && a.d.ownCurrent() != "" {
		roots = x509.NewCertPool()
		stored, _, _ := a.d.Store.Certificate()
		if authority, err := x509.ParseCertificate(stored.Authority); err == nil {
			roots.AddCert(authority)
		} // with nothing to check against, no certificate is accepted
	}
	message := askPage(ctx, url, a.d.Store.Inst(), roots)
	return model.HelpPage{OK: message == "", Message: message}
}

// askPage returns "" if the program inst answers GET /ping under base, else why
// not. A nil roots means those of this computer. No proxy is used and no
// redirect is followed. The error is not kept: it would name the address.
func askPage(ctx context.Context, base, inst string, roots *x509.CertPool) string {
	ctx, cancel := context.WithTimeout(ctx, pageLimit)
	defer cancel()
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/ping", nil)
	if err != nil {
		return msgNoAnswer
	}
	resp, err := client.Do(req)
	var unverified *tls.CertificateVerificationError
	switch {
	case errors.As(err, &unverified):
		return msgBadCert
	case err != nil:
		return msgNoAnswer
	}
	defer resp.Body.Close()
	var ping model.PingResponse
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, maxPing)).Decode(&ping) != nil ||
		ping.Inst != inst {
		return msgOtherOne
	}
	return ""
}

// openLog shows the folder of the log.
func (a *admin) openLog(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), openLimit)
	defer cancel()
	if err := a.d.Platform.OpenPath(ctx, a.d.Store.LogDir(), ""); err != nil {
		a.log.Error("log folder not opened", "err", err)
		writeError(w, model.ErrFailed, "The log couldn't be opened")
		return
	}
	writeJSON(w, http.StatusOK, done)
}

// pressTexts are the texts that the record of a press may hold: the program's
// own, fixed ones. Any other, such as one that names an app or that another
// program wrote, is left out.
var pressTexts = []string{
	actions.ErrForbidden.Message, actions.ErrOff.Message, msgNotEncrypted,
	"This key no longer exists", "This key isn't finished", "Hold to run", "This key is handled on the phone",
	"This macro no longer exists", "Shortcut failed", "No project chosen", "Enter the prompt",
	"Unknown way to start Claude",
	"App not found", "File not found", "No volume control", "No microphone", "Not available here", "Didn't work",
	platform.ErrInputNotAllowed.Error(), platform.ErrInputPassword.Error(), platform.ErrInputLocked.Error(),
	platform.ErrInputHeld.Error(), platform.ErrInputStopped.Error(), platform.ErrInputNoKey.Error(),
	platform.ErrInputBusy.Error(), platform.ErrInputFailed.Error(),
	claudecli.ErrNotFound.Error(), claudecli.ErrUntrusted.Error(), claudecli.ErrPrompt.Error(),
	macro.ErrTooMany.Error(),
}

// pressed is the record of a press that was answered with answer or err.
func pressed(device string, req model.PressRequest, answer model.ActionResponse, err error) recent.Press {
	press := recent.Press{Device: device, Held: req.Held, Result: recent.ResultOK}
	// What a phone sends in place of an ID is not kept.
	if model.ValidID(req.KeyID) {
		press.Key = req.KeyID
	}
	if err == nil {
		if answer.Status != done.Status { // started, or busy: it runs
			press.Result = recent.ResultRunning
		}
		press.RunID = answer.RunID
		return press
	}
	code, message := model.ErrFailed, ""
	var shown *actions.Error
	var own *apiError
	switch {
	case errors.As(err, &own):
		code, message = own.code, own.message
	case errors.As(err, &shown):
		code, message = shown.Code, shown.Message
	}
	switch {
	case message == msgNotEncrypted:
		press.Result = recent.ResultPlain
	case errors.Is(err, actions.ErrOff):
		press.Result = recent.ResultOff
	case code == model.ErrConflict: // the other refusal of this kind
		press.Result = recent.ResultDraft
	case code == model.ErrForbidden:
		press.Result = recent.ResultDenied
	case code == model.ErrNotFound:
		press.Result = recent.ResultNotFound
	default: // hold, invalid, failed
		press.Result = code
	}
	if slices.Contains(pressTexts, message) {
		press.Message = message
	}
	return press
}
