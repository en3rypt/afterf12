// Package cert makes the certificates of the own certificate mode: an authority
// and the one server certificate it signs. The authority's certificate is what a
// phone installs; the server certificate and its key are what the program serves
// with. The package reads and writes no file.
//
// The authority's private key lives in one local variable of Make and is dropped
// when Make returns, so no further certificate can be signed with it. Go cannot
// promise to wipe memory: the dropped key may stay in the memory of the process
// until that memory is used again or the process ends.
package cert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"deck/internal/brand"
)

const (
	backdate = 24 * time.Hour       // for a phone whose clock is behind
	lifetime = 800 * 24 * time.Hour // with backdate, below Apple's limit of 825 days
	bits     = 24                   // the network is always a /24

	// noHost is the only name the authority may sign for when there is no host.
	// Without any permitted name, every name would be permitted.
	noHost = "deck.invalid"

	tagLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32, so a random byte picks evenly
)

// The errors hold no key, name or address, so they can be logged.
var (
	errAddr = errors.New("an IPv4 address is needed")
	errMake = errors.New("the certificate could not be made")
	errCert = errors.New("the certificate can't be used")
)

// Made is an authority and the server certificate it signed.
type Made struct {
	Tag       string       // four characters, such as "K7QF"
	Host      string       // "macbook.local" or ""
	Network   netip.Prefix // always /24
	Ends      time.Time
	Authority []byte // DER, public
	Server    []byte // DER, public
	Key       []byte // PKCS#8 DER of the server key
}

// Make makes an authority and signs one server certificate for host, if not
// empty, and for the addresses .1 to .254 of the /24 network around addr.
func Make(host string, addr netip.Addr, now time.Time) (Made, error) {
	addr = addr.Unmap()
	if !addr.Is4() {
		return Made{}, errAddr
	}
	now = now.UTC().Truncate(time.Second) // a certificate holds whole seconds
	m := Made{
		Tag:     newTag(),
		Host:    host,
		Network: netip.PrefixFrom(addr, bits).Masked(),
		Ends:    now.Add(lifetime),
	}

	// The only place the authority's private key ever is.
	authorityKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Made{}, errMake
	}
	template := authorityTemplate(m.Tag, m.Host, m.Network, now)
	m.Authority, err = x509.CreateCertificate(rand.Reader, template, template, &authorityKey.PublicKey, authorityKey)
	if err != nil {
		return Made{}, errMake
	}
	authority, err := x509.ParseCertificate(m.Authority)
	if err != nil {
		return Made{}, errMake
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Made{}, errMake
	}
	m.Server, err = x509.CreateCertificate(rand.Reader, serverTemplate(m.Host, m.Network, now), authority, &serverKey.PublicKey, authorityKey)
	if err != nil {
		return Made{}, errMake
	}
	m.Key, err = x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil {
		return Made{}, errMake
	}
	if m.Check(now) != nil {
		return Made{}, errMake
	}
	return m, nil
}

// Check reports whether the certificates and the key parse, the key belongs to
// the server certificate and that certificate verifies against the authority.
// A certificate that has ended passes.
func (m Made) Check(now time.Time) error {
	server, _, err := m.pair()
	if err != nil {
		return err
	}
	authority, err := x509.ParseCertificate(m.Authority)
	if err != nil {
		return errCert
	}
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	// After the end, verify as of the last valid moment.
	at := now
	for _, end := range []time.Time{server.NotAfter, authority.NotAfter} {
		if at.After(end) {
			at = end
		}
	}
	if _, err := server.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: at,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		return errCert
	}
	return nil
}

// TLS returns what a server presents: the server certificate alone, as the phone
// has the authority.
func (m Made) TLS() (tls.Certificate, error) {
	server, key, err := m.pair()
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{bytes.Clone(m.Server)},
		PrivateKey:  key,
		Leaf:        server,
	}, nil
}

// Covers reports whether the server certificate is for host: its name in any
// case, or one of its addresses. host has no port and no brackets.
func (m Made) Covers(host string) bool {
	server, err := x509.ParseCertificate(m.Server)
	if err != nil {
		return false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return slices.ContainsFunc(server.IPAddresses, func(ip net.IP) bool {
			have, ok := netip.AddrFromSlice(ip)
			return ok && have == addr
		})
	}
	return slices.ContainsFunc(server.DNSNames, func(name string) bool {
		// Equal lengths keep non-ASCII letters that fold to ASCII ones out.
		return len(name) == len(host) && strings.EqualFold(name, host)
	})
}

// Fingerprint returns the SHA-256 of der as Android shows it: "AB:CD:...".
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":")
}

// pair parses the server certificate and its key and checks that they match.
func (m Made) pair() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	server, err := x509.ParseCertificate(m.Server)
	if err != nil {
		return nil, nil, errCert
	}
	parsed, err := x509.ParsePKCS8PrivateKey(m.Key)
	if err != nil {
		return nil, nil, errCert
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || !key.PublicKey.Equal(server.PublicKey) {
		return nil, nil, errCert
	}
	return server, key, nil
}

// authorityTemplate holds the fields of the authority. Its name constraints are
// for iPhone; Chrome on Android ignores them for an authority the user added.
func authorityTemplate(tag, host string, network netip.Prefix, now time.Time) *x509.Certificate {
	name, permitted := tag, noHost
	if host != "" {
		name += " " + strings.TrimSuffix(host, ".local")
		permitted = host
	}
	return &x509.Certificate{
		SignatureAlgorithm: x509.ECDSAWithSHA256,
		Subject:            pkix.Name{Organization: []string{brand.Name}, CommonName: name},
		NotBefore:          now.Add(-backdate),
		NotAfter:           now.Add(lifetime),

		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,

		PermittedDNSDomainsCritical: true, // marks all the name constraints critical
		PermittedDNSDomains:         []string{permitted},
		PermittedIPRanges: []*net.IPNet{{
			IP:   network.Addr().AsSlice(),
			Mask: net.CIDRMask(network.Bits(), 32),
		}},
	}
}

// serverTemplate holds the fields of the server certificate.
func serverTemplate(host string, network netip.Prefix, now time.Time) *x509.Certificate {
	template := &x509.Certificate{
		SignatureAlgorithm: x509.ECDSAWithSHA256,
		Subject:            pkix.Name{Organization: []string{brand.Name}},
		NotBefore:          now.Add(-backdate),
		NotAfter:           now.Add(lifetime),

		BasicConstraintsValid: true, // says "not a CA"
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if host != "" {
		template.DNSNames = []string{host}
	}
	addr := network.Addr().As4()
	for last := 1; last <= 254; last++ {
		addr[3] = byte(last)
		template.IPAddresses = append(template.IPAddresses, netip.AddrFrom4(addr).AsSlice())
	}
	return template
}

// newTag returns four random characters that tell certificates apart.
func newTag() string {
	var tag [4]byte
	rand.Read(tag[:]) // never fails: it ends the program instead
	for i, b := range tag {
		tag[i] = tagLetters[int(b)%len(tagLetters)]
	}
	return string(tag[:])
}
