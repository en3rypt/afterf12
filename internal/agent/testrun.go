package agent

import (
	"regexp"
	"slices"
	"strings"
)

// The rules of the last test run (spec 48.4). A test command counts only if it
// is one plain command, so that the exit code is known to be its own. The
// command and its output go no further than these functions.

const toolBash = "Bash"

// testCommands lists the words a test command begins with and the name shown
// for it. Those of the JavaScript package managers are in packageTest.
var testCommands = []struct{ begins, name string }{
	{"go test", "go test"},
	{"npx jest", "jest"}, {"jest", "jest"},
	{"npx vitest", "vitest"}, {"vitest", "vitest"},
	{"npx playwright test", "playwright"}, {"playwright test", "playwright"},
	{"pytest", "pytest"}, {"python -m pytest", "pytest"}, {"python3 -m pytest", "pytest"},
	{"cargo test", "cargo test"}, {"cargo nextest run", "cargo test"},
	{"make test", "make test"}, {"make check", "make check"},
	{"swift test", "swift test"}, {"dotnet test", "dotnet test"}, {"deno test", "deno test"}, {"mix test", "mix test"},
	{"mvn test", "mvn test"}, {"mvn verify", "mvn test"},
	{"./gradlew test", "gradle test"}, {"gradle test", "gradle test"},
	{"rspec", "rspec"}, {"bundle exec rspec", "rspec"}, {"phpunit", "phpunit"}, {"ctest", "ctest"},
}

var (
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	exitCode   = regexp.MustCompile(`^Exit code [0-9]+$`)
)

// NamedTest returns the name to show for a call of tool that runs command, and
// whether it is a test command at all. One run in the background is none: its
// result is not known when the call ends.
func NamedTest(tool, command string, background bool) (string, bool) {
	words, ok := simpleCommand(command)
	if tool != toolBash || background || !ok {
		return "", false
	}
	if name, ok := packageTest(words); ok {
		return name, true
	}
	for _, t := range testCommands {
		if begins(words, t.begins) {
			return t.name, true
		}
	}
	return "", false
}

// PassedTest is the result of the test command name after a call that
// succeeded. It is nil if the call was interrupted.
func PassedTest(name string, interrupted bool) *TestRun {
	if interrupted {
		return nil
	}
	return &TestRun{Name: name, OK: true}
}

// FailedTest is the result of the test command name after a call that failed
// with message. It is nil unless the message starts with the exit code: without
// one, the tests may never have run.
func FailedTest(name string, interrupted bool, message string) *TestRun {
	first, _, _ := strings.Cut(message, "\n")
	if interrupted || !exitCode.MatchString(strings.TrimSuffix(first, "\r")) {
		return nil
	}
	return &TestRun{Name: name}
}

// Pushes reports whether a call of tool that runs command is one plain
// "git push" or "gh pr" command.
func Pushes(tool, command string) bool {
	words, ok := simpleCommand(command)
	return tool == toolBash && ok && (begins(words, "git push") || begins(words, "gh pr"))
}

// packageTest names a test script run by a JavaScript package manager.
func packageTest(words []string) (string, bool) {
	if len(words) < 2 || !slices.Contains([]string{"npm", "pnpm", "yarn", "bun"}, words[0]) {
		return "", false
	}
	script := len(words) > 2 && words[1] == "run" && (words[2] == "test" || strings.HasPrefix(words[2], "test:"))
	return words[0] + " test", words[1] == "test" || script
}

// begins reports whether words starts with the words of start.
func begins(words []string, start string) bool {
	want := strings.Fields(start)
	return len(words) >= len(want) && slices.Equal(words[:len(want)], want)
}

// simpleCommand returns the words of command if it is one simple command, as
// written, quotes and all. One leading "cd <path> &&", leading NAME=value and a
// last "2>&1" are allowed and left out. Every other operator, redirection,
// substitution, bracket, comment or line break refuses the command, also inside
// quotes: a command that is refused only costs a result that isn't shown.
func simpleCommand(command string) ([]string, bool) {
	if strings.ContainsAny(command, "\n\r") {
		return nil, false
	}
	words, ok := shellWords(command)
	if !ok {
		return nil, false
	}
	if n := len(words); n > 0 && words[n-1] == "2>&1" {
		words = words[:n-1]
	}
	if len(words) > 3 && words[0] == "cd" && words[2] == "&&" {
		if !plainWord(words[1]) {
			return nil, false
		}
		words = words[3:]
	}
	if slices.ContainsFunc(words, func(w string) bool { return !plainWord(w) }) {
		return nil, false
	}
	for len(words) > 0 && assignment.MatchString(words[0]) {
		words = words[1:]
	}
	return words, len(words) > 0
}

// plainWord reports whether a word holds nothing that makes the shell do more
// than run one command. "$(" is refused by its bracket.
func plainWord(word string) bool {
	return !strings.ContainsAny(word, "|;&<>`()[]{}") && !strings.HasPrefix(word, "#")
}

// shellWords splits a line at the spaces and tabs that are neither quoted nor
// escaped. It reports false if a quote or an escape is left open.
func shellWords(line string) ([]string, bool) {
	var words []string
	start := -1 // of the word being read
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote == 0 && (c == ' ' || c == '\t') {
			if start >= 0 {
				words, start = append(words, line[start:i]), -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case c == '\\' && quote != '\'':
			if i++; i == len(line) {
				return nil, false
			}
		case c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		}
	}
	if start >= 0 {
		words = append(words, line[start:])
	}
	return words, quote == 0
}
