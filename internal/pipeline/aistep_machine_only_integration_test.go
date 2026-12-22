package pipeline_test

import (
	"context"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/machineonly"
	"openloc/internal/testutil"
)

// An AI step that takes back an approval is the machine's work: the project
// is still machine-only and goes after 30 days. A person's unconfirm on top
// of it keeps the project.
func TestIntegrationRunAIStep_TakenBackApprovalStaysMachineOnly(t *testing.T) {
	for _, c := range []struct {
		name          string
		byPerson      bool
		wantDeletions int64
	}{
		{"only the AI step", false, 1},
		{"a person unconfirmed another segment", true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newConfirmedEnv(t, `{"confirmed": "rewrite"}`)
			ctx := context.Background()
			rejected := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'Exact', origin = 'tm', tm_match_percent = 100, confirmed_via = 'step'`)
			other := e.seg(t, 2, db.TranslationStatusNeedsReview, `active_text = 'Machine', origin = 'mt'`)
			e.verdicts["2"] = `"approved":false,"postedit":null,"score":20,"comment":null`
			e.run(t)
			if k := e.historyKinds(t, rejected); k != "unconfirmed" {
				t.Fatalf("history of the segment the AI rejected = %q, want unconfirmed", k)
			}
			if c.byPerson {
				user := testutil.SeedUserWithRole(t, e.q, e.tenant.ID, "pm@acme.test", "pw", "project_manager")
				if _, err := e.pool.Exec(ctx, `INSERT INTO translation_history (translation_id, kind, created_by) VALUES ($1, 'unconfirmed', $2)`, other, user.ID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.pool.Exec(ctx, `UPDATE jobs SET status = 'completed', updated_at = clock_timestamp() WHERE id = $1`, e.jobID); err != nil {
				t.Fatal(err)
			}
			testutil.AgeProject(t, e.pool, e.project.ID, 31*24*time.Hour)
			if err := machineonly.New(e.q).Sweep(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, e.project.ID); n != c.wantDeletions {
				t.Errorf("projects deleted = %d, want %d: %s", n, c.wantDeletions, testutil.MachineOnlyState(t, e.pool, e.project.ID))
			}
		})
	}
}
