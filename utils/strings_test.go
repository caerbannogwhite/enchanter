package utils

import "testing"

// Truncate counts characters, not bytes. A width below 3 was a crash.
func Test_Truncate(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
		want string
	}{
		{"", 0, ""}, {"abc", 3, "abc"}, {"abcd", 4, "abcd"}, {"abcde", 4, "a..."}, {"abcd", 3, "..."}, {"abcd", 2, ".."}, {"abcd", 0, ""}, {"abcd", -1, ""},
		{"éèàù", 4, "éèàù"}, {"éèàùì", 4, "é..."}, {"日本語のテキスト", 8, "日本語のテキスト"}, {"日本語のテキスト", 7, "日本語の..."},
	} {
		if got := Truncate(c.text, c.n); got != c.want {
			t.Errorf("Truncate(%q, %d): expected %q, got %q", c.text, c.n, c.want, got)
		}
	}
}
