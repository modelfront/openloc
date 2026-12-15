package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedUsageDemo fills the main org's Usage page: a counted day for each of
// the last 180 days before today, with words and storage that grow. A day the
// daily task already counted keeps its numbers.
func seedUsageDemo(ctx context.Context, pool *pgxpool.Pool, tenantID int64) {
	_, err := pool.Exec(ctx, `
		INSERT INTO app_store_usage_daily (day, tenant_id, words_exact, words_fuzzy, words_repetitions, words_no_match,
		                                   new_human_words, processed_words, mt_words, storage_bytes)
		SELECT d::date, $1, 300 + n * 3, 200 + n * 2, 80, 900 + (n % 7) * 120,
		       400 + (n % 5) * 60, 1480 + n * 5 + (n % 7) * 120, 900 + (n % 7) * 120, 5000000 + n * 40000
		FROM generate_series(current_date - 180, current_date - 1, '1 day'::interval) AS d,
		     LATERAL (SELECT (d::date - (current_date - 180)) AS n) k
		ON CONFLICT DO NOTHING`, tenantID)
	if err != nil {
		log.Printf("⚠ Failed to seed the Usage page: %v", err)
		return
	}
	log.Printf("✓ Usage page: 180 counted days")
}
