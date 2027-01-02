package web

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The code to pair stays readable in the light version and in the dark one, and
// what each level may do comes from rights.js, where TestRights reads it.
func TestPhonesPaper(t *testing.T) {
	paper := slices.ContainsFunc(cssFile(t, "admin/phones.css"), func(rule cssRule) bool {
		return rule.at == "" && rule.selector == ".phones img" &&
			slices.Contains(rule.decls, [2]string{"background", "var(--e-paper)"})
	})
	if !paper {
		t.Error("phones.css: .phones img does not have background: var(--e-paper)")
	}

	imported := regexp.MustCompile(`import \{[^}]*\bLEVELS\b[^}]*\} from './rights.js';`)
	if !imported.MatchString(readFile(t, "admin/phones.js")) {
		t.Error("phones.js does not take LEVELS from rights.js")
	}
}

// A new phone gets the rights that are shown beside the code, and no code is
// asked for without them. The button that is pressed and the request take the
// same level: that of the code on screen or on its way, else the person's
// choice, else by whether a phone is paired.
func TestRule144(t *testing.T) {
	ask := regexp.MustCompile(`api\.post\('/admin/pair'[^;]*;`)
	var asks []string
	for _, name := range files(t, "admin") {
		if path.Ext(name) == ".js" {
			asks = append(asks, ask.FindAllString(readFile(t, name), -1)...)
		}
	}
	// One place asks, and both of its bodies say what the phone may do.
	if len(asks) != 1 || !strings.Contains(asks[0], "{ may, typed: true } : { may }") {
		t.Fatalf("the editor asks for a code with %q, want one request with may in every body", asks)
	}

	src := readFile(t, "admin/phones.js")
	for _, want := range []string{
		// A paired phone decides what is chosen for the person.
		"phones.length ? 'view' : 'keys'",
		"made = picked ?? preset() ?? 'view';",
		"const may = LEVELS.find(([id]) => id === made)[2];",
		"const chosenLevel = () => made ?? picked ?? preset();",
		"const level = chosenLevel();",
		"setAttribute('aria-pressed', String(id === level))",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("phones.js does not have %q", want)
		}
	}
}

// A right is given at once, from one place, and a right is not shown as given
// before the program has said so: the controls are drawn again from what it last
// said before and after the request.
func TestRule123(t *testing.T) {
	src := readFile(t, "admin/phones.js")
	send := regexp.MustCompile(`api\.patch\([^;]*\bmay\b[^;]*;`)
	if n := len(send.FindAllString(src, -1)); n != 1 {
		t.Fatalf("phones.js sends may with a PATCH in %d places, want 1", n)
	}
	_, rest, found := strings.Cut(src, "async function allow(")
	body, _, closed := strings.Cut(rest, "\n  }\n")
	at := send.FindStringIndex(body)
	if !found || !closed || at == nil {
		t.Fatal("the PATCH with may is not inside allow")
	}
	if !strings.Contains(body[:at[0]], "drawSide();") || !strings.Contains(body[at[1]:], "drawSide();") {
		t.Error("allow does not draw the controls again before and after the PATCH")
	}
}

// Why there is no code is told apart by the cause that the program sends, not by
// its sentence, which may be worded anew.
func TestPairCauses(t *testing.T) {
	program, err := os.ReadFile("../internal/httpd/admin.go")
	if err != nil {
		t.Fatal(err)
	}
	causes := regexp.MustCompile(`(?m)^\s+cause\w+\s*=\s*"(\w+)"`).FindAllStringSubmatch(string(program), -1)
	if len(causes) == 0 {
		t.Fatal("admin.go has no causes")
	}
	src := readFile(t, "admin/phones.js")
	for _, m := range causes {
		if !strings.Contains(src, "cause === '"+m[1]+"'") {
			t.Errorf("phones.js has no words for the cause %q", m[1])
		}
	}
	if !strings.Contains(readFile(t, "admin/api.js"), "cause: data?.cause") {
		t.Error("api.js does not give the cause of an error")
	}
}
