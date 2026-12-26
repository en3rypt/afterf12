package claude

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The rules for tier tap. Whatever they do not allow needs a hold.

var (
	plainToken  = regexp.MustCompile(`^[A-Za-z0-9_./:@=,+%-]+$`)
	numberFlag  = regexp.MustCompile(`^-[0-9]+$`)
	listFlags   = []string{"-l", "-a", "-la", "-n"}
	gitFlags    = []string{"--stat", "--cached", "--staged", "--oneline", "--name-only", "--name-status", "--short", "-s", "-b", "-p"}
	branchFlags = []string{"-a", "-v", "-vv", "--show-current"}
	goTestFlags = []string{"-v", "-race", "-short"}
	goPackages  = []string{"test", "vet", "build"} // go commands that take package patterns
	// A pattern such as ./internal/..., which the rules for a token refuse.
	goPattern    = regexp.MustCompile(`^(\./)?([A-Za-z0-9_-][A-Za-z0-9_.-]*/)*\.\.\.$`)
	searchTokens = regexp.MustCompile(`^[A-Za-z0-9_*?/.{},@+-]+$`)
)

// safeCommand reports whether a Bash command run in cwd is on the allow-list.
func safeCommand(cwd, command string) bool {
	tokens := strings.Split(command, " ")
	patterns := len(tokens) > 1 && tokens[0] == "go" && slices.Contains(goPackages, tokens[1])
	for i, t := range tokens {
		if patterns && i > 1 && goPattern.MatchString(t) && !strings.Contains(t, "../") {
			continue
		}
		if !plainToken.MatchString(t) || strings.HasPrefix(t, "/") || strings.Contains(t, "..") {
			return false
		}
		for seg := range strings.SplitSeq(t, "/") {
			if seg != "." && strings.HasPrefix(seg, ".") {
				return false
			}
		}
	}

	name, args := tokens[0], tokens[1:]
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch name {
	case "pwd", "ls", "cat", "head", "tail", "wc":
		return all(args, func(a string) bool {
			if isName(a) {
				// A name may be a link that leads elsewhere.
				return name == "pwd" || safePath(cwd, a)
			}
			return slices.Contains(listFlags, a) || numberFlag.MatchString(a)
		})
	case "git":
		switch sub {
		case "status", "diff", "log", "show":
			return all(args[1:], func(a string) bool {
				return isName(a) || slices.Contains(gitFlags, a) || numberFlag.MatchString(a)
			})
		case "branch":
			return all(args[1:], func(a string) bool { return slices.Contains(branchFlags, a) })
		}
	case "npm", "pnpm", "yarn", "bun":
		switch {
		case len(args) == 1:
			return sub == "test"
		case len(args) == 2 && sub == "run":
			return slices.Contains([]string{"test", "lint", "build", "typecheck"}, args[1])
		}
	case "go":
		switch sub {
		case "vet", "build":
			return all(args[1:], isName)
		case "test":
			return all(args[1:], func(a string) bool {
				return isName(a) || slices.Contains(goTestFlags, a) ||
					strings.HasPrefix(a, "-run=") || strings.HasPrefix(a, "-count=")
			})
		}
	case "cargo":
		switch sub {
		case "test", "check", "build":
			return all(args[1:], isName)
		}
	case "pytest":
		return all(args, isName)
	case "make":
		return len(args) == 1 && sub == "test"
	}
	return false
}

// isName reports whether an argument is a plain name, not a flag.
func isName(arg string) bool { return !strings.HasPrefix(arg, "-") }

func all(args []string, ok func(string) bool) bool {
	return !slices.ContainsFunc(args, func(a string) bool { return !ok(a) })
}

// optionalPathSafe reports whether the named field is absent or a safe path.
func optionalPathSafe(cwd string, fields toolInput, name string) bool {
	if _, present := fields[name]; !present {
		return true
	}
	path, ok := fields.str(name)
	return ok && safePath(cwd, path)
}

// searchPatternSafe reports whether the files a Glob or Grep call selects by
// pattern stay inside the searched folder and out of hidden ones. Grep's
// pattern is the text searched for and is not checked.
func searchPatternSafe(tool string, fields toolInput) bool {
	name := "pattern"
	if tool == "Grep" {
		name = "glob"
		if _, present := fields[name]; !present {
			return true
		}
	}
	pattern, ok := fields.str(name)
	if !ok || !searchTokens.MatchString(pattern) || strings.HasPrefix(pattern, "/") || strings.Contains(pattern, "..") {
		return false
	}
	pieces := strings.FieldsFunc(pattern, func(r rune) bool { return strings.ContainsRune("/{,}", r) })
	return !slices.ContainsFunc(pieces, func(p string) bool { return strings.HasPrefix(p, ".") })
}

// safePath reports whether path is inside cwd, after cleaning it and resolving
// its links, with no segment that starts with a dot.
func safePath(cwd, path string) bool {
	if !filepath.IsAbs(cwd) || path == "" {
		return false
	}
	// Cleaning would hide ".." behind a link.
	if slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..") {
		return false
	}
	cwd = filepath.Clean(cwd)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	path = filepath.Clean(path)
	if path == cwd {
		return true
	}
	// A dot segment counts as written too, even if a link leads elsewhere.
	if rel, ok := relInside(cwd, path); ok && hasDotSegment(rel) {
		return false
	}
	root, ok := resolveDir(cwd)
	if !ok {
		return false
	}
	parent, ok := resolveDir(filepath.Dir(path))
	if !ok {
		return false
	}
	rel, ok := relInside(root, filepath.Join(parent, filepath.Base(path)))
	if !ok || hasDotSegment(rel) {
		return false
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	// The path is itself a link: what it leads to must pass as well.
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, ok = relInside(root, target)
	return ok && !hasDotSegment(rel)
}

func relInside(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	return rel, rel != ".." && !strings.HasPrefix(rel, "../")
}

func hasDotSegment(rel string) bool {
	if rel == "." {
		return false
	}
	return slices.ContainsFunc(strings.Split(rel, "/"), func(s string) bool { return strings.HasPrefix(s, ".") })
}

// resolveDir resolves the links in dir. Folders that do not exist yet are kept
// as written; a link that leads nowhere is refused.
func resolveDir(dir string) (string, bool) {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved, true
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return "", false
	}
	resolved, ok := resolveDir(parent)
	return filepath.Join(resolved, filepath.Base(dir)), ok
}
