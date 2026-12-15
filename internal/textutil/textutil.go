// Package textutil holds small string helpers shared across packages.
package textutil

// ClipRunes cuts s to at most n runes, never inside a character.
func ClipRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
