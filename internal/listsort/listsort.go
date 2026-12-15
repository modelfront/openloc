// Package listsort orders a paged list by keys the client picks, with keyset
// paging on that order: the server builds the ORDER BY, the condition for the
// rows after the cursor, and the opaque cursor itself from a registry of
// constant SQL parts, so nothing in the query comes from the client.
package listsort

import (
	"strconv"
	"strings"

	"openloc/internal/httputil"
)

// Level is one level of a list's order: a sort key, and whether it runs in
// reverse.
type Level struct {
	Key  string
	Desc bool
}

// Part is one compared column of a sort key, read from rows of type R. Expr is
// SQL with one %s, applied both to the row's Column and to the cursor's value,
// so both are compared by the same expression. Cast is the cursor parameter's
// type: text, bigint or timestamptz. Value reads the part's raw value from a
// row, for the next page's cursor; it may be nil for text, and for the other
// types only when Nullable. A Fixed part always runs ascending, whatever its
// level's direction (it keeps rows without a value last both ways).
type Part[R any] struct {
	Expr, Column, Cast string
	Value              func(R) any
	Nullable, Fixed    bool
}

// Ordered is a part in the direction the list runs it.
type Ordered[R any] struct {
	Part[R]
	Desc bool
}

// Parse reads a list's sort parameter: up to maxLevels keys, comma-separated,
// each ascending or, with a leading "-", descending. known says which keys
// the list sorts by. Empty is no level. Errors are client errors.
func Parse(raw string, maxLevels int, known func(key string) bool) ([]Level, error) {
	if raw == "" {
		return nil, nil
	}
	fields := strings.Split(raw, ",")
	if len(fields) > maxLevels {
		if maxLevels == 1 {
			return nil, httputil.NewClientError("Sort by one key.")
		}
		return nil, httputil.NewClientError("Sort by at most " + strconv.Itoa(maxLevels) + " keys.")
	}
	levels := make([]Level, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		l := Level{Key: strings.TrimPrefix(f, "-"), Desc: strings.HasPrefix(f, "-")}
		if !known(l.Key) {
			return nil, httputil.NewClientError("Unknown sort key: " + f)
		}
		if seen[l.Key] {
			return nil, httputil.NewClientError("Sort by each key once: " + l.Key)
		}
		seen[l.Key] = true
		levels = append(levels, l)
	}
	return levels, nil
}

// Order is the full order of a list: each level's parts in the level's
// direction, then the tie-breakers, which give each row one place. parts maps
// a key Parse accepted to its parts.
func Order[R any](levels []Level, parts func(key string) []Part[R], tieBreakers ...Ordered[R]) []Ordered[R] {
	var out []Ordered[R]
	for _, l := range levels {
		for _, p := range parts(l.Key) {
			out = append(out, Ordered[R]{p, l.Desc && !p.Fixed})
		}
	}
	return append(out, tieBreakers...)
}

// Signature names an order within scope, so a cursor made for one order is
// refused by another.
func Signature(scope string, levels []Level) string {
	keys := make([]string, len(levels))
	for i, l := range levels {
		keys[i] = l.Key
		if l.Desc {
			keys[i] = "-" + l.Key
		}
	}
	return scope + ":" + strings.Join(keys, ",")
}

// Rank is a part expression that orders a text column by its place in order;
// a value missing from order sorts at missing.
func Rank(order []string, missing int) string {
	quoted := make([]string, len(order))
	for i, v := range order {
		quoted[i] = "'" + v + "'"
	}
	return "COALESCE(array_position(ARRAY[" + strings.Join(quoted, ",") + "]::text[], %s), " + strconv.Itoa(missing) + ")"
}
