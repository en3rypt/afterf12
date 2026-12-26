package tailnet

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// serveConfig is what is used of `serve status --json`. Foreground holds the
// rules of commands still running in a terminal, and Services those of tailnet
// services, which have their own addresses.
type serveConfig struct {
	TCP         map[string]*tcpHandler
	Web         map[string]*webServer
	AllowFunnel map[string]bool
	Foreground  map[string]*serveConfig
	Services    map[string]*serveConfig
}

type tcpHandler struct {
	HTTPS, HTTP              bool
	TCPForward, TerminateTLS string
}

type webServer struct {
	Handlers map[string]*httpHandler
}

type httpHandler struct {
	Path, Proxy, Text, Redirect string
}

// rule says what is on Port, where ours is for name and phonePort.
func (s *serveConfig) rule(name string, phonePort int) Rule {
	port := strconv.Itoa(Port)
	if !s.uses(port) {
		return RuleNone
	}
	key := net.JoinHostPort(name, port)

	tcp := s.TCP[port]
	if tcp == nil || *tcp != (tcpHandler{HTTPS: true}) {
		return RuleOther
	}
	web := s.Web[key]
	if web == nil || len(web.Handlers) != 1 {
		return RuleOther
	}
	root := web.Handlers["/"]
	if root == nil || *root != (httpHandler{Proxy: target(phonePort)}) {
		return RuleOther
	}
	if s.AllowFunnel[key] {
		return RuleOther
	}
	// Anything more on the port, under another name or in a terminal.
	for host := range s.Web {
		if host != key && onPort(host, port) {
			return RuleOther
		}
	}
	for host, allowed := range s.AllowFunnel {
		if allowed && onPort(host, port) {
			return RuleOther
		}
	}
	for _, f := range s.Foreground {
		if f != nil && f.uses(port) {
			return RuleOther
		}
	}
	return RuleOurs
}

// uses reports whether anything is set up on this port of the machine.
func (s *serveConfig) uses(port string) bool {
	if _, ok := s.TCP[port]; ok {
		return true
	}
	for host := range s.Web {
		if onPort(host, port) {
			return true
		}
	}
	for host, allowed := range s.AllowFunnel {
		if allowed && onPort(host, port) {
			return true
		}
	}
	for _, f := range s.Foreground {
		if f != nil && f.uses(port) {
			return true
		}
	}
	return false
}

// onPort reports whether a "host:port" key is for port.
func onPort(hostPort, port string) bool {
	return strings.HasSuffix(hostPort, ":"+port)
}

// reaches reports whether any Proxy or TCPForward leads to this local port.
func (s *serveConfig) reaches(port int) bool {
	for _, tcp := range s.TCP {
		if tcp != nil && isLocalTarget(tcp.TCPForward, port) {
			return true
		}
	}
	for _, web := range s.Web {
		if web == nil {
			continue
		}
		for _, h := range web.Handlers {
			if h != nil && isLocalTarget(h.Proxy, port) {
				return true
			}
		}
	}
	for _, nested := range []map[string]*serveConfig{s.Foreground, s.Services} {
		for _, config := range nested {
			if config != nil && config.reaches(port) {
				return true
			}
		}
	}
	return false
}

// isLocalTarget reports whether target, which is a URL, "host:port" or a bare
// port, is this port on this machine.
func isLocalTarget(target string, port int) bool {
	if target == strconv.Itoa(port) {
		return true
	}
	if !strings.Contains(target, "://") {
		target = "tcp://" + target
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(u.Port()); err != nil || n != port {
		return false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsUnspecified()
}
