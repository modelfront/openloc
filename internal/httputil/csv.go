package httputil

import "strings"

// CSVText stops a spreadsheet from running text as a formula: a cell
// starting with = + - @ tab or CR gets a leading apostrophe.
func CSVText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
