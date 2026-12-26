package codex

import "testing"

// wrap puts the marks of a patch around the lines.
func wrap(lines string) string { return "*** Begin Patch\n" + lines + "\n*** End Patch" }

func TestPatchLines(t *testing.T) {
	for line, want := range map[string]string{
		"*** Update File: src/a.ts": "@ src/a.ts",
		"*** Add File: a b.txt":     "@ a b.txt (new)",
		"*** Delete File: old":      "@ old (deleted)",
		"*** Move to: new/name":     "@ moved to new/name",
		"+added":                    "+added",
		"+":                         "+",
		"+*** End Patch":            "+*** End Patch",
		"-removed":                  "-removed",
		"-":                         "-",
		" kept":                     " kept",
		" ":                         " ",
		" @ not a header":           " @ not a header",
		"@@ func main() {":          " @@ func main() {",
		"@@ ":                       " @@ ",
		"*** End of File":           " *** End of File",
	} {
		if got, ok := patchDiff(wrap(line)); !ok || got != want {
			t.Errorf("%q: %q, %v, want %q", line, got, ok, want)
		}
	}
	// The whole patch ends with a newline or not.
	got, ok := patchDiff(wrap("*** Add File: a\n+1\n+2") + "\n")
	if want := "@ a (new)\n+1\n+2"; !ok || got != want {
		t.Errorf("%q, %v", got, ok)
	}
	if got, ok := patchDiff("*** Begin Patch\n*** End Patch"); !ok || got != "" {
		t.Errorf("empty patch: %q, %v", got, ok)
	}
}

func TestBrokenPatches(t *testing.T) {
	for name, patch := range map[string]string{
		"nothing":                "",
		"one mark":               "*** Begin Patch",
		"no begin":               "*** Add File: a\n+1\n*** End Patch",
		"no end":                 "*** Begin Patch\n*** Add File: a\n+1",
		"text before":            "apply_patch <<EOF\n" + wrap("+1"),
		"text after":             wrap("+1") + "\nrm -rf /",
		"an empty line after":    wrap("+1") + "\n\n",
		"windows line ends":      "*** Begin Patch\r\n+1\r\n*** End Patch\r\n",
		"a space after the mark": "*** Begin Patch \n+1\n*** End Patch",
		"a bare @@":              wrap("*** Update File: a\n@@\n-1\n+2"),
		"@@ without a space":     wrap("@@x"),
		"an empty line":          wrap("*** Update File: a\n-1\n\n+2"),
		"plain text":             wrap("*** Add File: a\n+1\nrm -rf /"),
		"an unknown mark":        wrap("*** Environment ID: remote\n*** Add File: a"),
		"a second begin":         wrap("*** Begin Patch"),
		"an end in the middle":   wrap("*** End Patch\n+1"),
		"no file name":           wrap("*** Add File: \n+1"),
		"no name to move to":     wrap("*** Move to: "),
		"a mark without a colon": wrap("*** Delete File a"),
		"a longer end of file":   wrap("*** End of File now"),
		"a tab":                  wrap("\t+1"),
	} {
		if got, ok := patchDiff(patch); ok || got != "" {
			t.Errorf("%s: read as %q", name, got)
		}
	}
}
