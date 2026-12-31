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

// agentScripts are the files of the Agents view that change a file of an agent.
var agentScripts = []string{"admin/claude.js", "admin/codex.js", "admin/follow.js", "admin/usage.js"}

// A click on a switch that stands for a change to an agent's file writes nothing:
// it is stopped, and "install" stands only in the function that "Turn on" in the
// panel calls. The waiting hook alone is also taken out by writing a plan, from
// "Turn off" in the panel.
func TestRule124(t *testing.T) {
	view := readFile(t, "admin/agents.js")
	if !strings.Contains(view, "row.sw.addEventListener('click', (e) => {\n        e.preventDefault();") {
		t.Error("admin/agents.js does not stop the click on a switch that changes a file")
	}
	if strings.Contains(view, "/install") || strings.Contains(view, "api.post(") {
		t.Error("admin/agents.js asks for a change itself")
	}
	named := regexp.MustCompile(`(?:^|[^\w/.'])((?:un)?install)\b`)
	for _, name := range agentScripts {
		src := readFile(t, name)
		want := map[string]int{"function install()": 1, "onClick: install }, 'Turn on'": 1}
		writers := []string{"async function install() {"}
		if name == "admin/follow.js" {
			writers = append(writers, "async function uninstall() {")
		}
		writes := strings.Count(src, "/install'")
		for _, head := range writers {
			_, rest, found := strings.Cut(src, head)
			body, _, closed := strings.Cut(rest, "\n  }\n")
			if !found || !closed {
				t.Fatalf("%s has no %s", name, head)
			}
			writes -= strings.Count(body, "/install'")
		}
		if writes != 0 {
			t.Errorf("%s installs outside of %v", name, writers)
		}
		for text, n := range want {
			if got := strings.Count(src, text); got != n {
				t.Errorf("%s has %q %d times, want %d", name, text, got, n)
			}
		}
		installs := 0
		for _, m := range named.FindAllStringSubmatch(src, -1) {
			if m[1] == "install" {
				installs++
			}
		}
		if installs != 2 {
			t.Errorf("%s names install %d times: only the function and \"Turn on\" may", name, installs)
		}
	}
	follow := readFile(t, "admin/follow.js")
	if !strings.Contains(follow, "onClick: uninstall }, 'Turn off'") {
		t.Error("admin/follow.js does not take the hook out from \"Turn off\"")
	}
}

// What would be written is read before it is turned on: the file as it will be
// is never hidden and never folded away.
func TestAgentsKeepShown(t *testing.T) {
	shown := regexp.MustCompile(`(\w+)\.textContent = plan\.after;`)
	for _, name := range agentScripts {
		src := readFile(t, name)
		m := shown.FindStringSubmatch(src)
		if m == nil {
			t.Errorf("%s does not show plan.after", name)
			continue
		}
		made := regexp.MustCompile(`const ` + m[1] + ` = (el\('pre', \{[^}]*\}\)|code\(\));`).FindString(src)
		if made == "" || strings.Contains(made, "hidden") {
			t.Errorf("%s: %s, which holds plan.after, is no plain pre", name, m[1])
		}
		if regexp.MustCompile(`\b(` + m[1] + `|added|lines)\.hidden\b`).MatchString(src) {
			t.Errorf("%s hides %s or what is around it", name, m[1])
		}
	}
	for _, name := range append([]string{"admin/agents.js"}, agentScripts...) {
		if strings.Contains(readFile(t, name), "'details'") {
			t.Errorf("%s folds something away", name)
		}
	}
}
