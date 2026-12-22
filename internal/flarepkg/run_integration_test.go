package flarepkg_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/attachbatch"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/worker"
	"openloc/internal/workflow"
)

// longQueue keeps the attach runs an import queues, so a test runs them itself.
type longQueue struct {
	testutil.RecordingEnqueuer
	mu   sync.Mutex
	runs []*asynq.Task
}

func (q *longQueue) EnqueueLongTask(task *asynq.Task, _ ...asynq.Option) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.runs = append(q.runs, task)
	return nil
}

func (q *longQueue) only(t *testing.T) *asynq.Task {
	t.Helper()
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.runs) != 1 {
		t.Fatalf("queued attach runs = %d, want 1", len(q.runs))
	}
	return q.runs[0]
}

// queueImport uploads content to a new project and imports it on a queue:
// the run waits in the returned task.
func (e *env) queueImport(t *testing.T, content []byte) (db.Project, *asynq.Task) {
	t.Helper()
	queue := &longQueue{}
	e.router = apptest.NewTestRouterWithStorage(e.pool, queue, e.store)
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	pkg := e.mustUpload(t, p.ID, "Printer.zip", content)
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{}); code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	return p, queue.only(t)
}

// A run that finds every import slot of the pod taken waits: its error is
// one asynq retries without using an attempt, and its files stay queued.
// Once a slot frees, the same run adds them.
func TestIntegrationFlarePackage_ARunWaitsForASpoolSlot(t *testing.T) {
	e := newEnv(t, "FlarePkgRunWaits")
	ctx := context.Background()
	p, task := e.queueImport(t, printerZip(t))
	runs := attachbatch.New(e.pool, file.NewHandler(e.q, e.pool, e.store, &testutil.RecordingEnqueuer{}), e.store, nil)

	release := attachbatch.HoldRunSpoolsForTesting(10 * time.Millisecond)
	t.Cleanup(release)
	err := runs.Handle(ctx, task)
	if !errors.Is(err, worker.ErrWaiting) || worker.IsFailure(err) {
		t.Fatalf("run while every slot is held = %v, want a wait", err)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM attach_batch_files WHERE status = 'failed'`); n != 0 {
		t.Errorf("failed files after the wait = %d, want 0", n)
	}
	release()

	if err := runs.Handle(ctx, task); err != nil {
		t.Fatalf("run once a slot is free: %v", err)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != int64(len(printerFiles)) {
		t.Errorf("project files = %d, want %d", n, len(printerFiles))
	}
}

// hookEnqueuer runs hook once, when the run queues the first file's
// translation: that file and its jobs are committed by then.
type hookEnqueuer struct {
	testutil.RecordingEnqueuer
	once sync.Once
	hook func()
}

func (e *hookEnqueuer) EnqueuePipeline(fileID int64, sourceLang, targetLang string, jobID, tenantID int64, phases pipeline.TranslatePhases, triggeredBy *int64) error {
	e.once.Do(e.hook)
	return e.RecordingEnqueuer.EnqueuePipeline(fileID, sourceLang, targetLang, jobID, tenantID, phases, triggeredBy)
}

// A run that stops after its first file still tells the vendor of that
// file's tasks, naming the project: when its context ends, and when the
// project is deleted under it.
func TestIntegrationFlarePackage_AStoppedRunStillTellsTheVendor(t *testing.T) {
	for _, c := range []struct {
		name string
		stop func(e *env, projectID int64, cancel context.CancelFunc)
	}{
		{"the run's context ends", func(_ *env, _ int64, cancel context.CancelFunc) { cancel() }},
		{"the project is deleted", func(e *env, projectID int64, _ context.CancelFunc) {
			if _, err := e.pool.Exec(context.Background(), `UPDATE projects SET deleted_at = now() WHERE id = $1`, projectID); err != nil {
				panic(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, "FlarePkgStoppedRun")
			vendor := testutil.SeedVendorTenant(t, e.q, e.tenant.ID, "Vendor One")
			admin := testutil.SeedUserWithRole(t, e.q, vendor.ID, "admin@flarepkgstopped-vendor.test", "pass", "admin")
			p, task := e.queueImportWithWorkflow(t, vendor.ID)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			queue := &hookEnqueuer{hook: func() { c.stop(e, p.ID, cancel) }}
			outbox := notification.NewOutbox(10)
			notif := notification.NewService(db.New(e.pool), &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: outbox})
			files := file.NewWiredHandler(e.q, e.pool, e.store, queue, workflow.AsyncNotifier(notif.Send))
			// The run stops on purpose: its error, if any, is the stop's.
			if err := attachbatch.New(e.pool, files, e.store, nil).Handle(ctx, task); err != nil {
				t.Logf("stopped run: %v", err)
			}

			if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != 1 {
				t.Fatalf("project files = %d, want the run stopped after 1", n)
			}
			testutil.WaitFor(t, func() bool {
				return testutil.CountRows(t, e.pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received'`, admin.ID) >= 1
			}, "the vendor's notice")
			if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received' AND subject LIKE '%Printer help%'`, admin.ID); n != 1 {
				t.Errorf("notices naming the project = %d, want 1", n)
			}
		})
	}
}

// queueImportWithWorkflow is queueImport of a two-file project whose human
// steps go to vendorID.
func (e *env) queueImportWithWorkflow(t *testing.T, vendorID int64) (db.Project, *asynq.Task) {
	t.Helper()
	queue := &longQueue{}
	e.router = apptest.NewTestRouterWithStorage(e.pool, queue, e.store)
	rec := testutil.DoRequestWithRole(t, e.router, "POST", "/api/projects", map[string]any{
		"name": "Printer help", "source_language": "en", "target_languages": []string{"de"},
		"workflow_id": testutil.LibraryWorkflow(t, e.q, e.tenant.ID),
	}, e.owner.ID, e.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	if _, err := e.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1, default_assignee = NULL
		WHERE settings_profile_id = (SELECT settings_profile_id FROM projects WHERE id = $2) AND step_type IN ('human', 'hybrid')`, vendorID, created.Data.ID); err != nil {
		t.Fatal(err)
	}
	p, err := e.q.GetProject(context.Background(), db.GetProjectParams{ID: created.Data.ID, TenantID: e.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	two := zipOf(t,
		entry{"Printer/Printer.flprj", project},
		entry{"Printer/Content/Install.htm", fixture(t, "topic.htm")},
		entry{"Printer/Content/Resources/Snippets/Warning.flsnp", fixture(t, "warning.flsnp")},
	)
	pkg := e.mustUpload(t, p.ID, "Printer.zip", two)
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{}); code != http.StatusOK || !strings.Contains(body, `"total":2`) {
		t.Fatalf("import = %d %s", code, body)
	}
	return p, queue.only(t)
}
