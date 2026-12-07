package utils

import (
	"fmt"
	"unicode/utf8"
)

// Truncate cuts a text that has more than n characters. The result has n characters, and
// the last three are dots.
func Truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	n = max(n, 0)
	dots := "..."[:min(n, 3)]
	return string([]rune(s)[:n-len(dots)]) + dots
}

func Center(s string, n int) string {
	r := []rune(s)
	l := len(r)
	if l >= n {
		return s
	}

	n += len(s) - l

	left := (n + l) / 2
	right := n - l - left - 1

	return fmt.Sprintf("%*s%*s", left, string(s), right, "")
}
