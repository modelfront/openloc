package mcp_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Running the AI step again through the assistant answers with what the run
// sent and why it left each other segment out.
func TestIntegrationMCPRerunAIStep_SaysWhatItLeftOut(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithRouter(t, func(pool *pgxpool.Pool) http.Handler {
		return apptest.NewTestRouterWithExtensions(pool, store, nil)
	})
	ctx := context.Background()
	apptest.InstallMockExtension(t, f.q, store, f.tenantA.ID)
	token := apptest.ConnectExtension(t, f.q, f.tenantA.ID, apptest.MockExtensionID, "")
	engine, err := f.q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: f.tenantA.ID, Name: "QE", Purpose: "qe_ape"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.CreateAIEngineRow(ctx, db.CreateAIEngineRowParams{
		EngineID: engine.ID, SourceLang: "en", TargetLangs: []string{"de"}, TokenID: &token, Model: apptest.MockExtensionID,
	}); err != nil {
		t.Fatal(err)
	}
	testutil.SeedAIJobStepWithRouter(t, f.q, f.projectA.SettingsProfileID, f.jobA.ID,
		testutil.SeedRouterForEngine(t, f.q, f.tenantA.ID, engine.ID))
	// Every segment of the job is an approved machine translation.
	if _, err := f.pool.Exec(ctx, `UPDATE translations t SET active_text = 'Hallo', origin = 'mt', status = 'approved'
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, f.jobA.FileID); err != nil {
		t.Fatal(err)
	}

	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	var out struct {
		Total   int `json:"total"`
		Skipped []struct {
			Reason string `json:"reason"`
			Type   string `json:"type"`
			Count  int    `json:"count"`
		} `json:"skipped"`
	}
	if isErr, text := callTool(t, s, "openloc_rerun_ai_step", map[string]any{"job_id": f.jobA.ID}, &out); isErr {
		t.Fatalf("rerun_ai_step: %s", text)
	}
	if out.Total != 0 || len(out.Skipped) != 1 || out.Skipped[0].Reason != "approved" ||
		out.Skipped[0].Type != "mt" || out.Skipped[0].Count != 3 {
		t.Errorf("result = %+v, want total 0 and 3 approved mt skipped", out)
	}
}
