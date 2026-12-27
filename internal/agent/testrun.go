package agent

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The rules of the last test run (spec 48.4 and 52.3). A test command counts
// only if it is one plain command, so that the exit code is known to be its
// own. The command and its output go no further than these functions.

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

// The words with which a test command runs no test: the first list holds for
// every command, the second for the command of that name. A word counts alone
// or followed by "=".
var (
	noTestWords = []string{
		"-h", "--help", "--version", "--list", "--list-tests", "--listTests",
		"--collect-only", "--co", "--no-run", "--dry-run", "--show-only", "--showConfig",
	}
	noMakeWords   = []string{"-n", "--just-print", "--recon", "-q", "--question", "-t", "--touch"}
	noTestWordsOf = map[string][]string{
		"go test":     {"-c", "-list", "-n"},
		"make test":   noMakeWords,
		"make check":  noMakeWords,
		"mvn test":    {"-DskipTests", "-Dmaven.test.skip"},
		"gradle test": {"-m"},
		"ctest":       {"-N"},
		"dotnet test": {"-t"},
		"vitest":      {"list"},
	}
)

var (
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	exitCode   = regexp.MustCompile(`^Exit code ([0-9]+)$`)
	// A command that pushes or changes a pull request, anywhere in the line.
	pushCommand = regexp.MustCompile(`(?:^|[^\w.-])(?:git(?:\s+-C\s+\S+)?\s+push|gh\s+pr\s+(?:create|ready|merge|close|reopen|edit|review))\b`)
)

// NamedTest returns the name to show for a call of tool that runs command, and
// whether it is a test command at all. One run in the background is none: its
// result is not known when the call ends. Neither is one told to run no test.
func NamedTest(tool, command string, background bool) (string, bool) {
	words, ok := simpleCommand(command)
	if tool != toolBash || background || !ok {
		return "", false
	}
	name, rest, ok := testName(words)
	if !ok || slices.ContainsFunc(rest, func(word string) bool {
		word, _, _ = strings.Cut(word, "=")
		return slices.Contains(noTestWords, word) || slices.Contains(noTestWordsOf[name], word)
	}) {
		return "", false
	}
	return name, true
}

// testName names the test command that words begins with and returns the words
// after that beginning.
func testName(words []string) (name string, rest []string, ok bool) {
	if name, rest, ok = packageTest(words); ok {
		return name, rest, true
	}
	for _, t := range testCommands {
		if begins(words, t.begins) {
			return t.name, words[len(strings.Fields(t.begins)):], true
		}
	}
	return "", nil, false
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
// one, the tests may never have run. From 126 up the code says that they did
// not fail: not executable, not found, or ended by a signal.
func FailedTest(name string, interrupted bool, message string) *TestRun {
	first, _, _ := strings.Cut(message, "\n")
	match := exitCode.FindStringSubmatch(strings.TrimSuffix(first, "\r"))
	if interrupted || match == nil {
		return nil
	}
	if code, err := strconv.Atoi(match[1]); err != nil || code >= 126 {
		return nil
	}
	return &TestRun{Name: name}
}

// Pushes reports whether a call of tool that runs command seems to push or to
// change a pull request. It need not be a simple command: a wrong hit only costs
// one question to GitHub.
func Pushes(tool, command string) bool {
	return tool == toolBash && pushCommand.MatchString(command)
}

// packageTest names a test script run by a JavaScript package manager and
// returns the words after it.
func packageTest(words []string) (name string, rest []string, ok bool) {
	if len(words) < 2 || !slices.Contains([]string{"npm", "pnpm", "yarn", "bun"}, words[0]) {
		return "", nil, false
	}
	name = words[0] + " test"
	switch {
	case words[1] == "test":
		return name, words[2:], true
	case len(words) > 2 && words[1] == "run" && (words[2] == "test" || strings.HasPrefix(words[2], "test:")):
		return name, words[3:], true
	}
	return "", nil, false
}

// begins reports whether words starts with the words of start.
func begins(words []string, start string) bool {
	want := strings.Fields(start)
	return len(words) >= len(want) && slices.Equal(words[:len(want)], want)
}

// simpleCommand returns the words of command if it is one simple command, as
// written, quotes and all. One leading "cd <path> &&", leading NAME=value and a
// last "2>&1" are allowed and left out. Anything else that the shell would act
// on refuses the command, and so does a line break anywhere.
func simpleCommand(command string) ([]string, bool) {
	if strings.ContainsAny(command, "\n\r") {
		return nil, false
	}
	words, acts, ok := shellWords(command)
	if !ok {
		return nil, false
	}
	if n := len(words); n > 0 && words[n-1] == "2>&1" {
		words, acts = words[:n-1], acts[:n-1]
	}
	if len(words) > 3 && words[0] == "cd" && words[2] == "&&" {
		if acts[1] {
			return nil, false
		}
		words, acts = words[3:], acts[3:]
	}
	if slices.Contains(acts, true) {
		return nil, false
	}
	for len(words) > 0 && assignment.MatchString(words[0]) {
		words = words[1:]
	}
	return words, len(words) > 0
}

// shellWords splits a line at the spaces and tabs that are neither quoted nor
// escaped. acts[i] reports whether the shell would do more with words[i] than
// pass it on: for an operator, redirection, bracket, backtick or comment
// outside quotes, and for a backtick or "$(" inside "…". Nothing counts inside
// '…' or after "\". $'…' counts as a whole, as its escapes aren't read here.
// ok is false if a quote or an escape is left open.
func shellWords(line string) (words []string, acts []bool, ok bool) {
	start := -1 // of the word being read
	var act bool
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote == 0 && (c == ' ' || c == '\t') {
			if start >= 0 {
				words, acts, start = append(words, line[start:i]), append(acts, act), -1
			}
			continue
		}
		if start < 0 {
			start, act = i, c == '#'
		}
		switch {
		case c == '\\' && quote != '\'':
			if i++; i == len(line) {
				return nil, nil, false
			}
		case c == quote:
			quote = 0
		case quote == '\'':
		case c == '`' || c == '$' && strings.HasPrefix(line[i+1:], "("):
			act = true
		case quote != 0:
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte("|;&<>()[]{}", c) >= 0 || c == '$' && strings.HasPrefix(line[i+1:], "'"):
			act = true
		}
	}
	if start >= 0 {
		words, acts = append(words, line[start:]), append(acts, act)
	}
	return words, acts, quote == 0
}
