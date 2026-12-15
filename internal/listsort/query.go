package listsort

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// SQL is base with the rows after the cursor (when withCursor), the order and
// LIMIT @row_limit. The cursor's values are the parameters @c0, @c1, … in
// order's order. When every column runs in one direction the condition is a
// row comparison, which an index on those columns can serve; else it is the
// expanded form.
func SQL[R any](base string, order []Ordered[R], withCursor bool) string {
	cols := make([]string, len(order))
	curs := make([]string, len(order))
	by := make([]string, len(order))
	uniform := true
	for i, p := range order {
		cols[i] = fmt.Sprintf(p.Expr, p.Column)
		curs[i] = fmt.Sprintf(p.Expr, "@c"+strconv.Itoa(i)+"::"+p.Cast)
		by[i] = cols[i] + direction(p.Desc, " DESC", " ASC")
		uniform = uniform && p.Desc == order[0].Desc
	}
	var b strings.Builder
	b.WriteString(base)
	if withCursor {
		b.WriteString("\n  AND (")
		if uniform {
			b.WriteString("(" + strings.Join(cols, ", ") + ") " + direction(order[0].Desc, "<", ">") + " (" + strings.Join(curs, ", ") + ")")
		} else {
			alts := make([]string, len(order))
			for i, p := range order {
				terms := make([]string, 0, i+1)
				for j := 0; j < i; j++ {
					terms = append(terms, cols[j]+" = "+curs[j])
				}
				terms = append(terms, cols[i]+direction(p.Desc, " < ", " > ")+curs[i])
				alts[i] = "(" + strings.Join(terms, " AND ") + ")"
			}
			b.WriteString(strings.Join(alts, "\n       OR "))
		}
		b.WriteString(")")
	}
	b.WriteString("\nORDER BY " + strings.Join(by, ", ") + "\nLIMIT @row_limit")
	return b.String()
}

func direction(desc bool, ifDesc, ifAsc string) string {
	if desc {
		return ifDesc
	}
	return ifAsc
}

// Querier runs a query; *pgxpool.Pool and pgx.Tx are both one.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Page runs one page of a list: up to limit rows of base after cursor in
// order, scanned with scan, and the cursor of the next page ("" when there is
// none). args holds base's parameters; Page adds the cursor's and the limit.
// sig is the order's Signature. A bad cursor is a client error.
func Page[R any](ctx context.Context, q Querier, base string, args pgx.NamedArgs, order []Ordered[R], sig, cursor string, limit int32, scan pgx.RowToFunc[R]) ([]R, string, error) {
	after, err := DecodeCursor(cursor, sig, order)
	if err != nil {
		return nil, "", err
	}
	for i, v := range after {
		args["c"+strconv.Itoa(i)] = v
	}
	args["row_limit"] = limit + 1
	rows, err := q.Query(ctx, SQL(base, order, after != nil), args)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, "", err
	}
	if int32(len(out)) <= limit {
		return out, "", nil
	}
	out = out[:limit]
	next, err := EncodeCursor(sig, order, out[len(out)-1])
	if err != nil {
		return nil, "", err
	}
	return out, next, nil
}
