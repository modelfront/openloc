package machineonly_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/machineonly"
	"openloc/internal/testutil"
)

// The sweep reads the segments of a project only when every cheap test says
// it goes: a big project with a human step and only machine work in its
// segments costs it none of its translations, history, comments or QA
// findings, and the candidate costs it no scan of those whole tables.
func TestIntegrationSweep_ReadsOnlyTheCandidatesSegments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")

	big := seedMachineProject(t, pool, q, org.ID)
	run(t, pool, `INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, step_type)
		VALUES ($1, 'Review', 2, 'linguist', 'human')`, big.profile)
	ids := testutil.SeedSegmentsBulk(t, pool, big.file, "de", 1, 20000, "Hallo")
	run(t, pool, `INSERT INTO translation_history (translation_id, tenant_id, kind) SELECT id, $2, 'mt' FROM unnest($1::bigint[]) id`, ids, org.ID)
	run(t, pool, `INSERT INTO segment_comments (translation_id, content) SELECT id, 'AI: check' FROM unnest($1::bigint[]) id`, ids[:5000])
	run(t, pool, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored) SELECT id, 'spelling', 'warning', 'typo', false FROM unnest($1::bigint[]) id`, ids[:5000])
	// The machine closed the job after its last write.
	run(t, pool, `UPDATE jobs SET updated_at = clock_timestamp() WHERE id = $1`, big.job)
	testutil.AgeProject(t, pool, big.id, 400*day)
	candidate := seedMachineProject(t, pool, q, org.ID)
	testutil.AgeProject(t, pool, candidate.id, 400*day)
	run(t, pool, `ANALYZE projects; ANALYZE files; ANALYZE jobs; ANALYZE segments; ANALYZE translations; ANALYZE translation_history;
		ANALYZE segment_comments; ANALYZE qa_results; ANALYZE project_events; ANALYZE workflow_steps; ANALYZE job_translation_stats`)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	p := machineonly.SweepParams(0, pgtype.Timestamptz{Time: time.Now().Add(-machineonly.RetainFor), Valid: true})
	plan := testutil.ExplainAnalyze(t, tx, testutil.GeneratedSQL(t, "MarkMachineOnlyProjectsDeleted"),
		p.AfterID, p.Before, p.MachineEvents, p.JobCompleted, p.JobExported, p.AnalysisCreated)
	for _, table := range []string{"segments", "translations", "translation_history", "segment_comments", "qa_results"} {
		if read := plan.RowsScanned(table); read > 10 {
			t.Errorf("the sweep read %.0f rows of %s, want at most 10: only the candidate's one segment", read, table)
		}
	}
	var marked bool
	if err := tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM projects WHERE id = $1`, candidate.id).Scan(&marked); err != nil || !marked {
		t.Error("the candidate was not marked deleted: the plan proves nothing")
	}
}
