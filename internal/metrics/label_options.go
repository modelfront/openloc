package metrics

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LabelOptions lists, for each label definition in ids, the values that have
// data for measure in [from, to), busiest first, at most limit per label. One
// query covers every label, so a dashboard's label dropdowns cost one scan of
// the window however many labels it shows. Values of another tenant's label
// never match: the definition is pinned to the project's tenant.
func LabelOptions(ctx context.Context, pool *pgxpool.Pool, tenantID int64, measure string, ids []int64, from, to time.Time, limit int) (map[int64][]string, error) {
	m, ok := measures[measure]
	if !ok {
		return nil, invalidf("unknown measure %q", measure)
	}
	out := make(map[int64][]string, len(ids))
	if len(ids) == 0 || m.tenantCol != "" {
		return out, nil
	}
	sql := fmt.Sprintf(`SELECT pl.label_definition_id, lv.value
FROM %s
JOIN project_labels pl ON pl.project_id = p.id AND pl.label_definition_id = ANY($4::bigint[])
JOIN label_definitions ld ON ld.id = pl.label_definition_id AND ld.tenant_id = p.tenant_id AND ld.deleted_at IS NULL
JOIN label_values lv ON lv.id = pl.label_value_id AND lv.deleted_at IS NULL
WHERE %s
GROUP BY pl.label_definition_id, lv.value
ORDER BY pl.label_definition_id, COUNT(*) DESC, lv.value`, m.from, strings.Join(baseWhere(m), " AND "))

	err := withSlot(ctx, pool, func() error {
		defer observeQuery(measure, time.Now())
		ctx, cancel := context.WithTimeout(ctx, queryTimeout)
		defer cancel()
		rows, err := pool.Query(ctx, sql, tenantID, from, to, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var value string
			if err := rows.Scan(&id, &value); err != nil {
				return err
			}
			if len(out[id]) < limit {
				out[id] = append(out[id], value)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("label options: %w", err)
	}
	return out, nil
}
