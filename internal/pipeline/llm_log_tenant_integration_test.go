package pipeline_test

import (
	"context"
	"testing"

	"openloc/internal/llmdebug"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// assertCallsAreTheOrgs fails unless the service made AI calls and every one
// of them runs for the org and lands in the org's LLM call log.
func assertCallsAreTheOrgs(t *testing.T, e *aiUsageEnv) {
	t.Helper()
	calls := e.engines.Calls()
	if len(calls) == 0 {
		t.Fatal("no AI call was made")
	}
	for _, c := range calls {
		if c.TenantID != e.tenant.ID {
			t.Errorf("%s call made for org %d, want %d", c.Log.Kind, c.TenantID, e.tenant.ID)
		}
		if c.LogTenantID != e.tenant.ID {
			t.Errorf("%s call logged for org %d, want %d", c.Log.Kind, c.LogTenantID, e.tenant.ID)
		}
	}
}

// AI translation run by the worker, with no request around it, records its
// calls for the file's org.
func TestIntegrationLLMLog_AIMTCallsAreTheOrgs(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	e := newAIUsageEnv(t, engines)
	engine := e.engine(t, "GPT translator", "mt", false)
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	ctx := llmdebug.WithMeta(context.Background(), llmdebug.Meta{JobID: job.ID})

	if _, err := e.svc.TranslateFile(ctx, e.tenant.ID, e.file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	assertCallsAreTheOrgs(t, e)
}

// An AI step records its review calls for the job's org.
func TestIntegrationLLMLog_AIStepCallsAreTheOrgs(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"approved":true,"score":95` })
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour le monde', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
		t.Fatalf("seed MT text: %v", err)
	}
	engine := e.engine(t, "GPT reviewer", "qe_ape", true)
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)

	if _, err := e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil); err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	assertCallsAreTheOrgs(t, e)
}
