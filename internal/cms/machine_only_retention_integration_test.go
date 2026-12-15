package cms_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/machineonly"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/projectdelete"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
	"openloc/internal/worker"
	"openloc/internal/workflow"
)

// noTMHits is a TM search that finds nothing.
type noTMHits struct{}

func (noTMHits) Find(_ context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	return make([][]tmsearch.Hit, len(lookups)), nil
}

// A project made by a sync on a machine-only template, translated by the
// real pipeline and delivered, goes 30 days after its last change. The next
// sync of the same content makes no new project and leaves the connection
// working, also after the project's purge.
func TestIntegrationCMSMachineOnlyProjectIsDeletedAfter30Days(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "machine")
	tmpl, err := q.GetTemplate(ctx, db.GetTemplateParams{ID: f.templateID, TenantID: f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	if err := systemworkflow.EnsurePretranslate(ctx, q, f.tenantID); err != nil {
		t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, q, f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.ApplyWorkflow(ctx, q, f.tenantID, wf.ID, tmpl.SettingsProfileID); err != nil {
		t.Fatal(err)
	}
	engine := testutil.SeedMTEngine(t, q, f.tenantID, "Mock", "mock")
	testutil.SeedMTRouterForProfile(t, q, f.tenantID, tmpl.SettingsProfileID, &engine.ID, nil)

	enq := &testutil.RecordingEnqueuer{}
	svc := f.service(t, enq)
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	run, err := svc.Sync(ctx, f.tenantID, c.ID, &f.pm.ID)
	if err != nil || run.ProjectID == nil {
		t.Fatalf("sync = %+v, %v; want a project", run, err)
	}
	projectID := *run.ProjectID
	h := worker.NewHandler(
		pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), f.store).SetMTIntegrations(mttest.Integrations{}).SetTMSearch(noTMHits{}, nil),
		q).WithWorkflow(workflow.NewService(q, pipeline.NewPgxTxRunner(pool), nil), pool)
	if len(enq.Pipelines) == 0 {
		t.Fatal("the sync queued no pre-translation")
	}
	for _, p := range enq.Pipelines {
		raw, _ := json.Marshal(worker.PipelinePayload{TenantID: p.TenantID, JobID: p.JobID, FileID: p.FileID,
			SourceLanguage: p.SourceLang, TargetLanguage: p.TargetLang, Phases: p.Phases, TriggeredBy: p.TriggeredBy})
		if err := h.HandlePipeline(ctx, asynq.NewTask(worker.TaskPipeline, raw)); err != nil {
			t.Fatalf("run the pipeline: %v", err)
		}
	}
	if err := svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(f.cms.pushed()); n != 2 {
		t.Fatalf("%d pushes, want fr and de: %s", n, testutil.MachineOnlyState(t, pool, projectID))
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM workflow_steps ws JOIN projects p ON p.settings_profile_id = ws.settings_profile_id
		WHERE p.id = $1`, projectID); n == 0 {
		t.Fatal("the synced project has no workflow steps: the sweep would keep it forever")
	}

	testutil.AgeProject(t, pool, projectID, 31*24*time.Hour)
	if err := machineonly.New(q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, projectID) != 1 {
		t.Fatalf("the synced project idle 31 days was kept: %s", testutil.MachineOnlyState(t, pool, projectID))
	}

	syncAgain := func(when string) {
		t.Helper()
		run, err := svc.Sync(ctx, f.tenantID, c.ID, &f.pm.ID)
		if err != nil || run.Status != "no_changes" || run.ProjectID != nil || run.Error != "" {
			t.Fatalf("the sync %s = %+v, %v; want no_changes and no project", when, run, err)
		}
	}
	syncAgain("after the delete")
	if err := projectdelete.New(pool, nil).Purge(ctx, f.tenantID, projectID); err != nil {
		t.Fatal(err)
	}
	syncAgain("after the purge")
	// The item keeps its version, so the sync knows it; its file link and the
	// project's deliveries go with the project.
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_items WHERE connection_id = $1 AND file_id IS NULL`, c.ID); n != 1 {
		t.Errorf("%d items without a file after the purge, want 1", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT (SELECT count(*) FROM cms_files WHERE project_id = $1) + (SELECT count(*) FROM cms_deliveries WHERE project_id = $1)`, projectID); n != 0 {
		t.Errorf("%d file links and deliveries of the purged project, want 0", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL`, f.tenantID); n != 0 {
		t.Errorf("%d live projects after the syncs, want 0", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND last_error = ''`, c.ID); n != 1 {
		t.Error("the connection has an error after the syncs")
	}
	f.cms.set("a", jsonItem("en/app.json", "v2", "App home"))
	if run, err := svc.Sync(ctx, f.tenantID, c.ID, &f.pm.ID); err != nil || run.ProjectID == nil {
		t.Fatalf("a sync after a real change = %+v, %v; want a new project", run, err)
	}
}
