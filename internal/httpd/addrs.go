package httpd

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const addrLife = 5 * time.Second

// ErrNoNetwork means this computer has no address a phone could reach.
var ErrNoNetwork = errors.New("no network")

// Interfaces that a phone cannot reach: tunnels, bridges, AirDrop and virtual
// machines.
var hiddenInterfaces = []string{"utun", "bridge", "awdl", "llw", "vmnet", "anpi"}

type netInterface struct {
	name  string
	flags net.Flags
	addrs []net.Addr
}

// Addrs returns the private IPv4 addresses at which a phone may reach this
// computer, those of Ethernet and Wi-Fi first.
func Addrs() []netip.Addr {
	found, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var list []netInterface
	for _, i := range found {
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		list = append(list, netInterface{name: i.Name, flags: i.Flags, addrs: addrs})
	}
	return pickAddrs(list)
}

func pickAddrs(list []netInterface) []netip.Addr {
	var first, rest []netip.Addr
	for _, i := range list {
		hidden := slices.ContainsFunc(hiddenInterfaces, func(prefix string) bool {
			return strings.HasPrefix(i.name, prefix)
		})
		if hidden || i.flags&net.FlagUp == 0 || i.flags&net.FlagLoopback != 0 {
			continue
		}
		for _, a := range i.addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipNet.IP)
			if addr = addr.Unmap(); !ok || !addr.Is4() || !addr.IsPrivate() {
				continue
			}
			if strings.HasPrefix(i.name, "en") {
				first = append(first, addr)
			} else {
				rest = append(rest, addr)
			}
		}
	}
	return append(first, rest...)
}

// addrCache asks for the addresses at most every five seconds.
type addrCache struct {
	read func() []netip.Addr

	mu   sync.Mutex
	at   time.Time
	list []netip.Addr
}

func newAddrCache() *addrCache { return &addrCache{read: Addrs} }

func (c *addrCache) get() []netip.Addr {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := time.Now(); c.at.IsZero() || now.Sub(c.at) >= addrLife {
		c.list, c.at = c.read(), now
	}
	return c.list
}
