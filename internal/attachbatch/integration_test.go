package attachbatch_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/attachbatch"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

type taskRecorder struct {
	mu    sync.Mutex
	tasks []*asynq.Task
}

func (r *taskRecorder) EnqueueLongTask(task *asynq.Task, _ ...asynq.Option) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks = append(r.tasks, task)
	return nil
}

func (r *taskRecorder) runs(t *testing.T) []map[string]int64 {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]int64
	for _, task := range r.tasks {
		if task.Type() != attachbatch.TaskRun {
			t.Fatalf("unexpected task %s", task.Type())
		}
		var p map[string]int64
		if err := json.Unmarshal(task.Payload(), &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

type fixture struct {
	pool    *pgxpool.Pool
	q       db.Querier
	store   *file.MemoryStore
	queue   *taskRecorder
	svc     *attachbatch.Service
	files   *file.Handler
	tenant  db.Tenant
	other   db.Tenant
	manager db.User
	project db.Project
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &fixture{pool: pool, q: q, store: file.NewMemoryStore(), queue: &taskRecorder{}}
	f.tenant = testutil.SeedTenant(t, q, "batch-a")
	f.other = testutil.SeedTenant(t, q, "batch-b")
	f.manager = testutil.SeedUserWithRole(t, q, f.tenant.ID, "batch-pm@test.com", "pass", "project_manager")
	f.project = testutil.SeedProject(t, q, f.tenant.ID, "Batch", "en", []string{"de"})
	f.files = file.NewHandler(q, pool, f.store, &testutil.RecordingEnqueuer{})
	f.svc = attachbatch.New(pool, f.files, f.store, f.queue)
	return f
}

// stage stores an upload of userID and returns its id.
func (f *fixture) stage(t *testing.T, tenantID, userID int64, name, body string) pgtype.UUID {
	t.Helper()
	ctx := context.Background()
	key := fmt.Sprintf("chat-uploads/%d/%d/%s-%s", tenantID, userID, uuid.NewString(), name)
	if err := f.store.Put(ctx, key, bytes.NewReader([]byte(body))); err != nil {
		t.Fatal(err)
	}
	row, err := f.q.InsertChatUpload(ctx, db.InsertChatUploadParams{
		TenantID: tenantID, UserID: userID, Filename: name, SizeBytes: int64(len(body)), StorageKey: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func (f *fixture) batch(t *testing.T, files ...attachbatch.NewFile) attachbatch.Batch {
	t.Helper()
	b, err := f.svc.Create(context.Background(), attachbatch.NewBatch{
		TenantID: f.tenant.ID, ProjectID: f.project.ID, UserID: f.manager.ID, Role: "project_manager", Files: files,
	})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	return b
}

func (f *fixture) newFile(t *testing.T, name, body string) attachbatch.NewFile {
	t.Helper()
	return attachbatch.NewFile{UploadID: f.stage(t, f.tenant.ID, f.manager.ID, name, body), Filename: name, SizeBytes: int64(len(body))}
}

func (f *fixture) get(t *testing.T, id int64) attachbatch.Batch {
	t.Helper()
	b, err := f.svc.Get(context.Background(), f.tenant.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *fixture) projectFiles(t *testing.T) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT name FROM files WHERE project_id = $1 ORDER BY id`, f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	return names
}

func (f *fixture) run(t *testing.T, tenantID, batchID int64) {
	t.Helper()
	body, err := json.Marshal(map[string]int64{"batch_id": batchID, "tenant_id": tenantID})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Handle(context.Background(), asynq.NewTask(attachbatch.TaskRun, body)); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestIntegrationAttachBatch(t *testing.T) {
	f := newFixture(t)

	t.Run("create queues one run and adds nothing yet", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "q1.txt", "One\n"))
		if b.Status != attachbatch.StatusQueued || len(b.Files) != 1 || b.Files[0].Status != attachbatch.StatusQueued {
			t.Fatalf("batch = %+v", b)
		}
		runs := f.queue.runs(t)
		if len(runs) != 1 || runs[0]["batch_id"] != b.ID || runs[0]["tenant_id"] != f.tenant.ID {
			t.Fatalf("queued runs = %v", runs)
		}
		if len(f.projectFiles(t)) != 0 {
			t.Fatal("create added files before the run")
		}
		f.run(t, f.tenant.ID, b.ID)
	})

	t.Run("the run adds every file in order and finishes", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "a.txt", "Alpha\n"), f.newFile(t, "b.txt", "Bravo\nCharlie\n"), f.newFile(t, "c.txt", "Delta\n"))
		f.run(t, f.tenant.ID, b.ID)
		got := f.get(t, b.ID)
		if got.Status != attachbatch.StatusDone || !got.FinishedAt.Valid {
			t.Fatalf("batch status = %s", got.Status)
		}
		for i, row := range got.Files {
			if row.Status != attachbatch.StatusAdded || row.FileID == nil || row.Error != "" {
				t.Errorf("row %d = %+v", i, row)
			}
		}
		names := f.projectFiles(t)
		if fmt.Sprint(names[len(names)-3:]) != "[a.txt b.txt c.txt]" {
			t.Fatalf("project files = %v", names)
		}
	})

	t.Run("a second run of a finished batch adds nothing", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "once.txt", "Once\n"))
		f.run(t, f.tenant.ID, b.ID)
		before := len(f.projectFiles(t))
		f.run(t, f.tenant.ID, b.ID)
		if after := len(f.projectFiles(t)); after != before {
			t.Fatalf("second run added files: %d -> %d", before, after)
		}
	})

	t.Run("a file left running by a stopped run is added exactly once", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "resumed.txt", "Resumed\n"))
		if _, err := f.pool.Exec(context.Background(), `UPDATE attach_batch_files SET status = 'running', attempts = 1 WHERE batch_id = $1`, b.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		f.run(t, f.tenant.ID, b.ID)
		count := 0
		for _, n := range f.projectFiles(t) {
			if n == "resumed.txt" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("resumed.txt added %d times", count)
		}
	})

	t.Run("a run for another tenant changes nothing", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "guarded.txt", "Guarded\n"))
		f.run(t, f.other.ID, b.ID)
		if got := f.get(t, b.ID); got.Status != attachbatch.StatusQueued || got.Files[0].Status != attachbatch.StatusQueued {
			t.Fatalf("foreign run touched the batch: %+v", got)
		}
		if _, err := f.svc.Get(context.Background(), f.other.ID, b.ID); !errors.Is(err, attachbatch.ErrNotFound) {
			t.Fatalf("other tenant read the batch: %v", err)
		}
		f.run(t, f.tenant.ID, b.ID)
		if got := f.get(t, b.ID); got.Files[0].Status != attachbatch.StatusAdded {
			t.Fatalf("own run: %+v", got.Files[0])
		}
	})

	t.Run("a missing upload fails its row and the others are added", func(t *testing.T) {
		gone := f.newFile(t, "gone.txt", "Gone\n")
		b := f.batch(t, f.newFile(t, "kept1.txt", "Kept\n"), gone, f.newFile(t, "kept2.txt", "Kept too\n"))
		if _, err := f.pool.Exec(context.Background(), `DELETE FROM chat_uploads WHERE id = $1`, gone.UploadID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		got := f.get(t, b.ID)
		if got.Files[0].Status != attachbatch.StatusAdded || got.Files[2].Status != attachbatch.StatusAdded {
			t.Fatalf("kept rows = %+v / %+v", got.Files[0], got.Files[2])
		}
		if got.Files[1].Status != attachbatch.StatusFailed || got.Files[1].Error == "" || got.Files[1].FileID != nil {
			t.Fatalf("gone row = %+v", got.Files[1])
		}
		if got.Status != attachbatch.StatusDone {
			t.Fatalf("batch = %s", got.Status)
		}
	})

	t.Run("an unsupported file fails its row with the reason", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "picture.png", "\x89PNG"))
		f.run(t, f.tenant.ID, b.ID)
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusFailed || row.Error != "unsupported file format" {
			t.Fatalf("png row = %+v", row)
		}
	})

	t.Run("a file claimed too often is given up", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "poison.txt", "Poison\n"))
		if _, err := f.pool.Exec(context.Background(), `UPDATE attach_batch_files SET status = 'running', attempts = 3 WHERE batch_id = $1`, b.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusFailed || row.FileID != nil {
			t.Fatalf("poison row = %+v", row)
		}
	})

	t.Run("a run while another holds the batch adds nothing", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "locked.txt", "Locked\n"))
		conn := testutil.SessionConn(t, f.pool)
		if _, err := db.New(conn).TryLockAttachBatch(context.Background(), b.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusQueued {
			t.Fatalf("locked batch ran: %+v", row)
		}
		if _, err := db.New(conn).UnlockAttachBatch(context.Background(), b.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a sender disabled before the run gets nothing added", func(t *testing.T) {
		pm := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "batch-gone@test.com", "pass", "project_manager")
		up := f.stage(t, f.tenant.ID, pm.ID, "late.txt", "Late\n")
		b, err := f.svc.Create(context.Background(), attachbatch.NewBatch{
			TenantID: f.tenant.ID, ProjectID: f.project.ID, UserID: pm.ID, Role: "project_manager",
			Files: []attachbatch.NewFile{{UploadID: up, Filename: "late.txt", SizeBytes: 5}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(context.Background(), `UPDATE memberships SET disabled_at = now() WHERE user_id = $1`, pm.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		got := f.get(t, b.ID)
		if got.Status != attachbatch.StatusFailed || got.Files[0].Status != attachbatch.StatusFailed {
			t.Fatalf("disabled sender's batch = %+v", got)
		}
	})

	t.Run("a sender removed from the organization gets nothing added", func(t *testing.T) {
		pm := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "batch-removed@test.com", "pass", "project_manager")
		up := f.stage(t, f.tenant.ID, pm.ID, "removed.txt", "Removed\n")
		b, err := f.svc.Create(context.Background(), attachbatch.NewBatch{
			TenantID: f.tenant.ID, ProjectID: f.project.ID, UserID: pm.ID, Role: "project_manager",
			Files: []attachbatch.NewFile{{UploadID: up, Filename: "removed.txt", SizeBytes: 8}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(context.Background(), `DELETE FROM memberships WHERE user_id = $1 AND tenant_id = $2`, pm.ID, f.tenant.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		got := f.get(t, b.ID)
		if got.Status != attachbatch.StatusFailed || got.Files[0].Status != attachbatch.StatusFailed {
			t.Fatalf("removed sender's batch = %+v", got)
		}
	})

	t.Run("an operator signed in as the org keeps the role the batch recorded", func(t *testing.T) {
		operator := testutil.SeedIdentity(t, f.q, "batch-operator@test.com")
		up := f.stage(t, f.tenant.ID, operator.ID, "operator.txt", "Operator\n")
		b, err := f.svc.Create(context.Background(), attachbatch.NewBatch{
			TenantID: f.tenant.ID, ProjectID: f.project.ID, UserID: operator.ID, Role: "owner", Impersonated: true,
			Files: []attachbatch.NewFile{{UploadID: up, Filename: "operator.txt", SizeBytes: 9}},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusAdded {
			t.Fatalf("operator's file = %+v", row)
		}
	})

	t.Run("a deleted project fails the open files", func(t *testing.T) {
		p := testutil.SeedProject(t, f.q, f.tenant.ID, "Doomed", "en", []string{"de"})
		b, err := f.svc.Create(context.Background(), attachbatch.NewBatch{
			TenantID: f.tenant.ID, ProjectID: p.ID, UserID: f.manager.ID, Role: "project_manager",
			Files: []attachbatch.NewFile{f.newFile(t, "doomed.txt", "Doomed\n")},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET deleted_at = now() WHERE id = $1`, p.ID); err != nil {
			t.Fatal(err)
		}
		f.run(t, f.tenant.ID, b.ID)
		got := f.get(t, b.ID)
		if got.Status != attachbatch.StatusFailed || got.Files[0].Status != attachbatch.StatusFailed {
			t.Fatalf("deleted project's batch = %+v", got)
		}
	})

	t.Run("a bad payload is not retried", func(t *testing.T) {
		err := f.svc.Handle(context.Background(), asynq.NewTask(attachbatch.TaskRun, []byte(`{"batch_id":1}`)))
		if !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("payload without tenant: %v", err)
		}
	})
}

func TestIntegrationAttachBatchHoldsUploads(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	mine := f.newFile(t, "held.txt", "Held\n")
	colleague := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "batch-colleague@test.com", "pass", "project_manager")
	theirs := f.stage(t, f.tenant.ID, colleague.ID, "theirs.txt", "Theirs\n")
	if _, err := f.pool.Exec(ctx, `UPDATE chat_uploads SET expires_at = now() + interval '1 hour' WHERE id = ANY($1)`, []pgtype.UUID{mine.UploadID, theirs}); err != nil {
		t.Fatal(err)
	}
	otherTenant := f.stage(t, f.other.ID, testutil.SeedUserWithRole(t, f.q, f.other.ID, "batch-other@test.com", "pass", "project_manager").ID, "other.txt", "Other\n")
	if _, err := f.pool.Exec(ctx, `UPDATE chat_uploads SET expires_at = now() + interval '1 hour' WHERE id = $1`, otherTenant); err != nil {
		t.Fatal(err)
	}
	// Ids the sender cannot see are recorded as queued rows here on purpose:
	// the hold itself must leave them alone.
	f.batch(t, mine,
		attachbatch.NewFile{UploadID: theirs, Filename: "theirs.txt"},
		attachbatch.NewFile{UploadID: otherTenant, Filename: "other.txt"})
	var heldHours, theirHours float64
	if err := f.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - now()) / 3600 FROM chat_uploads WHERE id = $1`, mine.UploadID).Scan(&heldHours); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - now()) / 3600 FROM chat_uploads WHERE id = $1`, theirs).Scan(&theirHours); err != nil {
		t.Fatal(err)
	}
	if heldHours < 5.9 {
		t.Errorf("the batch's upload expires in %.1f h, want at least 6", heldHours)
	}
	if theirHours > 1.1 {
		t.Errorf("a colleague's upload was held: %.1f h", theirHours)
	}
	var otherHours float64
	if err := f.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - now()) / 3600 FROM chat_uploads WHERE id = $1`, otherTenant).Scan(&otherHours); err != nil {
		t.Fatal(err)
	}
	if otherHours > 1.1 {
		t.Errorf("another tenant's upload was held: %.1f h", otherHours)
	}
}

func TestIntegrationAttachBatchSweep(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	stale := f.batch(t, f.newFile(t, "stale.txt", "Stale\n"))
	fresh := f.batch(t, f.newFile(t, "fresh.txt", "Fresh\n"))
	abandoned := f.batch(t, f.newFile(t, "abandoned.txt", "Abandoned\n"))
	old := f.batch(t, f.newFile(t, "old.txt", "Old\n"))
	recent := f.batch(t, f.newFile(t, "recent.txt", "Recent\n"))
	exec(`UPDATE attach_batches SET updated_at = now() - interval '20 minutes' WHERE id = $1`, stale.ID)
	exec(`UPDATE attach_batches SET created_at = now() - interval '25 hours', updated_at = now() - interval '25 hours' WHERE id = $1`, abandoned.ID)
	exec(`UPDATE attach_batches SET status = 'done', finished_at = now() - interval '31 days' WHERE id = $1`, old.ID)
	exec(`UPDATE attach_batches SET status = 'done', finished_at = now() - interval '29 days' WHERE id = $1`, recent.ID)
	f.queue.tasks = nil

	if err := f.svc.HandleSweep(ctx, attachbatch.NewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	runs := f.queue.runs(t)
	if len(runs) != 1 || runs[0]["batch_id"] != stale.ID {
		t.Errorf("sweep queued %v, want only batch %d", runs, stale.ID)
	}
	if got := f.get(t, abandoned.ID); got.Status != attachbatch.StatusFailed || got.Files[0].Status != attachbatch.StatusFailed {
		t.Errorf("abandoned batch = %+v", got)
	}
	if got := f.get(t, fresh.ID); got.Status != attachbatch.StatusQueued {
		t.Errorf("fresh batch = %s", got.Status)
	}
	if _, err := f.svc.Get(ctx, f.tenant.ID, old.ID); !errors.Is(err, attachbatch.ErrNotFound) {
		t.Errorf("old batch kept: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.tenant.ID, recent.ID); err != nil {
		t.Errorf("recent batch removed: %v", err)
	}
}

// failingStore answers every download with err.
type failingStore struct {
	*file.MemoryStore
	err error
}

func (s failingStore) Download(context.Context, string) (io.ReadCloser, error) { return nil, s.err }

// A passing outage is retried: the run returns an error and the file stays
// open. Only an upload that is really gone fails its row.
func TestIntegrationAttachBatchOutagesAreRetried(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	runWith := func(t *testing.T, store file.BlobStore, b attachbatch.Batch) error {
		t.Helper()
		svc := attachbatch.New(f.pool, file.NewHandler(f.q, f.pool, f.store, &testutil.RecordingEnqueuer{}), store, nil)
		return svc.Run(ctx, f.tenant.ID, b.ID)
	}

	t.Run("a storage error is retried", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "flaky.txt", "Flaky\n"))
		err := runWith(t, failingStore{f.store, errors.New("connection reset")}, b)
		if err == nil {
			t.Fatal("the run hid a storage error")
		}
		if row := f.get(t, b.ID).Files[0]; row.Status == attachbatch.StatusFailed {
			t.Fatalf("a storage error failed the file for good: %+v", row)
		}
		f.run(t, f.tenant.ID, b.ID)
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusAdded {
			t.Fatalf("the retry did not add the file: %+v", row)
		}
	})

	t.Run("a missing blob fails the file", func(t *testing.T) {
		b := f.batch(t, f.newFile(t, "vanished.txt", "Vanished\n"))
		if err := runWith(t, failingStore{f.store, fmt.Errorf("no object: %w", file.ErrBlobNotFound)}, b); err != nil {
			t.Fatalf("run: %v", err)
		}
		if row := f.get(t, b.ID).Files[0]; row.Status != attachbatch.StatusFailed {
			t.Fatalf("vanished row = %+v", row)
		}
	})

	t.Run("a parser outage is retried", func(t *testing.T) {
		down := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		down.Close()
		old := parser.SidecarURL
		parser.SidecarURL = down.URL
		defer func() { parser.SidecarURL = old }()
		b := f.batch(t, f.newFile(t, "guide.docx", "PK\x03\x04 not really a docx"))
		if err := runWith(t, f.store, b); err == nil {
			t.Fatal("the run hid a parser outage")
		}
		if row := f.get(t, b.ID).Files[0]; row.Status == attachbatch.StatusFailed {
			t.Fatalf("a parser outage failed the file for good: %+v", row)
		}
	})
}
