// Command mockdeck serves web/ from disk and replays the fixtures, so that the
// pages can be built without the real program. Run it from the project root.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	phoneAddr := flag.String("phone", "127.0.0.1:47900", "address of the phone page")
	adminAddr := flag.String("admin", "127.0.0.1:47901", "address of the editor")
	webDir := flag.String("web", "web", "folder with the pages")
	dataDir := flag.String("data", "internal/model/testdata", "folder with the fixtures")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *phoneAddr, *adminAddr, *webDir, *dataDir); err != nil {
		slog.Error("Mock server failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, phoneAddr, adminAddr, webDir, dataDir string) error {
	fx, err := loadFixtures(dataDir)
	if err != nil {
		return err
	}
	m := newMock(fx, webDir)

	phone, err := net.Listen("tcp", phoneAddr)
	if err != nil {
		return err
	}
	defer phone.Close()
	admin, err := net.Listen("tcp", adminAddr)
	if err != nil {
		return err
	}
	defer admin.Close()

	fmt.Printf("Phone:  http://%s/#p=p_mock.AAECAwQFBgcICQoLDA0ODw\n", phone.Addr())
	fmt.Printf("Admin:  http://%s/#c=mock\n", admin.Addr())
	fmt.Printf("Vectors: http://%s/vectors.html\n", admin.Addr())

	failed := make(chan error, 2)
	serve := func(l net.Listener, h http.Handler) *http.Server {
		s := &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 5 * time.Second,
			// Ending ctx ends the open streams.
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
		go func() { failed <- s.Serve(l) }()
		return s
	}
	servers := []*http.Server{serve(phone, m.phoneHandler()), serve(admin, m.adminHandler())}
	go m.readTriggers(os.Stdin)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	deadline, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, s := range servers {
		if err := s.Shutdown(deadline); err != nil {
			return err
		}
	}
	return nil
}

// readTriggers runs the trigger typed on each line.
func (m *mock) readTriggers(r io.Reader) {
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		text := strings.TrimSpace(lines.Text())
		if text != "" && !m.trigger(text) {
			slog.Warn("Unknown trigger", "input", text)
		}
	}
}
