package web

import (
	"regexp"
	"strings"
	"testing"
)

// What "Turn on" writes is what was shown: every install names a plan's ID, and
// the file as it will be goes on the page as text.
func TestPlanIsShown(t *testing.T) {
	install := regexp.MustCompile(`api\.post\('/admin/(\w+)/install', \{ planId: ([\w.]+) \}\)`)
	for name, calls := range map[string]int{
		"admin/claude.js": 1, "admin/codex.js": 1, "admin/follow.js": 2, "admin/usage.js": 1,
	} {
		src := readFile(t, name)
		found := install.FindAllStringSubmatchIndex(src, -1)
		if n := strings.Count(src, "/install'"); len(found) != calls || n != calls {
			t.Errorf("%s: %d calls that install with a plan's ID and %d that install, want %d",
				name, len(found), n, calls)
		}
		for _, at := range found {
			agent, id := src[at[2]:at[3]], src[at[4]:at[5]]
			asked := "const { id } = await api.post('/admin/" + agent + "/plan'"
			if id != "plan.id" && (id != "id" || !strings.Contains(src[:at[0]], asked)) {
				t.Errorf("%s installs %q, which is not the ID of a plan", name, id)
			}
		}
		if !regexp.MustCompile(`\w\.textContent = plan\.after;`).MatchString(src) {
			t.Errorf("%s does not write plan.after with textContent", name)
		}
	}
}
