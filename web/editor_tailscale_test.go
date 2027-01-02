package web

import (
	"os"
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

// Each cause that private.go gives for a connection that doesn't work has its row
// in the part "Tailscale", with the words of the row. "Repair" is offered for two
// of them: under a new name it removes the phones, so it asks first.
func TestCauses(t *testing.T) {
	data, err := os.ReadFile("../cmd/deck/private.go")
	if err != nil {
		t.Fatal(err)
	}
	program := string(data)
	values := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s+((?:state|cause)\w+)\s*=\s*"(\w+)"`).FindAllStringSubmatch(program, -1) {
		values[m[1]] = m[2]
	}
	_, rest, found := strings.Cut(program, "\nfunc broken(")
	body, _, _ := strings.Cut(rest, "\n}\n")
	if !found {
		t.Fatal("private.go has no func broken")
	}
	var causes []string
	for _, m := range regexp.MustCompile(`return ((?:state|cause)\w+),`).FindAllStringSubmatch(body, -1) {
		causes = append(causes, values[m[1]])
	}
	slices.Sort(causes)
	causes = slices.Compact(causes)

	rows := map[string]struct{ title, repair string }{
		"missing": {`Tailscale isn\'t on this computer any more`, ""},
		"stopped": {`Tailscale isn\'t running`, ""},
		"nohttps": {`HTTPS is off in your Tailscale network`, ""},
		"renamed": {`This computer has a new name in Tailscale`, "asks"},
		"rule":    {"`The rule for ${product} is gone`", "now"},
		"other":   {`Another program uses port 47802 in Tailscale`, ""},
	}
	if len(causes) != len(rows) {
		t.Errorf("private.go gives the causes %q, the test has %d rows", causes, len(rows))
	}
	src := readFile(t, "admin/tailscale.js")
	_, rest, found = strings.Cut(src, "\nexport const CAUSES = {\n")
	table, _, _ := strings.Cut(rest, "\n};\n")
	if !found {
		t.Fatal("tailscale.js has no CAUSES")
	}
	for _, cause := range causes {
		row, known := rows[cause]
		if !known {
			t.Errorf("the cause %q has no row in the test", cause)
			continue
		}
		_, rest, found := strings.Cut("\n"+table, "\n  "+cause+": {")
		entry, _, _ := strings.Cut(rest, "\n  },")
		if !found {
			t.Errorf("CAUSES has no row for %q", cause)
			continue
		}
		title := row.title
		if !strings.HasPrefix(title, "`") {
			title = "'" + title + "'"
		}
		if !strings.Contains(entry, title) {
			t.Errorf("the row of %q has not the title %s", cause, title)
		}
		repair := regexp.MustCompile(`\brepair: '(\w+)'`).FindStringSubmatch(entry)
		got := ""
		if repair != nil {
			got = repair[1]
		}
		if got != row.repair {
			t.Errorf("the row of %q has the repair %q, want %q", cause, got, row.repair)
		}
	}
	// An answer without a cause has its own words.
	if !strings.Contains(src, `'Tailscale doesn\'t work as it should'`) {
		t.Error("tailscale.js has no words for an answer without a cause")
	}
}

// Removing a phone, going back to Wi-Fi, switching over, turning an agent off and
// quitting are asked: what does one of these is written only where a question
// runs it. "Repair" and "Try again" send the same request, and are not among
// them; "Repair" under a new name removes the phones, and is asked.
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
