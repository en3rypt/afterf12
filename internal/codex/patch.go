package codex

import (
	"strings"
	"unicode"

	"deck/internal/agent"
	"deck/internal/model"
)

// The marks around a patch of apply_patch.
const (
	patchBegin = "*** Begin Patch"
	patchEnd   = "*** End Patch"
)

// The headers that start a section, one for each file of a patch.
const (
	patchUpdate = "*** Update File: "
	patchAdd    = "*** Add File: "
	patchDelete = "*** Delete File: "
)

// patchHeaders are the lines that name a file, how the diff names it and what
// happens to it.
var patchHeaders = []struct{ mark, before, after, word string }{
	{patchUpdate, "@ ", "", model.FileUpdated},
	{patchAdd, "@ ", " (new)", model.FileNew},
	{patchDelete, "@ ", " (deleted)", model.FileDeleted},
	{"*** Move to: ", "@ moved to ", "", model.FileMoved},
}

// patched is a patch as the phone shows it.
type patched struct {
	diff    string
	words   []string // of the lines that name a file, as model.Approval.Files
	written []int    // places in diff where a character of a name is written out
	files   int      // how many are changed; one that is moved counts once
}

// patchDiff shows a patch as a diff. It reports false if a mark is missing or
// any line is of no kind it knows, so that no part of a patch is left out or
// shown as something else.
func patchDiff(patch string) (patched, bool) {
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	if len(lines) < 2 || lines[0] != patchBegin || lines[len(lines)-1] != patchEnd {
		return patched{}, false
	}
	var p patched
	var out []string
	size := 0 // of the diff before the line at hand
	changed := map[string]bool{}
	update := false // inside an Update File section
	for _, line := range lines[1 : len(lines)-1] {
		// Only there may an empty context line come without its space.
		if line == "" && update {
			line = " "
		}
		shown, ok := patchLine(line)
		for _, h := range patchHeaders {
			name, found := strings.CutPrefix(line, h.mark)
			if !found || name == "" {
				continue
			}
			one, at := agent.OneLineAt(name)
			for _, i := range at {
				p.written = append(p.written, size+len(h.before)+i)
			}
			shown, ok = h.before+one+h.after, true
			p.words = append(p.words, h.word)
			if h.word != model.FileMoved {
				changed[name] = true
			}
			break
		}
		if !ok {
			return patched{}, false
		}
		switch {
		case strings.HasPrefix(line, patchUpdate):
			update = true
		case strings.HasPrefix(line, patchAdd), strings.HasPrefix(line, patchDelete):
			update = false
		}
		out = append(out, shown)
		size += len(shown) + 1
	}
	p.diff, p.files = strings.Join(out, "\n"), len(changed)
	return p, true
}

// patchLine shows a line between the marks of a patch that names no file.
func patchLine(line string) (string, bool) {
	switch {
	case line == "":
		return "", false
	case line[0] == '+' || line[0] == '-' || line[0] == ' ':
		return line, true
	case strings.TrimRightFunc(line, unicode.IsSpace) == "@@":
		return " @@", true
	case strings.HasPrefix(line, "@@ ") || line == "*** End of File":
		return " " + line, true
	}
	return "", false
}
