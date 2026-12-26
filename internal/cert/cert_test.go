package cert

// Certificates and keys are made while the tests run and stay in memory. No
// failure message may print one.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/internal/brand"
)

const day = 24 * time.Hour

var (
	testNow  = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	testAddr = netip.MustParseAddr("192.168.1.37")
)

func makeFor(t *testing.T, host string, addr netip.Addr) Made {
	t.Helper()
	m, err := Make(host, addr, testNow)
	if err != nil {
		t.Fatalf("Make(%q, %v): %v", host, addr, err)
	}
	return m
}

func parse(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return c
}

func verify(leaf, authority *x509.Certificate, name string) error {
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: name, CurrentTime: testNow})
	return err
}

func equal[T any](t *testing.T, field string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", field, got, want)
	}
}

// extensions lists the extensions of c as "id" or "id critical", sorted.
func extensions(c *x509.Certificate) []string {
	var out []string
	for _, e := range c.Extensions {
		s := e.Id.String()
		if e.Critical {
			s += " critical"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// attributes lists the attributes of a subject as "id=value".
func attributes(name pkix.Name) []string {
	var out []string
	for _, a := range name.Names {
		s, _ := a.Value.(string)
		out = append(out, a.Type.String()+"="+s)
	}
	return out
}

func addresses(ips []net.IP) []string {
	var out []string
	for _, ip := range ips {
		out = append(out, ip.String())
	}
	return out
}

// TestMake reads back every field of the table in section 32.1.
func TestMake(t *testing.T) {
	const (
		keyUsage         = "2.5.29.15 critical"
		extKeyUsage      = "2.5.29.37"
		basic            = "2.5.29.19 critical"
		subjectKeyID     = "2.5.29.14"
		authorityKeyID   = "2.5.29.35"
		altNames         = "2.5.29.17"
		nameConstraints  = "2.5.29.30 critical"
		organisationAttr = "2.5.4.10="
		commonNameAttr   = "2.5.4.3="
	)
	var wantAddresses []string
	for i := 1; i <= 254; i++ {
		wantAddresses = append(wantAddresses, netip.AddrFrom4([4]byte{192, 168, 1, byte(i)}).String())
	}

	for _, tc := range []struct {
		title, host, cn, permitted string
		dns                        []string
	}{
		{"host", "macbook.local", "macbook", "macbook.local", []string{"macbook.local"}},
		{"no host", "", "", "deck.invalid", nil},
	} {
		t.Run(tc.title, func(t *testing.T) {
			m := makeFor(t, tc.host, testAddr)

			if !regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}$`).MatchString(m.Tag) {
				t.Errorf("Tag = %q", m.Tag)
			}
			equal(t, "Host", m.Host, tc.host)
			equal(t, "Network", m.Network, netip.MustParsePrefix("192.168.1.0/24"))
			equal(t, "Ends", m.Ends, testNow.Add(800*day))

			a, s := parse(t, m.Authority), parse(t, m.Server)
			cn := m.Tag
			if tc.cn != "" {
				cn += " " + tc.cn
			}

			for name, c := range map[string]*x509.Certificate{"authority": a, "server": s} {
				equal(t, name+" key algorithm", c.PublicKeyAlgorithm, x509.ECDSA)
				if pub, ok := c.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
					t.Errorf("%s key is not ECDSA P-256", name)
				}
				equal(t, name+" signature", c.SignatureAlgorithm, x509.ECDSAWithSHA256)
				if c.SerialNumber.Sign() <= 0 || c.SerialNumber.BitLen() < 64 {
					t.Errorf("%s serial is not random: %d bits", name, c.SerialNumber.BitLen())
				}
				equal(t, name+" NotBefore", c.NotBefore, testNow.Add(-day))
				equal(t, name+" NotAfter", c.NotAfter, testNow.Add(800*day))
				equal(t, name+" basic constraints present", c.BasicConstraintsValid, true)
				equal(t, name+" email names", len(c.EmailAddresses), 0)
				equal(t, name+" URI names", len(c.URIs), 0)
				equal(t, name+" unknown extended key usage", len(c.UnknownExtKeyUsage), 0)
			}
			if a.SerialNumber.Cmp(s.SerialNumber) == 0 {
				t.Error("both certificates have the same serial")
			}

			equal(t, "authority subject", attributes(a.Subject), []string{organisationAttr + brand.Name, commonNameAttr + cn})
			equal(t, "authority issuer", attributes(a.Issuer), attributes(a.Subject))
			equal(t, "authority CA", a.IsCA, true)
			equal(t, "authority MaxPathLen", a.MaxPathLen, 0)
			equal(t, "authority MaxPathLenZero", a.MaxPathLenZero, true)
			equal(t, "authority key usage", a.KeyUsage, x509.KeyUsageCertSign)
			equal(t, "authority extended key usage", len(a.ExtKeyUsage), 0)
			equal(t, "authority DNS names", len(a.DNSNames), 0)
			equal(t, "authority addresses", len(a.IPAddresses), 0)
			equal(t, "permitted DNS", a.PermittedDNSDomains, []string{tc.permitted})
			if len(a.PermittedIPRanges) != 1 || a.PermittedIPRanges[0].String() != "192.168.1.0/24" {
				t.Errorf("permitted IP ranges = %v", a.PermittedIPRanges)
			}
			equal(t, "excluded constraints", len(a.ExcludedDNSDomains)+len(a.ExcludedIPRanges)+
				len(a.ExcludedEmailAddresses)+len(a.ExcludedURIDomains), 0)
			equal(t, "other permitted constraints", len(a.PermittedEmailAddresses)+len(a.PermittedURIDomains), 0)
			// The subject key id is added by Go to every authority.
			wantA := []string{subjectKeyID, keyUsage, basic, nameConstraints}
			slices.Sort(wantA)
			equal(t, "authority extensions", extensions(a), wantA)

			equal(t, "server subject", attributes(s.Subject), []string{organisationAttr + brand.Name})
			equal(t, "server issuer", attributes(s.Issuer), attributes(a.Subject))
			equal(t, "server CA", s.IsCA, false)
			equal(t, "server key usage", s.KeyUsage, x509.KeyUsageDigitalSignature)
			equal(t, "server extended key usage", s.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
			equal(t, "server DNS names", s.DNSNames, tc.dns)
			equal(t, "server addresses", addresses(s.IPAddresses), wantAddresses)
			equal(t, "server name constraints", len(s.PermittedDNSDomains)+len(s.PermittedIPRanges), 0)
			// The authority key id is added by Go to every signed certificate.
			wantS := []string{keyUsage, extKeyUsage, basic, authorityKeyID, altNames}
			slices.Sort(wantS)
			equal(t, "server extensions", extensions(s), wantS)

			if err := a.CheckSignatureFrom(a); err != nil {
				t.Errorf("authority is not self-signed: %v", err)
			}
			if err := s.CheckSignatureFrom(a); err != nil {
				t.Errorf("server is not signed by the authority: %v", err)
			}
		})
	}
}

func TestMakeTakesTimeAndNetwork(t *testing.T) {
	// A local time with a fraction of a second, and a mapped address.
	now := testNow.Add(123 * time.Millisecond).In(time.FixedZone("x", 5*3600))
	m, err := Make("", netip.MustParseAddr("::ffff:10.1.2.3"), now)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "Network", m.Network, netip.MustParsePrefix("10.1.2.0/24"))
	equal(t, "Ends", m.Ends, testNow.Add(800*day))
	equal(t, "NotAfter", parse(t, m.Server).NotAfter, m.Ends)
}

func TestMakeRefuses(t *testing.T) {
	for _, addr := range []netip.Addr{{}, netip.MustParseAddr("fe80::1"), netip.IPv6Loopback()} {
		if m, err := Make("", addr, testNow); !errors.Is(err, errAddr) || !reflect.ValueOf(m).IsZero() {
			t.Errorf("Make(%v) gave %v and a zero value: %t", addr, err, reflect.ValueOf(m).IsZero())
		}
	}
	// A name that no certificate can hold. The error does not repeat it.
	for _, host := range []string{"bücher.local", "two words.local"} {
		m, err := Make(host, testAddr, testNow)
		if !errors.Is(err, errMake) || !reflect.ValueOf(m).IsZero() {
			t.Errorf("Make(%q) gave %v and a zero value: %t", host, err, reflect.ValueOf(m).IsZero())
		}
	}
}

// TestRule23: the authority's private key is in nothing that Make returns.
func TestRule23(t *testing.T) {
	m := makeFor(t, "macbook.local", testAddr)

	// There is no place for a second key.
	var fields []string
	typ := reflect.TypeFor[Made]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		fields = append(fields, f.Name+" "+f.Type.String())
	}
	equal(t, "fields of Made", fields, []string{
		"Tag string", "Host string", "Network netip.Prefix", "Ends time.Time",
		"Authority []uint8", "Server []uint8", "Key []uint8",
	})

	// Each byte field is one object, with nothing appended to it.
	for name, der := range map[string][]byte{"Authority": m.Authority, "Server": m.Server, "Key": m.Key} {
		var raw asn1.RawValue
		rest, err := asn1.Unmarshal(der, &raw)
		if err != nil || len(rest) != 0 {
			t.Errorf("%s: %v, %d bytes follow", name, err, len(rest))
		}
	}
	// Only Key is a private key.
	for name, der := range map[string][]byte{"Authority": m.Authority, "Server": m.Server} {
		if _, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			t.Errorf("%s parses as a PKCS#8 key", name)
		}
		if _, err := x509.ParseECPrivateKey(der); err == nil {
			t.Errorf("%s parses as an EC key", name)
		}
	}

	parsed, err := x509.ParsePKCS8PrivateKey(m.Key)
	if err != nil {
		t.Fatal("Key does not parse")
	}
	key := parsed.(*ecdsa.PrivateKey)
	authority, server := parse(t, m.Authority), parse(t, m.Server)
	if !key.PublicKey.Equal(server.PublicKey) {
		t.Error("Key is not the server's key")
	}
	if key.PublicKey.Equal(authority.PublicKey) {
		t.Error("Key is the authority's key")
	}

	// With what was returned, nothing can be signed in the authority's name.
	template := serverTemplate(m.Host, m.Network, testNow)
	if _, err := x509.CreateCertificate(rand.Reader, template, authority, &key.PublicKey, key); err == nil {
		t.Error("Go signed with the server key as the authority")
	}
	forger := *authority
	forger.PublicKey = nil // skips Go's own check of the key
	der, err := x509.CreateCertificate(rand.Reader, template, &forger, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	var unknown x509.UnknownAuthorityError
	if err := verify(parse(t, der), authority, m.Host); !errors.As(err, &unknown) {
		t.Errorf("a certificate signed with the server key: %v", err)
	}

	// Another call shares no key.
	other := makeFor(t, "macbook.local", testAddr)
	if key.PublicKey.Equal(parse(t, other.Server).PublicKey) ||
		parse(t, other.Authority).PublicKey.(*ecdsa.PublicKey).Equal(authority.PublicKey) {
		t.Error("two calls share a key")
	}
}

// TestRule24: the certificates are good for what was issued and nothing else.
// TestMake checks the fields.
func TestRule24(t *testing.T) {
	for _, host := range []string{"macbook.local", ""} {
		t.Run("host "+host, func(t *testing.T) {
			m := makeFor(t, host, testAddr)
			authority, server := parse(t, m.Authority), parse(t, m.Server)

			covered := []string{"192.168.1.1", "192.168.1.37", "192.168.1.254"}
			outside := []string{"192.168.1.0", "192.168.1.255", "192.168.2.37", "127.0.0.1", "other.local", "example.com", "deck.invalid"}
			if host != "" {
				covered = append(covered, host, "MacBook.Local")
			} else {
				outside = append(outside, "macbook.local")
			}
			for _, name := range covered {
				if err := verify(server, authority, name); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			}
			for _, name := range outside {
				var wrong x509.HostnameError
				if err := verify(server, authority, name); !errors.As(err, &wrong) {
					t.Errorf("%s: %v, want a name error", name, err)
				}
			}
		})
	}
}

// TestRule24SameAuthority signs more certificates with an authority built from
// the same fields, whose key the test keeps, which Make never does.
func TestRule24SameAuthority(t *testing.T) {
	network := netip.MustParsePrefix("192.168.1.0/24")
	for _, host := range []string{"macbook.local", ""} {
		t.Run("host "+host, func(t *testing.T) {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			template := authorityTemplate("TEST", host, network, testNow)
			der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
			if err != nil {
				t.Fatal(err)
			}
			authority := parse(t, der)
			sign := func(dns []string, ips []net.IP) *x509.Certificate {
				leaf := serverTemplate(host, network, testNow)
				leaf.DNSNames, leaf.IPAddresses = dns, ips
				der, err := x509.CreateCertificate(rand.Reader, leaf, authority, &key.PublicKey, key)
				if err != nil {
					t.Fatal(err)
				}
				return parse(t, der)
			}

			var own []string
			if host != "" {
				own = []string{host}
			}
			inside := []net.IP{net.IPv4(192, 168, 1, 9).To4()}
			if err := verify(sign(own, inside), authority, "192.168.1.9"); err != nil {
				t.Errorf("control: %v", err)
			}

			for title, leaf := range map[string]*x509.Certificate{
				"another name":    sign([]string{"other.local"}, inside),
				"a public name":   sign([]string{"example.com"}, inside),
				"another network": sign(own, []net.IP{net.IPv4(192, 168, 2, 9).To4()}),
				"a public address": sign(own, []net.IP{
					net.IPv4(192, 168, 1, 9).To4(), net.IPv4(8, 8, 8, 8).To4(),
				}),
				"an IPv6 address": sign(own, []net.IP{net.ParseIP("2001:db8::1")}),
			} {
				var invalid x509.CertificateInvalidError
				err := verify(leaf, authority, "")
				if !errors.As(err, &invalid) || invalid.Reason != x509.CANotAuthorizedForThisName {
					t.Errorf("%s: %v, want not authorized for this name", title, err)
				}
			}
		})
	}
}

func TestCovers(t *testing.T) {
	named := makeFor(t, "macbook.local", testAddr)
	unnamed := makeFor(t, "", testAddr)
	for _, tc := range []struct {
		host           string
		named, unnamed bool
	}{
		{"macbook.local", true, false},
		{"MACBOOK.Local", true, false},
		{"192.168.1.1", true, true},
		{"192.168.1.254", true, true},
		{"192.168.1.0", false, false},
		{"192.168.1.255", false, false},
		{"192.168.2.1", false, false},
		{"127.0.0.1", false, false},
		{"::ffff:192.168.1.1", false, false},
		{"macbook", false, false},
		{"macbook.local.", false, false},
		{"macbook.local:47803", false, false},
		{"macboo\u212a.local", false, false}, // the Kelvin sign folds to k
		{"other.local", false, false},
		{"localhost", false, false},
		{"deck.invalid", false, false},
		{"", false, false},
	} {
		if got := named.Covers(tc.host); got != tc.named {
			t.Errorf("with a host, Covers(%q) = %t", tc.host, got)
		}
		if got := unnamed.Covers(tc.host); got != tc.unnamed {
			t.Errorf("without a host, Covers(%q) = %t", tc.host, got)
		}
	}
	if (Made{Host: "macbook.local"}).Covers("macbook.local") {
		t.Error("an empty value covers a name")
	}
}

func TestCheck(t *testing.T) {
	m := makeFor(t, "macbook.local", testAddr)
	other := makeFor(t, "macbook.local", testAddr)

	for title, now := range map[string]time.Time{
		"when made":        testNow,
		"a day before":     testNow.Add(-day),
		"at the end":       m.Ends,
		"long after":       m.Ends.Add(1000 * day),
		"the day it ended": m.Ends.Add(time.Second),
	} {
		if err := m.Check(now); err != nil {
			t.Errorf("%s: %v", title, err)
		}
	}

	damaged := func(change func(*Made)) Made {
		d := m
		d.Authority, d.Server, d.Key = bytes.Clone(m.Authority), bytes.Clone(m.Server), bytes.Clone(m.Key)
		change(&d)
		return d
	}
	for title, bad := range map[string]Made{
		"empty":             {},
		"no authority":      damaged(func(d *Made) { d.Authority = nil }),
		"no server":         damaged(func(d *Made) { d.Server = nil }),
		"no key":            damaged(func(d *Made) { d.Key = nil }),
		"short authority":   damaged(func(d *Made) { d.Authority = d.Authority[:len(d.Authority)-1] }),
		"short server":      damaged(func(d *Made) { d.Server = d.Server[:len(d.Server)-1] }),
		"short key":         damaged(func(d *Made) { d.Key = d.Key[:len(d.Key)-1] }),
		"changed signature": damaged(func(d *Made) { d.Server[len(d.Server)-1] ^= 1 }),
		"another authority": damaged(func(d *Made) { d.Authority = other.Authority }),
		"another key":       damaged(func(d *Made) { d.Key = other.Key }),
	} {
		if err := bad.Check(testNow); !errors.Is(err, errCert) {
			t.Errorf("%s: Check = %v", title, err)
		}
	}
}

func TestTLS(t *testing.T) {
	m := makeFor(t, "", netip.MustParseAddr("127.0.0.1"))
	own, err := m.TLS()
	if err != nil {
		t.Fatal(err)
	}
	if len(own.Certificate) != 1 || !bytes.Equal(own.Certificate[0], m.Server) {
		t.Errorf("TLS sends %d certificates, want the server's alone", len(own.Certificate))
	}

	bad := m
	bad.Key = makeFor(t, "", testAddr).Key
	if _, err := bad.TLS(); !errors.Is(err, errCert) {
		t.Errorf("TLS with another key = %v", err)
	}
	if _, err := (Made{}).TLS(); !errors.Is(err, errCert) {
		t.Errorf("TLS of an empty value = %v", err)
	}

	// A handshake on loopback, trusting the authority and nothing else.
	// The limit only protects against hanging.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	clock := func() time.Time { return testNow }
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{own}, MinVersion: tls.VersionTLS13, Time: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	defer func() { listener.Close(); <-served }()
	go func() {
		defer close(served)
		c, err := listener.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if c.(*tls.Conn).HandshakeContext(ctx) == nil {
			io.WriteString(c, "ok")
		}
	}()

	roots := x509.NewCertPool()
	roots.AddCert(parse(t, m.Authority))
	dialer := tls.Dialer{Config: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13, Time: clock}}
	c, err := dialer.DialContext(ctx, "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := io.ReadAll(c); err != nil || string(got) != "ok" {
		t.Errorf("read %q, %v", got, err)
	}
	equal(t, "certificates the client received", len(c.(*tls.Conn).ConnectionState().PeerCertificates), 1)
}

func TestFingerprint(t *testing.T) {
	data := []byte("abc")
	sum := sha256.Sum256(data)
	got := Fingerprint(data)
	if !regexp.MustCompile(`^([0-9A-F]{2}:){31}[0-9A-F]{2}$`).MatchString(got) {
		t.Fatalf("Fingerprint = %q", got)
	}
	equal(t, "Fingerprint", strings.ReplaceAll(got, ":", ""), strings.ToUpper(hex.EncodeToString(sum[:])))
}
