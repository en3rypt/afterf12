package script

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"deck/internal/macro"
	"deck/internal/model"
)

// onlyText fails unless v holds only text, within the limits of 68.2.
func onlyText(t *testing.T, name string, v View) {
	t.Helper()
	if len(v.Lines) > 6 {
		t.Errorf("%s: %d lines", name, len(v.Lines))
	}
	for _, line := range v.Lines {
		if line == "" || !utf8.ValidString(line) || utf8.RuneCountInString(line) > 80 ||
			strings.ContainsFunc(line, func(r rune) bool {
				return r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
			}) {
			t.Errorf("%s: line %q", name, line)
		}
	}
	if v.Value != nil && (*v.Value < 0 || *v.Value > 100) {
		t.Errorf("%s: value %d", name, *v.Value)
	}
	if v.State != "" && v.State != "ok" && v.State != "bad" {
		t.Errorf("%s: state %q", name, v.State)
	}
}

func TestRule88(t *testing.T) {
	const none = math.MinInt // no bar
	x := strings.Repeat
	cases := []struct {
		name, printed string
		lines         []string
		value         int
		state         string
	}{
		{"nothing", "", []string{"Done"}, none, ""},
		{"empty lines only", "\n\n\n", []string{"Done"}, none, ""},
		{"blank lines only", "   \n\t\n", []string{"Done"}, none, ""},
		{"one line", "42%", []string{"42%"}, none, ""},
		{"two lines", "42%\nCharging", []string{"42%", "Charging"}, none, ""},
		{"six lines", "1\n2\n3\n4\n5\n6", []string{"1", "2", "3", "4", "5", "6"}, none, ""},
		{"seven lines", "1\n2\n3\n4\n5\n6\n7", []string{"1", "2", "3", "4", "5", "6"}, none, ""},
		{"empty lines left out", "\na\n\n\nb\n", []string{"a", "b"}, none, ""},
		{"spaces in front go", "  a  b", []string{"a  b"}, none, ""},
		{"a number as wc writes it", "       3", []string{"3"}, none, ""},
		{"tabs on both sides", "\t a\tb \t", []string{"a\tb"}, none, ""},
		{"80 characters after blanks", "   " + x("a", 81), []string{x("a", 80)}, none, ""},
		{"spaces at the end go", "a \t ", []string{"a"}, none, ""},
		{"markup is text", "<b onclick=x>&amp;</b>", []string{"<b onclick=x>&amp;</b>"}, none, ""},
		{"a value", "a\n@value 42", []string{"a"}, 42, ""},
		{"a value first", "@value 42\na", []string{"a"}, 42, ""},
		{"only a value", "@value 42", []string{"Done"}, 42, ""},
		{"value 0", "a\n@value 0", []string{"a"}, 0, ""},
		{"value 100", "a\n@value 100", []string{"a"}, 100, ""},
		{"a value above", "a\n@value 250", []string{"a"}, 100, ""},
		{"a value below", "a\n@value -3", []string{"a"}, 0, ""},
		{"a huge value", "a\n@value " + x("9", 400), []string{"a"}, 100, ""},
		{"a fraction down", "a\n@value 41.4", []string{"a"}, 41, ""},
		{"a fraction up", "a\n@value 41.5", []string{"a"}, 42, ""},
		{"a fraction near the end", "a\n@value 99.7", []string{"a"}, 100, ""},
		{"the last value counts", "@value 1\na\n@value 2", []string{"a"}, 2, ""},
		{"state ok", "a\n@state ok", []string{"a"}, none, "ok"},
		{"state bad", "@state bad\na", []string{"a"}, none, "bad"},
		{"the last state counts", "@state bad\na\n@state ok", []string{"a"}, none, "ok"},
		{"marks after the sixth line", "1\n2\n3\n4\n5\n6\n7\n@value 5\n@state bad", []string{"1", "2", "3", "4", "5", "6"}, 5, "bad"},
		{"marks do not count as lines", "@state ok\n1\n@value 1\n2\n3\n4\n5\n6", []string{"1", "2", "3", "4", "5", "6"}, 1, "ok"},
		{"space after a mark", "a\n@value 7 \n@state bad\t", []string{"a"}, 7, "bad"},
		{"a mark with a space in front", " @value 42", []string{"@value 42"}, none, ""},
		{"a state with a tab in front", "\t@state bad", []string{"@state bad"}, none, ""},
		{"a mark in a line", "a @value 42", []string{"a @value 42"}, none, ""},
		{"a value with a sign of percent", "@value 42%", []string{"@value 42%"}, none, ""},
		{"a value with a comma", "@value 4,5", []string{"@value 4,5"}, none, ""},
		{"a value without number", "@value\n@value x", []string{"@value", "@value x"}, none, ""},
		{"a value with two spaces", "@value  42", []string{"@value  42"}, none, ""},
		{"a value that is no plain number", "@value 1e3\n@value NaN\n@value +5\n@value .5\n@value 5.",
			[]string{"@value 1e3", "@value NaN", "@value +5", "@value .5", "@value 5."}, none, ""},
		{"a value in capitals", "@VALUE 42", []string{"@VALUE 42"}, none, ""},
		{"another state", "@state warn\n@state OK\n@state", []string{"@state warn", "@state OK", "@state"}, none, ""},
		{"more after a state", "@state ok now", []string{"@state ok now"}, none, ""},
		{"another mark", "@color red", []string{"@color red"}, none, ""},
		{"a hidden character in a mark", "@value 4\u200b2", []string{`@value 4\u200B2`}, none, ""},
		{"80 characters", x("a", 80), []string{x("a", 80)}, none, ""},
		{"81 characters", x("a", 81), []string{x("a", 80)}, none, ""},
		{"80 characters of two bytes", x("é", 100), []string{x("é", 80)}, none, ""},
		{"80 characters of four bytes", x("😀", 100), []string{x("😀", 80)}, none, ""},
		{"hidden characters count as written", x("\u202e", 20), []string{x(`\u202E`, 13) + `\u`}, none, ""},
		{"text read backwards", "rm \u202egpj.exe", []string{`rm \u202Egpj.exe`}, none, ""},
		{"a zero width space", "a\u200bb", []string{`a\u200Bb`}, none, ""},
		{"a line separator", "a\u2028b\u2029c", []string{`a\u2028b\u2029c`}, none, ""},
		{"a space that does not break", "1\u00a0000", []string{`1\u00A0000`}, none, ""},
		{"a tag character", "a\U000E0041", []string{`a\U000E0041`}, none, ""},
		{"control characters", "a\x00\x07\x1bb", []string{`a\u0000\u0007\u001Bb`}, none, ""},
		{"a tab", "a\tb", []string{"a\tb"}, none, ""},
		{"a broken character", "a\xffb", []string{`a\uFFFDb`}, none, ""},
	}
	for _, c := range cases {
		o := macro.Output{Err: []string{"@value 99", "@state bad", "only the standard output counts"}}
		if c.printed != "" {
			o.Out = strings.Split(c.printed, "\n")
		}
		v := Read(o)
		onlyText(t, c.name, v)
		value := none
		if v.Value != nil {
			value = *v.Value
		}
		if !slices.Equal(v.Lines, model.List[string](c.lines)) || value != c.value || v.State != c.state {
			t.Errorf("%s: %q, value %d, state %q", c.name, v.Lines, value, v.State)
		}
		if v.Error != "" || v.At != 0 || v.Running {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
	if len(cases) < 40 {
		t.Fatalf("%d outputs, want at least 40", len(cases))
	}

	// A run that failed gives its error and nothing it printed.
	printed := []string{"half", "@value 5", "@state ok"}
	for _, c := range []struct {
		o    macro.Output
		want string
	}{
		{macro.Output{Code: 1}, "Exit code 1"},
		{macro.Output{Code: 127}, "Exit code 127"},
		{macro.Output{Code: -1}, "Didn't work"},
		{macro.Output{TimedOut: true, Code: -1}, "Timed out"},
		{macro.Output{TimedOut: true}, "Timed out"},
		{macro.Output{Flooded: true}, "Printed too much"},
		{macro.Output{Flooded: true, TimedOut: true, Code: -1}, "Printed too much"},
	} {
		c.o.Out = printed
		v := Read(c.o)
		if v.Error != c.want || v.Lines != nil || v.Value != nil || v.State != "" {
			t.Errorf("code %s: %+v", strconv.Itoa(c.o.Code), v)
		}
	}
}
