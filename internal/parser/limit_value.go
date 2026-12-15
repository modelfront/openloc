package parser

import (
	"math"
	"regexp"
	"strconv"
)

// limitValueRe matches a character limit as a file writes it: a whole number,
// with only zeros after a decimal point ("30.0", as Excel shows a cell whose
// format has decimals). Thousands separators are not read: "1,000" could be 1
// in a decimal-comma format.
var limitValueRe = regexp.MustCompile(`^(\d{1,10})(?:\.0+)?$`)

// limitValue reads a character limit from trimmed text: a whole number from 1
// to the largest a segment stores, else 0, which is no limit. It never fails:
// text, an empty value, zero, a negative or a fraction is no limit.
func limitValue(s string) int {
	m := limitValueRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n > math.MaxInt32 {
		return 0
	}
	return int(n)
}
