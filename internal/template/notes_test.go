package template

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// nowhere places no line, for the tests of what a line holds.
func nowhere(int) notePlace { return notePlace{} }

func TestNotes(t *testing.T) {
	const (
		token   = "looks like a token"
		userURL = "looks like an address with a user name"
		email   = "looks like an e-mail address"
		path    = "looks like a full path outside ~/"
		name    = "holds your short name"
		private = "looks like a private or .local address"
	)
	for _, c := range []struct {
		text string
		want []string // none: a near miss
	}{
		{"export KEY=sk-abc123", []string{token}},
		{"npm run task-list --disk-usage", nil},
		{"ghp_0123456789", []string{token}},
		{"ghp is a page", nil},
		{"github_pat_11AA", []string{token}},
		{"github_path", nil},
		{"AKIAIOSFODNN7EXAMPLE", []string{token}},
		{"SLOVAKIA and akia", nil},
		{"xoxb-1234", []string{token}},
		{"fox and ox", nil},
		{"-----BEGIN PRIVATE KEY-----", []string{token}},
		{"----- BEGIN -----", nil},
		{"Authorization: Bearer abc", []string{token}},
		{"the bearer of news; Bearers", nil},
		{"DB_PASSWORD=x", []string{token}},
		{"pass word", nil},
		{"the client Secret", []string{token}},
		{"secre t", nil},
		{"curl '?token=abc'", []string{token}},
		{"count tokens = 5", nil},

		{"https://bob:pw@example.com/x", []string{userURL}},
		{"ssh://git@example.org", []string{userURL}},
		{"https://example.com/@bob?mail=a", nil},
		{"mail ann@example.com today", []string{email}},
		{"git@github.com:org/repo", []string{email}},
		{"npm i react@18.2.0 @types/node; @value 5", nil},

		{"/Users/other/work", []string{path}},
		{"cd /opt/homebrew/bin && ls", []string{path}},
		{"ls /Volumes/Backup/x", []string{path}},
		{"/usr/bin:/Users/x/bin", []string{path}},
		{"export PATH=/Users/x/bin:$PATH", []string{path}},
		{"make 2>/dev/null >/Users/x/log", []string{path}},
		{"open /Library/x/y", []string{path}},
		{`cat "/Applications Support/x/y"; ls /usr.local/x`, []string{path}},
		// Folders that every Mac has are not named.
		{"make 2>/dev/null", nil},
		{"PATH=$PATH:/usr/local/bin:/bin/:/sbin/x", nil},
		{"a\n/etc/hosts", nil},
		{`cat "/var/log/x" /tmp/out /System/Library/x /Applications/Safari.app`, nil},
		// A folder is what a slash follows.
		{"/help", nil},
		{"ls /opt /Users", nil},
		{"~/work, src/main.go, ./x, ../y, ${project.path}/z, $HOME/a", nil},
		{"https://example.com/a/b and 2 / 3 and s/a/b/ and </div>", nil},

		{"cd ~/code-standin", []string{name}},
		{"Standin's laptop", []string{name}},
		{"standing outstanding standin2", nil},

		{"ping 192.168.1.20", []string{private}},
		{"http://10.0.0.4:8080", []string{private}},
		{"at 172.31.255.1.", []string{private}},
		{"169.254.3.4", []string{private}},
		{"fd12:3456::1 and fe80::1", []string{private}},
		{"ssh build.local", []string{private}},
		{"http://My-Mac.local:3000/", []string{private}},
		{"127.0.0.1 localhost:3000 8.8.8.8 172.32.0.1 version 10.1.2", nil},
		{"999.168.1.1 2001:db8::1 ::1 12:30:45", nil},
		{"~/.local/bin .env.local config.local.json localdomain.localdomain", nil},
		{"cat /etc/rc.local", nil},
		{"cat /opt/rc.local", []string{path}},
	} {
		quoted, err := json.Marshal(c.text)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range notes(`{"a": `+string(quoted)+`}`, testUser, nowhere) {
			if n.Line != 1 {
				t.Errorf("%q: line %d", c.text, n.Line)
			}
			got = append(got, n.What)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.text, got, c.want)
		}
	}
	if got := notes(`"anyone"`, "", nowhere); len(got) != 0 {
		t.Errorf("without a name: %v", got)
	}
}

// The notes name the lines of the file, and never keep it from being made.
func TestExportNotes(t *testing.T) {
	c := config(t, []model.Macro{{ID: "m", Name: "M", Icon: model.Icon{Type: model.IconAuto},
		Steps: model.List[model.Step]{
			{Type: model.StepShell, Script: "echo ok\ncurl -H 'Authorization: Bearer x' http://nas.local"},
			{Type: model.StepPathOpen, Path: testHome + "/fine"},
		}}},
		keysPage("p",
			key("k1", 0, "Mail standin", model.Action{Type: model.ActURL, URL: "mailto:ann@example.com"}),
			key("k2", 1, "", model.Action{Type: model.ActMacro, Macro: "m"}),
		))
	f := mustExport(t, c, "p")
	lines := strings.Split(f.Text, "\n")
	var got []string
	for _, n := range f.Notes {
		got = append(got, strings.TrimSpace(lines[n.Line-1])[:8]+" "+n.What)
	}
	want := []string{
		`"script" looks like a token`,
		`"script" looks like a private or .local address`,
		`"label": holds your short name`,
		`"url": " looks like an e-mail address`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q\n%s", got, f.Text)
	}
	// Without notes, an empty list.
	plain := mustExport(t, config(t, nil, keysPage("p")), "p")
	data, err := json.Marshal(plain)
	if err != nil || !strings.Contains(string(data), `"notes":[]`) {
		t.Errorf("%s, %v", data, err)
	}
}

// Without USER, the short name is the name of the home folder.
func TestShortName(t *testing.T) {
	for _, variable := range []string{"USER", "LOGNAME", "USERNAME"} {
		t.Setenv(variable, "")
	}
	if got := shortName("/Users/someone"); got != "someone" {
		t.Errorf("%q", got)
	}
	if got := shortName(""); got != "" {
		t.Errorf("%q", got)
	}
	// Without a home folder, a path is left as it is.
	if got := tilde("/a/b", ""); got != "/a/b" {
		t.Errorf("%q", got)
	}
}
