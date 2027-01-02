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
		"@@":                        " @@",
		"@@ ":                       " @@",
		"@@ \t\r":                   " @@",
		"*** End of File":           " *** End of File",
	} {
		if got, ok := patchDiff(wrap(line)); !ok || got.diff != want {
			t.Errorf("%q: %q, %v, want %q", line, got.diff, ok, want)
		}
	}
	// The whole patch ends with a newline or not.
	got, ok := patchDiff(wrap("*** Add File: a\n+1\n+2") + "\n")
	if want := "@ a (new)\n+1\n+2"; !ok || got.diff != want {
		t.Errorf("%q, %v", got.diff, ok)
	}
	if got, ok := patchDiff("*** Begin Patch\n*** End Patch"); !ok || got.diff != "" {
		t.Errorf("empty patch: %q, %v", got.diff, ok)
	}
}

// Bare @@ parts and empty context lines, as Codex's own parser takes them.
func TestPatchBarePartsAndEmptyLines(t *testing.T) {
	for name, tc := range map[string]struct{ lines, want string }{
		"several parts": {
			"*** Update File: a.go\n@@\n package a\n\n-var x = 1\n+var x = 2\n@@ \n\n func f() {\n-\n+\treturn\n@@\t\n-old\n+new\n\n*** End of File",
			"@ a.go\n @@\n package a\n \n-var x = 1\n+var x = 2\n @@\n \n func f() {\n-\n+\treturn\n @@\n-old\n+new\n \n *** End of File",
		},
		"right after the header": {"*** Update File: a\n\n+1", "@ a\n \n+1"},
		"after a move":           {"*** Update File: a\n*** Move to: b\n\n+1", "@ a\n@ moved to b\n \n+1"},
		"after the end of file":  {"*** Update File: a\n+1\n*** End of File\n\n@@\n+2", "@ a\n+1\n *** End of File\n \n @@\n+2"},
		"before the next file":   {"*** Update File: a\n+1\n\n*** Add File: b\n+2", "@ a\n+1\n \n@ b (new)\n+2"},
		"a later update": {
			"*** Add File: a\n+1\n*** Update File: b\n@@\n\n+2",
			"@ a (new)\n+1\n@ b\n @@\n \n+2",
		},
	} {
		if got, ok := patchDiff(wrap(tc.lines)); !ok || got.diff != tc.want {
			t.Errorf("%s: %v\n got %q\nwant %q", name, ok, got.diff, tc.want)
		}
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
		"@@ without a space":     wrap("@@x"),
		"an empty line first":    wrap("\n+1"),
		"an empty line, no file": wrap("+1\n\n+2"),
		"empty line after add":   wrap("*** Add File: a\n+1\n\n+2"),
		"empty line after del":   wrap("*** Delete File: a\n"),
		"add after an update":    wrap("*** Update File: a\n+1\n*** Add File: b\n\n+2"),
		"delete after an update": wrap("*** Update File: a\n+1\n*** Delete File: b\n"),
		"a space before @@":      wrap("\t@@"),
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
		if got, ok := patchDiff(patch); ok || got.diff != "" {
			t.Errorf("%s: read as %q", name, got.diff)
		}
	}
}
