// Command deck is the program that serves the phone page and the editor.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"deck/internal/brand"
)

// The menu bar item needs the main thread, so the main goroutine stays on it.
func init() { runtime.LockOSThread() }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, a second one ends the program at once.
	context.AfterFunc(ctx, stop)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// options are the command line flags.
type options struct {
	dev, fake, noOpen, version bool
	lan                        bool
	data                       string
	port, adminPort            int // 0 = as configured
	tlsPort, setupPort         int // of the own certificate; 0 = the usual ones
	claude, claudeSettings     string
	codexHome                  string
	tailscale                  string
	git, gh                    string
	pushHost                   string // the tests' stand-in for the push services
	inputFile                  string // where the fake platform notes what would be sent
}

var errUsage = errors.New("wrong usage")

// parseFlags reads the command line. It has already written what is wrong when
// it returns an error.
func parseFlags(args []string, stderr io.Writer) (options, error) {
	var o options
	var lan string
	f := flag.NewFlagSet(brand.ID, flag.ContinueOnError)
	f.SetOutput(stderr)
	f.BoolVar(&o.dev, "dev", false, "developer mode: print the editor's address, never open a browser")
	f.StringVar(&o.data, "data", "", "data folder")
	f.StringVar(&lan, "lan", "on", "on or off: whether phones on the network can connect")
	f.BoolVar(&o.fake, "fake", false, "use a made-up system and touch nothing")
	f.BoolVar(&o.version, "version", false, "print the version")
	f.IntVar(&o.port, "port", 0, "phone port")
	f.IntVar(&o.adminPort, "admin-port", 0, "editor port")
	f.IntVar(&o.tlsPort, "tls-port", 0, "phone port with the own certificate")
	f.IntVar(&o.setupPort, "setup-port", 0, "port of the certificate's setup page")
	f.StringVar(&o.claude, "claude", "", "claude program")
	f.StringVar(&o.claudeSettings, "claude-settings", "", "Claude settings file (needs -dev)")
	f.StringVar(&o.codexHome, "codex-home", "", "Codex folder (needs -dev)")
	f.BoolVar(&o.noOpen, "no-open", false, "do not open the editor on the first run")
	f.StringVar(&o.tailscale, "tailscale", "", "tailscale program")
	f.StringVar(&o.git, "git", "", "git program")
	f.StringVar(&o.gh, "gh", "", "gh program")
	f.StringVar(&o.pushHost, "push-host", "", "stand-in for the push services, as 127.0.0.1:port (needs -fake; without it, -fake sends to nobody)")
	f.StringVar(&o.inputFile, "input-file", "", "write what would be sent to this file, one JSON object per line")
	if err := f.Parse(args); err != nil {
		return o, err
	}

	fail := func(message string) (options, error) {
		fmt.Fprintf(stderr, "%s: %s\n", brand.ID, message)
		return o, errUsage
	}
	switch {
	case f.NArg() > 0:
		return fail("unexpected argument " + f.Arg(0))
	case lan != "on" && lan != "off":
		return fail("-lan is on or off")
	case slices.ContainsFunc([]int{o.port, o.adminPort, o.tlsPort, o.setupPort},
		func(port int) bool { return port < 0 || port > 65535 }):
		return fail("a port is from 1 to 65535")
	case o.claudeSettings != "" && !o.dev:
		return fail("-claude-settings needs -dev")
	case o.codexHome != "" && !o.dev:
		return fail("-codex-home needs -dev")
	case o.pushHost != "" && !o.fake:
		return fail("-push-host needs -fake")
	case o.pushHost != "" && !loopbackPort(o.pushHost):
		return fail("-push-host is 127.0.0.1:<port>")
	case o.inputFile != "" && !o.fake:
		return fail("-input-file needs -fake")
	}
	o.lan = lan == "on"
	// A command runs in another folder, so a path must not depend on this one.
	for _, path := range []*string{&o.claude, &o.claudeSettings, &o.codexHome, &o.tailscale, &o.git, &o.gh} {
		if *path == "" {
			continue
		}
		abs, err := filepath.Abs(*path)
		if err != nil {
			return fail(err.Error())
		}
		*path = abs
	}
	return o, nil
}

// loopbackPort reports whether address is 127.0.0.1 with a port.
func loopbackPort(address string) bool {
	port, found := strings.CutPrefix(address, loopback+":")
	n, err := strconv.ParseUint(port, 10, 16)
	return found && err == nil && n > 0 && strconv.FormatUint(n, 10) == port
}

// folders returns the data folder and the cache folder. A data folder given by
// flag holds its own cache, so that such a run leaves the real one alone.
func folders(data string) (dataDir, cacheDir string, err error) {
	if data != "" {
		dataDir, err = filepath.Abs(data)
		return dataDir, filepath.Join(dataDir, "cache"), err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	dataDir = filepath.Join(config, brand.Name)
	// Installed hooks contain the absolute path to hook.hdr. Reuse an existing
	// installation in place rather than moving it or copying pairing secrets.
	if _, err := os.Lstat(dataDir); errors.Is(err, os.ErrNotExist) {
		for _, name := range []string{brand.PreviewName, brand.LegacyName} {
			legacy := filepath.Join(config, name)
			if oldInstall(legacy) {
				dataDir = legacy
				break
			}
		}
	}
	return dataDir, filepath.Join(cache, brand.Name), nil
}

// Another app with the old name may own this directory.
func oldInstall(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, name := range []string{"hook.hdr", "control.token"} {
		file, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !file.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// maxLog is the size at which the log file is cut to its newest half.
const maxLog = 2 << 20

// logFile is the log on disk. Each line also goes to a second writer. It is
// safe for concurrent use.
type logFile struct {
	also io.Writer

	mu   sync.Mutex
	f    *os.File
	size int64
}

func openLog(path string, also io.Writer) (*logFile, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	l := &logFile{also: also, f: f, size: info.Size()}
	if l.size >= maxLog {
		l.cut()
	}
	return l, nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A log that cannot be written must not stop the other copy.
	_, _ = l.also.Write(p)
	if l.size+int64(len(p)) > maxLog {
		l.cut()
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// cut keeps the newest half of the file, from the start of a line.
func (l *logFile) cut() {
	data := make([]byte, l.size/2)
	n, err := l.f.ReadAt(data, l.size-int64(len(data)))
	if err != nil && !errors.Is(err, io.EOF) {
		n = 0
	}
	data = data[:n]
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		data = data[i+1:]
	}
	if err := l.f.Truncate(0); err != nil {
		return
	}
	// The file is open for appending, so this writes at its new end.
	written, _ := l.f.Write(data)
	l.size = int64(written)
}

// Close closes the file.
func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}
