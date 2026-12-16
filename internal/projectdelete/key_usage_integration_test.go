package projectdelete_test

import (
	"context"
	"testing"

	"openloc/internal/projectdelete"
	"openloc/internal/testutil"
)

// Purging a deleted project keeps the AI usage spent with a key, without its
// project: a key's monthly total, which its token limit reads, is what the
// provider billed. Usage with no key goes with the project.
func TestIntegrationProjectPurge_KeepsKeyUsageWithoutTheProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	_, tenantID := testutil.RegisterUser(t, q, "keyusage")
	s := seedProject(t, pool, q, tenantID, "Spent", 1, "de")
	key := testutil.SeedAIVendorToken(t, q, tenantID, "claude", "Prod", "enc")
	for _, tokenID := range []any{key.ID, nil} {
		testutil.Exec(t, pool, `
			INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, project_id, job_id, token_id, input_tokens, output_tokens)
			VALUES ($1, 'mt', 'claude', 'claude-opus-5-5', $2, $3, $4, 1000, 200)`,
			tenantID, s.project.ID, s.jobs[0].ID, tokenID)
	}
	markDeleted(t, q, tenantID, s.project.ID)

	if err := projectdelete.New(pool, nil).Purge(context.Background(), tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	kept := testutil.CountRows(t, pool, `
		SELECT count(*) FROM ai_usage_events
		WHERE token_id = $1 AND project_id IS NULL AND job_id IS NULL AND input_tokens = 1000 AND output_tokens = 200`, key.ID)
	keyless := testutil.CountRows(t, pool, `SELECT count(*) FROM ai_usage_events WHERE tenant_id = $1 AND token_id IS NULL`, tenantID)
	if kept != 1 || keyless != 0 {
		t.Fatalf("after the purge: %d key usage rows without the project (want 1), %d keyless rows (want 0)", kept, keyless)
	}
}
