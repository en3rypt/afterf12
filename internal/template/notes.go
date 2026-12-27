package template

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"strings"

	"deck/internal/model"
)

// What a note says of its line (72.4). A note never keeps from exporting, and
// the notes can miss something.
const (
	noteToken    = "looks like a token"
	noteUserURL  = "looks like an address with a user name"
	noteEmail    = "looks like an e-mail address"
	noteFullPath = "looks like a full path outside ~/"
	noteName     = "holds your short name"
	notePrivate  = "looks like a private or .local address"
)

var (
	// A JSON string as written on a line.
	quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

	// A key starts a word, so that "task-list" is none.
	tokens = []*regexp.Regexp{
		regexp.MustCompile(`(?:^|[^A-Za-z0-9])(?:sk-|ghp_|github_pat_|AKIA|xox)`),
		regexp.MustCompile(`-----BEGIN|Bearer `),
		regexp.MustCompile(`(?i)password|secret|token=`),
	}
	userURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/?#\s"'@]+@`)
	email   = regexp.MustCompile(`[A-Za-z0-9._%+-]+@(?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)
	// A path begins a word and has a folder. Group 1 is its first folder.
	fullPath = regexp.MustCompile("(?:^|[\\s\"'`=(\\[{>|;&,:])(/[\\p{L}\\p{N}._-]+/)")
	// Folders that are the same on every Mac say nothing about this one.
	systemFolders = set("/dev/", "/bin/", "/sbin/", "/usr/", "/tmp/", "/etc/", "/var/", "/Applications/", "/System/")
	ipv4          = regexp.MustCompile(`[0-9][0-9.]*`)
	ipv6          = regexp.MustCompile(`[0-9A-Fa-f]*:[0-9A-Fa-f]*:[0-9A-Fa-f:]*`)
	hostName      = regexp.MustCompile(`[A-Za-z0-9._-]+`)
)

// notes names the lines of text that hold something to look at. What is written
// as an escape is looked at as what it stands for.
func notes(text, user string) model.List[model.TemplateNote] {
	var own *regexp.Regexp
	if user != "" {
		own = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])` + regexp.QuoteMeta(user) + `(?:$|[^\p{L}\p{N}])`)
	}
	kinds := []struct {
		what  string
		holds func(string) bool
	}{
		{noteToken, func(s string) bool {
			for _, t := range tokens {
				if t.MatchString(s) {
					return true
				}
			}
			return false
		}},
		{noteUserURL, userURL.MatchString},
		// An address with a user name is not also an e-mail address.
		{noteEmail, func(s string) bool { return email.MatchString(userURL.ReplaceAllLiteralString(s, " ")) }},
		{noteFullPath, ownPath},
		{noteName, func(s string) bool { return own != nil && own.MatchString(s) }},
		{notePrivate, privateAddress},
	}

	out := model.List[model.TemplateNote]{}
	for i, line := range strings.Split(text, "\n") {
		var values []string
		for _, q := range quoted.FindAllString(line, -1) {
			var s string
			if json.Unmarshal([]byte(q), &s) == nil {
				values = append(values, s)
			}
		}
		for _, kind := range kinds {
			for _, s := range values {
				if kind.holds(s) {
					out = append(out, model.TemplateNote{Line: i + 1, What: kind.what})
					break
				}
			}
		}
	}
	return out
}

// ownPath reports whether s names a full path that is not in a folder of the
// system.
func ownPath(s string) bool {
	for _, m := range fullPath.FindAllStringSubmatch(s, -1) {
		if !systemFolders[m[1]] {
			return true
		}
	}
	return false
}

// privateAddress reports whether s names an address of a private network or a
// .local host. The computer itself is neither.
func privateAddress(s string) bool {
	for _, pattern := range []*regexp.Regexp{ipv4, ipv6} {
		for _, found := range pattern.FindAllString(s, -1) {
			a, err := netip.ParseAddr(strings.TrimRight(found, "."))
			if err == nil && (a.IsPrivate() || a.IsLinkLocalUnicast()) {
				return true
			}
		}
	}
	for _, at := range hostName.FindAllStringIndex(s, -1) {
		name := strings.ToLower(strings.TrimRight(s[at[0]:at[1]], ".-"))
		before := s[:at[0]]
		// A single slash before it makes it a file, such as /etc/rc.local, and a
		// dot in front one such as .env.local.
		file := strings.HasSuffix(before, "/") && !strings.HasSuffix(before, "//")
		if !file && strings.HasSuffix(name, ".local") && name[0] != '.' && name[0] != '-' && name[0] != '_' {
			return true
		}
	}
	return false
}
