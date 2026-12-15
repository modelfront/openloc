package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/dashboarddefaults"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// seedVendorDashboards gives the seed vendor org its default dashboards and
// some backdated work of its own people to show on them: timed edits by its
// linguist and project manager over the last eight weeks, on the steps it
// holds. The client's dashboards show that work as the vendor org. The seed has
// no completed steps, so step turnaround stays empty. A vendor that already has
// history keeps it, so reseeding adds nothing.
func seedVendorDashboards(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID, vendorID int64) {
	if vendorID == 0 {
		return
	}
	if err := dashboarddefaults.Install(ctx, q, vendorID, nil, dashboarddefaults.VendorDefaults); err != nil {
		log.Printf("⚠ Failed to install the vendor's dashboards: %v", err)
		return
	}
	var done int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM translation_history WHERE vendor_tenant_id = $1`, vendorID).Scan(&done); err != nil {
		log.Printf("⚠ Failed to count the vendor's work: %v", err)
		return
	}
	if done > 0 {
		log.Printf("✓ Vendor dashboards (its work is already there)")
		return
	}
	var people [2]int64
	for i, email := range []string{seedid.VendorLinguistEmail, seedid.VendorPMEmail} {
		u, err := q.GetUserByEmail(ctx, email)
		if err != nil {
			log.Printf("⚠ Failed to find %s: %v", email, err)
			return
		}
		people[i] = u.ID
	}

	// The steps the vendor holds (seedVendorWork).
	stepRows, err := pool.Query(ctx, `SELECT id FROM job_step_assignments WHERE vendor_tenant_id = $1 ORDER BY id`, vendorID)
	if err != nil {
		log.Printf("⚠ Failed to find the vendor's steps: %v", err)
		return
	}
	steps, err := pgx.CollectRows(stepRows, pgx.RowTo[int64])
	if err != nil || len(steps) == 0 {
		log.Printf("⚠ The vendor holds no steps to show work on (%v)", err)
		return
	}

	// Timed edits on the translations of those steps' jobs, one every two
	// days, two by the linguist for each one by the project manager.
	res, err := pool.Exec(ctx, `
		WITH work AS (
			SELECT t.id AS translation_id, COALESCE(NULLIF(t.active_text, ''), s.source_text) AS text,
			       jsa.id AS step, row_number() OVER (ORDER BY t.id) AS n
			FROM job_step_assignments jsa
			JOIN jobs j ON j.id = jsa.job_id
			JOIN segments s ON s.file_id = j.file_id
			JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
			WHERE jsa.id = ANY($1)
		)
		INSERT INTO translation_history (translation_id, kind, text, created_by, job_step_assignment_id,
		                                 vendor_tenant_id, editing_time_ms, edit_distance, details, created_at)
		SELECT translation_id, 'human', text, CASE WHEN n % 3 = 0 THEN $4::bigint ELSE $3::bigint END, step, $2,
		       20000 + (n * 7919) % 160000, (n * 13) % 40, '{}',
		       now() - make_interval(days => (2 * n)::int % 56)
		FROM work WHERE n <= 28`, steps, vendorID, people[0], people[1])
	if err != nil {
		log.Printf("⚠ Failed to write the vendor's work: %v", err)
		return
	}
	log.Printf("✓ Vendor dashboards: %d edits by the people of %s", res.RowsAffected(), seedid.VendorOrgName)
}
