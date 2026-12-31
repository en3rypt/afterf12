package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// enclosed gives where each call of open (a name with its "(") or each value of
// open (a key with its ":") begins and ends in src, by counting brackets.
func enclosed(src, open string) [][2]int {
	var spans [][2]int
	for from := 0; ; {
		i := strings.Index(src[from:], open)
		if i < 0 {
			return spans
		}
		start := from + i + len(open)
		depth, end := 0, start
		for ; end < len(src); end++ {
			c := src[end]
			if strings.IndexByte("([{", c) >= 0 {
				depth++
			} else if strings.IndexByte(")]}", c) >= 0 {
				if depth == 0 {
					break
				}
				depth--
			} else if c == ',' && depth == 0 && strings.HasSuffix(open, ":") {
				break
			}
		}
		spans = append(spans, [2]int{start, end})
		from = start
	}
}

// Removing a phone, going back to Wi-Fi, switching over, turning an agent off and
// quitting are asked: what does one of these is written only where a question
// runs it. "Repair" and "Try again" send the same request, and are not among
// them.
func TestRule128(t *testing.T) {
	phones, own, settings := readFile(t, "admin/phones.js"), readFile(t, "admin/own.js"), readFile(t, "admin/settings.js")
	tailscale, connection := readFile(t, "admin/tailscale.js"), readFile(t, "admin/connection.js")
	claude, codex := readFile(t, "admin/claude.js"), readFile(t, "admin/codex.js")
	for _, c := range []struct {
		name, src, send string
		free            []string
	}{
		{"phones.js", phones, `api\.del\(pathOf\(`, nil},
		{"tailscale.js", tailscale, `\bturn\((true|false)\b`, []string{
			"button('Repair', () => turn(true))", "button('Try again', () => turn(false))",
		}},
		{"own.js", own, `\bact\('(switch|off)'`, nil},
		{"settings.js", settings, `api\.post\('/admin/quit'`, nil},
		{"claude.js", claude, `api\.post\('/admin/claude/uninstall'`, nil},
		{"codex.js", codex, `api\.post\('/admin/codex/uninstall'`, nil},
	} {
		src := c.src
		for _, free := range c.free {
			if n := strings.Count(src, free); n != 1 {
				t.Errorf("%s has %q %d times, want once", c.name, free, n)
			}
			src = strings.Replace(src, free, "", 1)
		}
		spans := slices.Concat(enclosed(src, "goBack("), enclosed(src, "switchOver("), enclosed(src, "onGo:"))
		found := regexp.MustCompile(c.send).FindAllStringIndex(src, -1)
		if len(found) == 0 {
			t.Errorf("%s: nothing matches %s", c.name, c.send)
		}
		for _, at := range found {
			if !slices.ContainsFunc(spans, func(s [2]int) bool { return s[0] <= at[0] && at[1] <= s[1] }) {
				t.Errorf("%s sends %s without a question", c.name, src[at[0]:at[1]])
			}
		}
	}

	// One place sends each of the two requests that switch a connection.
	for name, c := range map[string]struct{ src, send string }{
		"tailscale.js": {tailscale, "api.post('/admin/private'"},
		"own.js":       {own, "api.post('/admin/own'"},
	} {
		if n := strings.Count(c.src, c.send); n != 1 {
			t.Errorf("%s has %s %d times, want once", name, c.send, n)
		}
	}
	// What goBack and switchOver are given runs only from their question.
	for _, open := range []string{"export function goBack(act,", "export const switchOver = (node, act,"} {
		_, rest, found := strings.Cut(own, open)
		body, _, _ := strings.Cut(rest, "}));")
		if !found || !strings.Contains(body, "onGo: act,") || strings.Contains(body, "act(") {
			t.Errorf("own.js: %q does not leave its act to a question", open)
		}
	}
	// The buttons that asked twice are gone.
	for _, words := range []string{"Remove this phone?", "Phones must be paired again.", "Quit now?"} {
		if strings.Contains(phones+own+tailscale+connection+settings, words) {
			t.Errorf("a script still says %q", words)
		}
	}
}
