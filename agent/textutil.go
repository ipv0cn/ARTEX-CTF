package agent

import "unicode/utf8"

// cutRunes truncates s to at most n BYTES without splitting a multi-byte rune.
func cutRunes(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
