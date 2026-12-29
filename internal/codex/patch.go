package codex

import (
	"strings"
	"unicode"

	"deck/internal/agent"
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

// patchHeaders are the lines that name a file, and how the diff names it.
var patchHeaders = []struct{ mark, before, after string }{
	{patchUpdate, "@ ", ""},
	{patchAdd, "@ ", " (new)"},
	{patchDelete, "@ ", " (deleted)"},
	{"*** Move to: ", "@ moved to ", ""},
}

// patchDiff shows a patch as a diff. It reports false if a mark is missing or
// any line is of no kind it knows, so that no part of a patch is left out or
// shown as something else.
func patchDiff(patch string) (string, bool) {
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	if len(lines) < 2 || lines[0] != patchBegin || lines[len(lines)-1] != patchEnd {
		return "", false
	}
	var out []string
	update := false // inside an Update File section
	for _, line := range lines[1 : len(lines)-1] {
		// Only there may an empty context line come without its space.
		if line == "" && update {
			line = " "
		}
		shown, ok := patchLine(line)
		if !ok {
			return "", false
		}
		switch {
		case strings.HasPrefix(line, patchUpdate):
			update = true
		case strings.HasPrefix(line, patchAdd), strings.HasPrefix(line, patchDelete):
			update = false
		}
		out = append(out, shown)
	}
	return strings.Join(out, "\n"), true
}

// patchLine shows one line between the marks of a patch.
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
	for _, h := range patchHeaders {
		if name, ok := strings.CutPrefix(line, h.mark); ok && name != "" {
			return h.before + agent.OneLine(name) + h.after, true
		}
	}
	return "", false
}
