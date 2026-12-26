package tailnet

import (
	"slices"
	"testing"
)

// Parts of `serve status --json`, to build rules from.
const (
	tcpHTTPS = `"TCP":{"47802":{"HTTPS":true}}`
	ourRoot  = `"/":{"Proxy":"http://127.0.0.1:47800"}`
	ourWeb   = `"Web":{"` + testName + `:47802":{"Handlers":{` + ourRoot + `}}}`
)

func webWith(handlers string) string {
	return `{` + tcpHTTPS + `,"Web":{"` + testName + `:47802":{"Handlers":{` + handlers + `}}}}`
}

// Entries of a web server: the one under our name, and one under a name this
// computer had before.
const nowEntry = `"` + testName + `:47802":{"Handlers":{` + ourRoot + `}}`

func oldEntry(handlers string) string {
	return `"old.tail1234.ts.net:47802":{"Handlers":{` + handlers + `}}`
}

// otherRules all use port 47802 without being exactly ours.
var otherRules = map[string]string{
	"another target":       webWith(`"/":{"Proxy":"http://127.0.0.1:3000"}`),
	"editor's port":        webWith(`"/":{"Proxy":"http://127.0.0.1:47801"}`),
	"localhost target":     webWith(`"/":{"Proxy":"http://localhost:47800"}`),
	"https target":         webWith(`"/":{"Proxy":"https://127.0.0.1:47800"}`),
	"target with a path":   webWith(`"/":{"Proxy":"http://127.0.0.1:47800/admin"}`),
	"two handlers":         webWith(ourRoot + `,"/x":{"Proxy":"http://127.0.0.1:47800"}`),
	"another mount":        webWith(`"/x":{"Proxy":"http://127.0.0.1:47800"}`),
	"no handlers":          webWith(``),
	"text":                 webWith(`"/":{"Text":"hello"}`),
	"folder":               webWith(`"/":{"Path":"/tmp"}`),
	"proxy and text":       webWith(`"/":{"Proxy":"http://127.0.0.1:47800","Text":"hello"}`),
	"redirect":             webWith(`"/":{"Proxy":"http://127.0.0.1:47800","Redirect":"https://example.com"}`),
	"funnel":               `{` + tcpHTTPS + `,` + ourWeb + `,"AllowFunnel":{"` + testName + `:47802":true}}`,
	"funnel, another name": `{` + tcpHTTPS + `,` + ourWeb + `,"AllowFunnel":{"old.tail1234.ts.net:47802":true}}`,
	"funnel alone":         `{"AllowFunnel":{"` + testName + `:47802":true}}`,
	"TCP forward":          `{"TCP":{"47802":{"TCPForward":"127.0.0.1:47800"}}}`,
	"plain HTTP":           `{"TCP":{"47802":{"HTTP":true}},` + ourWeb + `}`,
	"HTTPS and forward":    `{"TCP":{"47802":{"HTTPS":true,"TCPForward":"127.0.0.1:22"}},` + ourWeb + `}`,
	"ends TLS":             `{"TCP":{"47802":{"HTTPS":true,"TerminateTLS":"` + testName + `"}},` + ourWeb + `}`,
	"null TCP":             `{"TCP":{"47802":null},` + ourWeb + `}`,
	"TCP alone":            `{` + tcpHTTPS + `}`,
	"web alone":            `{` + ourWeb + `}`,

	// Under an old name, anything but our own entry counts.
	"another name, funnel":         `{` + tcpHTTPS + `,"Web":{` + oldEntry(ourRoot) + `},"AllowFunnel":{"old.tail1234.ts.net:47802":true}}`,
	"another name, two handlers":   `{` + tcpHTTPS + `,"Web":{` + oldEntry(ourRoot+`,"/x":{"Proxy":"http://127.0.0.1:47800"}`) + `}}`,
	"another name, another target": `{` + tcpHTTPS + `,"Web":{` + oldEntry(`"/":{"Proxy":"http://127.0.0.1:3000"}`) + `}}`,
	"another name, plain HTTP":     `{"TCP":{"47802":{"HTTP":true}},"Web":{` + oldEntry(ourRoot) + `}}`,
	"a second name, funnel":        `{` + tcpHTTPS + `,"Web":{` + nowEntry + `,` + oldEntry(ourRoot) + `},"AllowFunnel":{"old.tail1234.ts.net:47802":true}}`,
	"a second name, two handlers":  `{` + tcpHTTPS + `,"Web":{` + nowEntry + `,` + oldEntry(ourRoot+`,"/x":{"Proxy":"http://127.0.0.1:47800"}`) + `}}`,
	"a second name, other target":  `{` + tcpHTTPS + `,"Web":{` + nowEntry + `,` + oldEntry(`"/":{"Proxy":"http://127.0.0.1:3000"}`) + `}}`,
	"a second name, ours is not":   `{` + tcpHTTPS + `,"Web":{"` + testName + `:47802":{"Handlers":{"/":{"Text":"x"}}},` + oldEntry(ourRoot) + `}}`,
	"in a terminal":                `{"Foreground":{"abc":{` + tcpHTTPS + `,` + ourWeb + `}}}`,
	"also in a terminal":           `{` + tcpHTTPS + `,` + ourWeb + `,"Foreground":{"abc":{"TCP":{"47802":{"HTTPS":true}}}}}`,
}

func TestRule(t *testing.T) {
	none := map[string]string{
		"empty":            `{}`,
		"null":             `null`,
		"other ports":      `{"TCP":{"443":{"HTTPS":true}},"Web":{"` + testName + `:443":{"Handlers":{` + ourRoot + `}}},"AllowFunnel":{"` + testName + `:443":true}}`,
		"funnel off":       `{"AllowFunnel":{"` + testName + `:47802":false}}`,
		"terminal, other":  `{"Foreground":{"abc":{"TCP":{"8443":{"HTTPS":true}}},"def":null}}`,
		"tailnet service":  `{"Services":{"svc:x":{` + tcpHTTPS + `}}}`,
		"only new fields":  `{"ETag":"x","Later":{"47802":true}}`,
		"port with suffix": `{"TCP":{"147802":{"HTTPS":true}},"Web":{"` + testName + `:147802":{}}}`,

		"another name":         `{` + tcpHTTPS + `,"Web":{` + oldEntry(ourRoot) + `}}`,
		"another name, no TCP": `{"Web":{` + oldEntry(ourRoot) + `}}`,
	}
	ours := map[string]string{
		"ours":           oursRules,
		"unknown fields": `{"ETag":"x",` + tcpHTTPS + `,"Web":{"` + testName + `:47802":{"Later":1,"Handlers":{"/":{"Proxy":"http://127.0.0.1:47800","Later":true}}}}}`,
		"funnel off":     `{` + tcpHTTPS + `,` + ourWeb + `,"AllowFunnel":{"` + testName + `:47802":false}}`,
		"a second name":  `{` + tcpHTTPS + `,"Web":{` + nowEntry + `,` + oldEntry(ourRoot) + `}}`,
		"others besides": `{"TCP":{"47802":{"HTTPS":true},"443":{"HTTPS":true}},"Web":{"` + testName + `:47802":{"Handlers":{` + ourRoot + `}},"` + testName + `:443":{"Handlers":{"/":{"Text":"x"}}}},"AllowFunnel":{"` + testName + `:443":true}}`,
	}
	f := newFake(t)
	for want, cases := range map[Rule]map[string]string{RuleNone: none, RuleOurs: ours, RuleOther: otherRules} {
		for name, rules := range cases {
			f.forget()
			f.put("rules", rules)
			got, err := f.Rule(t.Context(), testName, 47800)
			if err != nil || got != want {
				t.Errorf("%s: Rule = %v, %v; want %v", name, got, err, want)
			}
			if calls := f.calls(); !slices.Equal(calls, []string{callRules}) {
				t.Errorf("%s: calls = %q", name, calls)
			}
		}
	}
}

func TestReaches(t *testing.T) {
	proxy := func(target string) string {
		return `{"Web":{"` + testName + `:443":{"Handlers":{"/x":{"Proxy":"` + target + `"}}}}}`
	}
	forward := func(target string) string {
		return `{"TCP":{"2222":{"TCPForward":"` + target + `"}}}`
	}
	yes := []string{
		proxy("http://127.0.0.1:47801"),
		proxy("http://localhost:47801/admin"),
		proxy("https+insecure://LocalHost:47801"),
		proxy("http://[::1]:47801"),
		proxy("http://0.0.0.0:47801"),
		proxy("http://127.0.0.2:47801"),
		proxy("127.0.0.1:47801"),
		proxy("47801"),
		forward("127.0.0.1:47801"),
		forward("localhost:47801"),
		forward("[::ffff:127.0.0.1]:47801"),
		`{"Foreground":{"abc":` + forward("127.0.0.1:47801") + `}}`,
		`{"Services":{"svc:x":` + proxy("http://127.0.0.1:47801") + `}}`,
	}
	no := []string{
		`{}`,
		`null`,
		oursRules,
		proxy("http://127.0.0.1:478010"),
		proxy("http://127.0.0.1:3000/47801"),
		proxy("http://example.com:47801"),
		proxy("http://10.0.0.2:47801"),
		proxy("http://127.0.0.1"),
		proxy("unix:/tmp/47801"),
		proxy(""),
		forward("example.com:47801"),
		`{"Web":{"a:443":null,"b:443":{"Handlers":{"/":null}}},"TCP":{"1":null},"Foreground":{"abc":null}}`,
	}
	f := newFake(t)
	for want, cases := range map[bool][]string{true: yes, false: no} {
		for _, rules := range cases {
			f.put("rules", rules)
			got, err := f.Reaches(t.Context(), 47801)
			if err != nil || got != want {
				t.Errorf("Reaches(%s) = %v, %v; want %v", rules, got, err, want)
			}
		}
	}
}
