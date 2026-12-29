package httpd

// Slow bodies and long session IDs, for what a code scan found (spec 97).

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// pipes is a listener whose connections are in memory, so that a server on it
// lives in a synctest bubble and its times are exact.
type pipes struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.conns:
		return c, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

func (p *pipes) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

// dial returns the client's end of a new connection.
func (p *pipes) dial() net.Conn {
	client, server := net.Pipe()
	p.conns <- server
	return client
}

// piped serves h with NewServer until the test ends. It must be called in a
// bubble.
func piped(t *testing.T, h http.HandlerFunc) *pipes {
	p := &pipes{conns: make(chan net.Conn), closed: make(chan struct{})}
	s := NewServer(h)
	go func() { _ = s.Serve(p) }()
	t.Cleanup(func() {
		_ = s.Close()
		// The clock of a bubble stops with the test: the server's short wait
		// before it closes and the clients' pauses end here.
		time.Sleep(time.Minute)
	})
	return p
}

// post is the header of a request whose body has length bytes.
func post(path string, length int) string {
	return "POST " + path + " HTTP/1.1\r\nHost: deck\r\nContent-Length: " + strconv.Itoa(length) + "\r\n\r\n"
}

func write(t *testing.T, c net.Conn, s string) {
	t.Helper()
	if _, err := io.WriteString(c, s); err != nil {
		t.Error(err)
	}
}

// answer reads one response to its end.
func answer(t *testing.T, r *bufio.Reader) int {
	t.Helper()
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

// A body has 10 s. After it, streams and held hooks aren't touched.
func TestRule112(t *testing.T) {
	const limit = 10 * time.Second

	t.Run("a byte every 3 s", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			var took time.Duration
			var failed error
			done := make(chan struct{})
			p := piped(t, func(w http.ResponseWriter, r *http.Request) {
				_, failed = io.ReadAll(r.Body)
				took = time.Since(start)
				close(done)
				w.WriteHeader(http.StatusBadRequest)
			})
			c := p.dial()
			defer c.Close()
			go func() { _, _ = io.Copy(io.Discard, c) }()
			write(t, c, post("/", 100))
			go func() {
				for {
					time.Sleep(3 * time.Second)
					if _, err := c.Write([]byte("x")); err != nil {
						return
					}
				}
			}()
			<-done
			if took != limit || !errors.Is(failed, os.ErrDeadlineExceeded) {
				t.Errorf("the read ended at %v with %v", took, failed)
			}
		})
	})

	t.Run("a body nobody reads", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p := piped(t, http.NotFound)
			c := p.dial()
			defer c.Close()
			start := time.Now()
			var answered, ended time.Duration
			var got []byte
			done := make(chan struct{})
			go func() {
				defer close(done)
				first := make([]byte, 4096)
				n, _ := c.Read(first)
				answered = time.Since(start)
				rest, _ := io.ReadAll(c)
				ended = time.Since(start)
				got = append(first[:n], rest...)
			}()
			write(t, c, post("/", 100))
			time.Sleep(limit + time.Second)
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Error("the connection is still open")
				c.Close()
				<-done
			}
			// Go's server closes half a second after it has answered, so that the
			// answer is not lost.
			if answered != limit || ended > limit+500*time.Millisecond || !strings.HasPrefix(string(got), "HTTP/1.1 404 ") {
				t.Errorf("answered at %v, ended at %v: %q", answered, ended, got)
			}
		})
	})

	// held is a handler that reads the body and then waits for as long as the
	// client stays.
	held := func(t *testing.T, header, body string, after time.Duration) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			var ended time.Duration
			var failed error
			done := make(chan struct{})
			p := piped(t, func(w http.ResponseWriter, r *http.Request) {
				_, failed = io.ReadAll(r.Body)
				_ = http.NewResponseController(w).Flush()
				<-r.Context().Done()
				ended = time.Since(start)
				close(done)
			})
			c := p.dial()
			go func() { _, _ = io.Copy(io.Discard, c) }()
			write(t, c, header)
			time.Sleep(after)
			if body != "" {
				write(t, c, body)
			}
			time.Sleep(10 * time.Minute)
			synctest.Wait()
			select {
			case <-done:
				t.Fatalf("the request ended at %v, read: %v", ended, failed)
			default:
			}
			c.Close()
			<-done
			if want := after + 10*time.Minute; ended != want || failed != nil {
				t.Errorf("ended at %v, want %v; read: %v", ended, want, failed)
			}
		})
	}
	t.Run("a held request whose body came at 9 s", func(t *testing.T) {
		held(t, post("/", 4), "body", 9*time.Second)
	})
	t.Run("a stream without a body", func(t *testing.T) {
		held(t, "GET / HTTP/1.1\r\nHost: deck\r\n\r\n", "", 0)
	})

	t.Run("three requests on one connection", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p := piped(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/deaf" {
					return
				}
				if body, err := io.ReadAll(r.Body); err != nil || string(body) != "body" {
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			c := p.dial()
			defer c.Close()
			r := bufio.NewReader(c)
			for i, path := range []string{"/", "/deaf", "/"} {
				if i > 0 {
					time.Sleep(time.Minute)
				}
				go write(t, c, post(path, 4)+"body")
				if code := answer(t, r); code != http.StatusOK {
					t.Errorf("request %d: %d", i+1, code)
				}
			}
		})
	})

	t.Run("a body that is too large", func(t *testing.T) {
		for _, status := range []int{http.StatusRequestEntityTooLarge, http.StatusBadRequest} {
			synctest.Test(t, func(t *testing.T) {
				p := piped(t, func(w http.ResponseWriter, r *http.Request) {
					if _, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10)); err != nil {
						w.WriteHeader(status)
					}
				})
				c := p.dial()
				defer c.Close()
				start := time.Now()
				go func() { _, _ = io.WriteString(c, post("/", 100)+strings.Repeat("x", 20)) }()
				if code := answer(t, bufio.NewReader(c)); code != status || time.Since(start) != 0 {
					t.Errorf("%d after %v, want %d at once", code, time.Since(start), status)
				}
			})
		}
	})
}

// The waiting hook takes no longer session ID than the broker does.
func TestFollowLongSessionID(t *testing.T) {
	p := newProgram(t)

	longest := strings.Repeat("a", 256)
	c := p.listen(longest)
	c.hangUp()
	until(t, "the wait ends with its hook", func() bool { return !p.follow.Has(longest) })

	long := longest + "a"
	c = p.waitingHook(long)
	until(t, "the hook is answered", func() bool {
		select {
		case <-c.done:
			return true
		default:
			return p.follow.Has(long)
		}
	})
	if p.follow.Has(long) {
		c.hangUp()
		t.Fatal("a session of 257 characters waits")
	}
	if text := p.text(c); text != "" {
		t.Errorf("answered with %q", text)
	}
}
