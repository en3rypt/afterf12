package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/internal/brand"
	"deck/internal/httpd"
)

func TestParseFlags(t *testing.T) {
	o, err := parseFlags(nil, io.Discard)
	if err != nil || !o.lan || o.dev || o.fake || o.port != 0 || o.adminPort != 0 {
		t.Errorf("defaults: %+v, %v", o, err)
	}
	o, err = parseFlags([]string{"-dev", "-lan=off", "-claude-settings", "x.json", "-claude", "bin/claude"}, io.Discard)
	if err != nil || o.lan || !o.dev || !filepath.IsAbs(o.claudeSettings) || !filepath.IsAbs(o.claude) {
		t.Errorf("paths: %+v, %v", o, err)
	}
	for _, args := range [][]string{
		{"-lan=maybe"}, {"-port", "70000"}, {"-admin-port", "-1"}, {"extra"}, {"-unknown"},
		{"-claude-settings", "x.json"},
	} {
		if _, err := parseFlags(args, io.Discard); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}

	out := &syncBuffer{}
	if code := run(t.Context(), []string{"-version"}, out, io.Discard); code != 0 || out.String() != brand.Name+" "+brand.Version+"\n" {
		t.Errorf("-version: %d %q", code, out.String())
	}
}

func TestFolders(t *testing.T) {
	home := ownHome(t)
	data, cache, err := folders("")
	if err != nil || !strings.HasPrefix(data, home) || !strings.HasPrefix(cache, home) || data == cache {
		t.Errorf("default folders: %q %q %v", data, cache, err)
	}
	if filepath.Base(data) != "AfterF12" || filepath.Base(cache) != "AfterF12" {
		t.Errorf("unexpected application folders: %q %q", data, cache)
	}
	dir := t.TempDir()
	data, cache, err = folders(dir)
	if err != nil || data != dir || cache != filepath.Join(dir, "cache") {
		t.Errorf("with -data: %q %q %v", data, cache, err)
	}
}

func TestPathResolve(t *testing.T) {
	for out, want := range map[string]string{
		"\n__P__/usr/bin:/bin":                          "/usr/bin:/bin",
		"motd\n\n__P__/opt/bin:/bin\nbye\n":             "/opt/bin:/bin",
		"\n__P__/old\n\n__P__/a dir/bin:/bin\r\n":       "/a dir/bin:/bin",
		"__P__ typed by a startup file\n\n__P__/bin:/x": "/bin:/x",
	} {
		if got, ok := parsePath(out); !ok || got != want {
			t.Errorf("parsePath(%q) = %q, %v", out, got, ok)
		}
	}
	for _, out := range []string{"", "/usr/bin", "__P__/usr/bin", "\n__P__", "\n__P__\n/bin"} {
		if got, ok := parsePath(out); ok {
			t.Errorf("parsePath(%q) = %q", out, got)
		}
	}

	logDuration(t)
	log := slog.New(slog.DiscardHandler)
	shell := func(body string) string {
		path := filepath.Join(t.TempDir(), "shell")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	resolve := func(sh string, limit time.Duration) string {
		return resolvePath(t.Context(), sh, filepath.Join(t.TempDir(), "path"), limit, log)
	}
	// It is asked with -lic and the command of the specification.
	echo := shell(`[ "$1" = -lic ] && PATH=/from/shell && eval "$2"`)
	if got := resolve(echo, time.Minute); got != "/from/shell" {
		t.Errorf("asked: %q", got)
	}
	if got := resolve(shell(`printf '\n__P__/kept'; exit 1`), time.Minute); got != "/kept" {
		t.Errorf("a shell that fails afterwards: %q", got)
	}
	// Only the hanging shell is meant to run into its limit.
	for name, c := range map[string]struct {
		body  string
		limit time.Duration
	}{
		"failing": {"exit 1", time.Minute},
		"silent":  {"true", time.Minute},
		"hanging": {"sleep 60", 200 * time.Millisecond},
	} {
		before := time.Now()
		if got := resolve(shell(c.body), c.limit); got != fallbackPath {
			t.Errorf("%s: %q", name, got)
		}
		if d := time.Since(before); d > 30*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
	if got := resolve("", time.Minute); got != os.Getenv("PATH") {
		t.Errorf("without a shell: %q", got)
	}

	// The real shell, with startup files of the test's own in place of the
	// user's.
	if loginShell == "" {
		return
	}
	home := ownHome(t)
	t.Setenv("ZDOTDIR", home)
	rc := "print from a startup file\nexport PATH=/from/zshrc:/usr/bin:/bin\n"
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolve(loginShell, time.Minute); got != "/from/zshrc:/usr/bin:/bin" {
		t.Errorf("zsh: %q", got)
	}
}

// fakePorts records which addresses are asked for and only ever listens on this
// computer, so that no test opens a port to the network.
type fakePorts struct {
	hosts  []string
	refuse map[string]error
}

func (f *fakePorts) listen(host string, port int) (net.Listener, error) {
	f.hosts = append(f.hosts, host)
	if err := f.refuse[host]; err != nil {
		return nil, err
	}
	return listen(loopback, port)
}

func testPhonePort(t *testing.T, lan bool, addrs []netip.Addr) (*phonePort, *fakePorts, *[]int) {
	t.Helper()
	ports := &fakePorts{refuse: map[string]error{}}
	var blocked []int
	p := &phonePort{
		server:  httpd.NewServer(http.NotFoundHandler()),
		lan:     lan,
		port:    freePort(t),
		addrs:   func() []netip.Addr { return addrs },
		listen:  ports.listen,
		blocked: func(port int, _ error) { blocked = append(blocked, port) },
		log:     slog.New(slog.DiscardHandler),
	}
	t.Cleanup(func() { p.server.Close() })
	return p, ports, &blocked
}

// A port that another program has is told apart, in the words of the menu.
func TestPortCause(t *testing.T) {
	addrs := []netip.Addr{netip.MustParseAddr("192.168.0.10")}
	p, ports, _ := testPhonePort(t, true, addrs)
	p.start(false)
	a := &app{phone: p}
	ports.refuse[allAddresses] = fmt.Errorf("listen: %w", syscall.EADDRINUSE)
	_, err := a.phoneURL()
	var taken *httpd.PortError
	if !errors.As(err, &taken) || !errors.Is(err, syscall.EADDRINUSE) ||
		taken.Message != "Port "+strconv.Itoa(p.port)+" is in use" {
		t.Errorf("a taken port: %#v", err)
	}
	// Anything else that keeps it closed is not called that.
	ports.refuse[allAddresses] = errors.New("made to fail")
	if _, err := a.phoneURL(); err == nil || errors.As(err, &taken) {
		t.Errorf("another error: %#v", err)
	}
	delete(ports.refuse, allAddresses)
	if _, err := a.phoneURL(); err != nil {
		t.Errorf("a free port: %v", err)
	}
}

func TestPhoneURL(t *testing.T) {
	addrs := []netip.Addr{netip.MustParseAddr("192.168.0.10"), netip.MustParseAddr("10.0.0.2")}
	answers := func(p *phonePort) bool {
		resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(p.port) + "/")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	}

	t.Run("lan off", func(t *testing.T) {
		p, ports, _ := testPhonePort(t, false, addrs)
		p.start(false)
		got, err := p.url()
		if err != nil || got != "http://127.0.0.1:"+strconv.Itoa(p.port) {
			t.Errorf("url: %q, %v", got, err)
		}
		if !slices.Equal(ports.hosts, []string{loopback}) || !answers(p) {
			t.Errorf("listened on %v", ports.hosts)
		}
	})

	t.Run("rebinds once", func(t *testing.T) {
		p, ports, _ := testPhonePort(t, true, addrs)
		p.start(false)
		if !slices.Equal(ports.hosts, []string{loopback}) {
			t.Fatalf("at start: %v", ports.hosts)
		}
		for range 2 {
			got, err := p.url()
			if err != nil || got != "http://192.168.0.10:"+strconv.Itoa(p.port) {
				t.Errorf("url: %q, %v", got, err)
			}
		}
		if !slices.Equal(ports.hosts, []string{loopback, allAddresses}) || !answers(p) {
			t.Errorf("listened on %v", ports.hosts)
		}
	})

	t.Run("open from the start", func(t *testing.T) {
		p, ports, _ := testPhonePort(t, true, addrs)
		p.start(true)
		if _, err := p.url(); err != nil || !slices.Equal(ports.hosts, []string{allAddresses}) {
			t.Errorf("listened on %v, %v", ports.hosts, err)
		}
	})

	t.Run("no network", func(t *testing.T) {
		p, ports, _ := testPhonePort(t, true, nil)
		p.start(false)
		if _, err := p.url(); !errors.Is(err, httpd.ErrNoNetwork) {
			t.Errorf("error: %v", err)
		}
		if !slices.Equal(ports.hosts, []string{loopback}) {
			t.Errorf("listened on %v", ports.hosts)
		}
	})

	t.Run("refused", func(t *testing.T) {
		p, ports, blocked := testPhonePort(t, true, addrs)
		p.start(false)
		taken := errors.New("taken")
		ports.refuse[allAddresses] = taken
		if _, err := p.url(); !errors.Is(err, taken) {
			t.Errorf("error: %v", err)
		}
		// The port stays open on this computer, and the menu is told.
		if !answers(p) || !slices.Equal(*blocked, []int{0, p.port}) {
			t.Errorf("after the failure: blocked %v", *blocked)
		}
		delete(ports.refuse, allAddresses)
		if _, err := p.url(); err != nil || (*blocked)[len(*blocked)-1] != 0 {
			t.Errorf("the next try: %v, blocked %v", err, *blocked)
		}
	})
}

func TestLogCut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "afterf12.log")
	also := &syncBuffer{}
	l, err := openLog(path, also)
	if err != nil {
		t.Fatal(err)
	}
	line := func(n int) string { return strconv.Itoa(n) + " " + strings.Repeat("x", 1000) + "\n" }
	const lines = 5000
	for n := range lines {
		if _, err := l.Write([]byte(line(n))); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxLog || len(data) < maxLog/2-len(line(0)) {
		t.Errorf("%d bytes", len(data))
	}
	first, _, _ := strings.Cut(string(data), " ")
	if _, err := strconv.Atoi(first); err != nil || !strings.HasSuffix(string(data), line(lines-1)) {
		t.Errorf("the file starts with %q and must end with the newest line", first)
	}
	if !strings.HasSuffix(also.String(), line(lines-1)) || !strings.HasPrefix(also.String(), line(0)) {
		t.Error("the second writer did not get every line")
	}

	// A file that grew too large while it was closed is cut when opened.
	if err := os.WriteFile(path, []byte(strings.Repeat(line(1), 3000)), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err = openLog(path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if info, err := os.Stat(path); err != nil || info.Size() > maxLog {
		t.Errorf("not cut at open")
	}
}
