//go:build e2e

package e2e

// The stand-in for the user's Tailscale, in two parts: a script that the program
// runs in place of the tailscale command, given with -tailscale, and an HTTPS
// proxy in the test that passes a phone's requests on as `tailscale serve` does.
// No real Tailscale runs, nothing listens on the private port, and the
// certificate is made for each proxy and trusted by its own client only.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	// tailName is the name the stand-in gives this computer. It is never looked
	// up: the only client that uses it is the proxy's, which dials the proxy.
	tailName = "deck-e2e.tail0000.ts.net"
	// privateHost has the program's private port, which nothing listens on.
	privateHost = tailName + ":47802"
	privateURL  = "https://" + privateHost

	// What the proxy adds about the phone, all made up.
	tailPeer  = "100.64.0.7"
	tailLogin = "tester@example.invalid"
	tailUser  = "Tess Tester"
)

// tailscaleScript answers the four commands of section 29.2 and keeps the rules
// in a file. While there is a file "slow", setting the rule does not return for
// a minute after the rule is written.
const tailscaleScript = `{ for a in "$@"; do printf '[%s]' "$a"; done; echo; } >> "$dir/calls"
case "$*" in
'status --json --peers=false') exec /bin/cat "$dir/status" ;;
'serve status --json') exec /bin/cat "$dir/rules" ;;
'serve --bg --https=47802 http://127.0.0.1:'*)
	printf '{"TCP":{"47802":{"HTTPS":true}},"Web":{"%s":{"Handlers":{"/":{"Proxy":"%s"}}}}}' "$host" "$4" > "$dir/rules"
	# exec leaves no process behind when the program cuts the command off.
	if [ -e "$dir/slow" ]; then exec /bin/sleep 60; fi ;;
'serve --https=47802 off') echo '{}' > "$dir/rules" ;;
*) exit 2 ;;
esac
`

// The calls as the script records them, one argument to a pair of brackets.
const (
	callStatus = "[status][--json][--peers=false]"
	callRules  = "[serve][status][--json]"
	callOff    = "[serve][--https=47802][off]"
)

func callOn(port int) string {
	return "[serve][--bg][--https=47802][http://127.0.0.1:" + strconv.Itoa(port) + "]"
}

// allowedCall is every command the program may run, and nothing else.
var allowedCall = regexp.MustCompile(`^(` +
	`\[status\]\[--json\]\[--peers=false\]|` +
	`\[serve\]\[status\]\[--json\]|` +
	`\[serve\]\[--bg\]\[--https=47802\]\[http://127\.0\.0\.1:[0-9]+\]|` +
	`\[serve\]\[--https=47802\]\[off\])$`)

// tailscale is the script of one test and what it keeps.
type tailscale struct{ dir, bin string }

// newTailscale is a Tailscale that is running, issues certificates and has no
// rules. When the test ends, every command it was given is checked. It must be
// made before the program is started, so that the check comes after its end.
func newTailscale(t *testing.T) *tailscale {
	t.Helper()
	dir := t.TempDir()
	ts := &tailscale{dir: dir, bin: filepath.Join(dir, "tailscale")}
	script := "#!/bin/sh\ndir='" + dir + "'\nhost='" + privateHost + "'\n" + tailscaleScript
	if err := os.WriteFile(ts.bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ts.setRunning(t, true)
	ts.write(t, "rules", "{}")

	// The first run of a new file can take several seconds on a guarded computer,
	// and the program limits how long a command may take.
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	started := time.Now()
	if out, err := exec.CommandContext(ctx, ts.bin, "status", "--json", "--peers=false").CombinedOutput(); err != nil {
		t.Fatalf("first run of the stand-in after %v: %v\n%s", time.Since(started), err, out)
	}
	if err := os.Remove(filepath.Join(dir, "calls")); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, call := range ts.calls(t) {
			if !allowedCall.MatchString(call) {
				t.Errorf("command outside the table: %s", call)
			}
		}
		if t.Failed() {
			t.Logf("commands given to the stand-in:\n%s", strings.Join(ts.calls(t), "\n"))
			t.Logf("its rules: %s", ts.read(t, "rules"))
		}
	})
	return ts
}

// write replaces one of the script's files, in one step.
func (ts *tailscale) write(t *testing.T, name, text string) {
	t.Helper()
	file := filepath.Join(ts.dir, name)
	if err := os.WriteFile(file+".new", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file+".new", file); err != nil {
		t.Fatal(err)
	}
}

// read returns one of the script's files, or "" if there is none.
func (ts *tailscale) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ts.dir, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// setRunning makes Tailscale connected, or not.
func (ts *tailscale) setRunning(t *testing.T, running bool) {
	t.Helper()
	state := "Stopped"
	if running {
		state = "Running"
	}
	ts.write(t, "status", fmt.Sprintf(`{"BackendState":%q,"Self":{"DNSName":"%s."},"CertDomains":[%q]}`, state, tailName, tailName))
}

func (ts *tailscale) calls(t *testing.T) []string {
	t.Helper()
	text := ts.read(t, "calls")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// startProxy starts an HTTPS proxy on a loopback port that passes everything to
// port on this computer, and returns the only client that can use it: it dials
// the proxy for the private name, refuses every other address and trusts the
// proxy's certificate. Both end with the test.
//
// As Tailscale's does, the proxy keeps the Host, drops what the client says
// about proxies, and adds the X-Forwarded and identity headers.
func startProxy(t *testing.T, port int) *http.Client {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: tailName},
		DNSNames:              []string{tailName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var said syncBuffer
	errorLog := log.New(&said, "", 0)
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	backend := &http.Transport{Proxy: nil}
	server := &http.Server{
		Handler: &httputil.ReverseProxy{
			Transport: backend,
			ErrorLog:  errorLog,
			// The inbound Forwarded and X-Forwarded headers are already gone here.
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(target)
				r.Out.Host = r.In.Host
				r.Out.Header.Set("X-Forwarded-Host", r.In.Host)
				r.Out.Header.Set("X-Forwarded-Proto", "https")
				r.Out.Header.Set("X-Forwarded-For", tailPeer)
				r.Out.Header.Set("Tailscale-User-Login", tailLogin)
				r.Out.Header.Set("Tailscale-User-Name", tailUser)
				r.Out.Header.Set("Tailscale-User-Profile-Pic", "")
				r.Out.Header.Set("Tailscale-Headers-Info", "https://tailscale.com/s/serve-headers")
			},
		},
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
		ReadHeaderTimeout: patience,
		ErrorLog:          errorLog,
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = server.ServeTLS(listener, "", "") // ends when the server is closed
	}()

	roots := x509.NewCertPool()
	roots.AddCert(cert)
	var dialer net.Dialer
	transport := &http.Transport{
		Proxy:             nil,
		ForceAttemptHTTP2: true, // as a browser does with Tailscale
		TLSClientConfig:   &tls.Config{RootCAs: roots},
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != privateHost {
				return nil, fmt.Errorf("the private client may not reach %s", addr)
			}
			return dialer.DialContext(ctx, "tcp4", listener.Addr().String())
		},
	}
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		_ = server.Close()
		<-served
		backend.CloseIdleConnections()
		if t.Failed() {
			t.Logf("the proxy said:\n%s", said.String())
		}
	})
	return &http.Client{Transport: transport}
}
