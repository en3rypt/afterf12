package agent

import "testing"

func TestVisible(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"plain text é 日本 🎉", "plain text é 日本 🎉"},
		{"a\nb\tc d", "a\nb\tc d"},
		{"a\rb", `a\u000Db`},
		{"\x00\x1b[31m\x7f\u0085", `\u0000\u001B[31m\u007F\u0085`},
		{"\u202E\u202D\u2066\u2069\u200E", `\u202E\u202D\u2066\u2069\u200E`}, // bidi
		{"\u200B\u200D\ufeff\u00ad", `\u200B\u200D\uFEFF\u00AD`},             // zero width
		{"\u2028\u2029", `\u2028\u2029`},
		{"\u00a0\u2003\u3000", `\u00A0\u2003\u3000`},
		{"\U000E0041", `\U000E0041`},
		{"a\xffb\xc3", `a\uFFFDb\uFFFD`},
		{"\ufffd", "\ufffd"},
		{`\u202E`, `\u202E`},
	}
	for _, tc := range cases {
		if got := visible(tc.in); got != tc.want {
			t.Errorf("visible(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
