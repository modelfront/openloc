package metrics

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/logging"
)

// queryTimeout bounds a single metric query. Aggregates over indexed
// tenant-scoped joins should run in milliseconds; hitting this means a
// degenerate plan, and the chat turn should fail fast rather than hang.
const queryTimeout = 5 * time.Second

// Run compiles and executes a metrics request for one tenant.
//
// When the result would exceed the caller's row budget AND the request has a
// time grain, the grain is WIDENED and the query re-run: 366 daily buckets
// across 3 engines is 1098 rows, the same question weekly is 159. Re-running at
// a wider grain is correct by construction — SUM and AVG over a week are
// computed from that week's rows — where folding rows afterwards would have to
// know which value columns are additive, and would be wrong for averages.
//
// Widening costs a second round trip only when the first attempt overflows. It
// is a retry rather than a calculation because the row count depends on the
// CARDINALITY of the other dimensions (how many engines, customers), which is
// not knowable without asking.
func Run(ctx context.Context, pool *pgxpool.Pool, tenantID int64, req Request) (*Result, error) {
	return run(ctx, pool, Scope{TenantID: tenantID}, req)
}

// run holds ONE metric-query slot for the whole chart: the first query, any
// wider grains and the fold. Taking a fresh slot per query would let a chart
// that already did work wait behind charts that have not started, and give up
// half done when the slots are busy.
func run(ctx context.Context, pool *pgxpool.Pool, scope Scope, req Request) (*Result, error) {
	// A definition that cannot compile says so without waiting for a slot.
	if _, err := compile(scope, req); err != nil {
		return nil, err
	}
	var res *Result
	err := withSlot(ctx, pool, func() error {
		var err error
		res, err = runAttempts(ctx, pool, scope, req)
		return err
	})
	return res, err
}

func runAttempts(ctx context.Context, pool *pgxpool.Pool, scope Scope, req Request) (*Result, error) {
	grains := widerGrains(req)
	for i, g := range grains {
		attempt := req
		if g != "" {
			attempt = withGrain(req, g)
		}
		res, err := runOnce(ctx, pool, scope, attempt)
		if err != nil {
			return nil, err
		}
		res.Grain = g
		if len(res.Rows) <= req.budget() {
			return res, nil
		}
		if i < len(grains)-1 {
			continue // a wider bucket is still available
		}
		// Out of grains. A single categorical dimension can still be folded:
		// keep the biggest values and aggregate the rest into one Other row, so
		// the total survives instead of the tail being dropped.
		folded, err := foldCategorical(ctx, pool, scope, attempt)
		if err != nil {
			return nil, err
		}
		if folded != nil {
			folded.Grain = g
			return folded, nil
		}
		res.Rows = res.Rows[:req.budget()]
		res.Truncated = true
		return res, nil
	}
	// Unreachable: widerGrains always yields at least the request as given.
	return runOnce(ctx, pool, scope, req)
}

// foldCategorical re-runs the query keeping the budget's worth of biggest
// values plus one aggregated Other. It returns nil when the shape cannot be
// folded — more than one dimension, so there is no single tail to collapse —
// or when the fold query itself fails, and an error only when the caller's
// request ended, which no truncated answer can serve.
func foldCategorical(ctx context.Context, pool *pgxpool.Pool, scope Scope, req Request) (*Result, error) {
	if len(req.Dimensions) != 1 || timeGrains[req.Dimensions[0]] {
		return nil, nil
	}
	req.topN = req.budget() - 1 // room for the Other row
	res, err := runOnce(ctx, pool, scope, req)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		// Falling back to truncation is right, but silently is not: a fold that
		// never works would look like a design choice rather than a broken query.
		logging.Warn(ctx, err, "folding a categorical result failed; truncating instead", "metrics-fold-failed")
		return nil, nil
	}
	res.Folded = true
	return res, nil
}

// widerGrains lists the grains to try, narrowest first. A request with no time
// dimension has nothing to widen, so it yields a single no-op attempt.
func widerGrains(req Request) []string {
	order := []string{"day", "week", "month"}
	for _, d := range req.Dimensions {
		if !timeGrains[d] {
			continue
		}
		for i, g := range order {
			if g == d {
				return order[i:]
			}
		}
	}
	return []string{""}
}

// withGrain swaps the request's time dimension. The slice is cloned: callers
// keep their Request, and the dashboard reuses one across cards.
func withGrain(req Request, grain string) Request {
	dims := make([]string, len(req.Dimensions))
	copy(dims, req.Dimensions)
	for i, d := range dims {
		if timeGrains[d] {
			dims[i] = grain
			break
		}
	}
	req.Dimensions = dims
	return req
}

func runOnce(ctx context.Context, pool *pgxpool.Pool, scope Scope, req Request) (*Result, error) {
	c, err := compile(scope, req)
	if err != nil {
		return nil, err
	}

	res := &Result{
		Measure:    req.Measure,
		Definition: c.def,
		Columns:    c.columns,
		Rows:       []map[string]any{},
		Units:      make(map[string]string, len(measures[req.Measure].values)),
	}
	isValue := make(map[string]bool, len(measures[req.Measure].values))
	for _, v := range measures[req.Measure].values {
		isValue[v.name] = true
		res.Units[v.name] = v.unit
		if v.average {
			res.Averages = append(res.Averages, v.name)
		}
		if v.derived {
			res.Derived = append(res.Derived, v.name)
		}
	}
	defer observeQuery(req.Measure, time.Now())
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := pool.Query(ctx, c.sql, c.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(c.columns))
		for i, col := range c.columns {
			row[col] = normalizeValue(vals[i], isValue[col])
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

// normalizeValue makes rows JSON-friendly: dates become "YYYY-MM-DD" (time
// grains are date_trunc'd, so the clock part is noise), and a NULL DIMENSION
// (e.g. a customer-less project) becomes "" so charts get a stable key.
//
// A NULL VALUE stays null. The only NULL a value column produces is an average
// over an empty bucket, and that is "no value", not an empty label: a chart has
// to draw a break there, never a point.
func normalizeValue(v any, isValue bool) any {
	if v == nil && isValue {
		return nil
	}
	switch t := v.(type) {
	case pgtype.Numeric:
		// SUM over a bigint column yields NUMERIC, so a folded or cast-free
		// aggregate arrives as a decimal the client would render as a string.
		// Token counts and segment counts have no fractional part.
		f, err := t.Float64Value()
		if err != nil || !f.Valid {
			return nil
		}
		return int64(f.Float64)
	case time.Time:
		return t.Format("2006-01-02")
	case nil:
		return ""
	default:
		return v
	}
}

// Validate dry-compiles a request without executing it. create_chart uses it
// so a bad definition fails at creation time (model-visible, correctable),
// not at first dashboard render.
func Validate(req Request) error { return Scope{TenantID: 1}.Validate(req) }

// RangeFromLastDays resolves a stored relative window into [from, to).
// Dashboards store RELATIVE ranges ("last 60 days") so charts stay live;
// resolving happens at render time, here, never at creation.
func RangeFromLastDays(days int, now time.Time) (from, to time.Time, err error) {
	if days < 1 || days > 365 {
		return time.Time{}, time.Time{}, invalidf("last_days must be 1-365")
	}
	// End of today (exclusive) so today's events are always included.
	to = now.Truncate(24*time.Hour).AddDate(0, 0, 1)
	return to.AddDate(0, 0, -days), to, nil
}
