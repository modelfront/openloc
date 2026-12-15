package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/attachbatch"
	"openloc/internal/auth"
	"openloc/internal/file"
	"openloc/internal/mcp"
	"openloc/internal/mtengine"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type attachedFilesOut struct {
	BatchID int64  `json:"batch_id"`
	Status  string `json:"status"`
	Files   []struct {
		UploadID string   `json:"upload_id"`
		Filename string   `json:"filename"`
		Status   string   `json:"status"`
		FileID   *int64   `json:"file_id"`
		Warnings []string `json:"warnings"`
		Error    string   `json:"error"`
	} `json:"files"`
	Added   int  `json:"added"`
	Failed  int  `json:"failed"`
	Pending int  `json:"pending"`
	Draft   bool `json:"draft"`
}

func filesArg(ids ...string) []map[string]any {
	out := make([]map[string]any, len(ids))
	for i, id := range ids {
		out[i] = map[string]any{"upload_id": id}
	}
	return out
}

func projectFileNames(t *testing.T, f *fixture, projectID int64) []string {
	t.Helper()
	files, err := f.q.ListFilesByProject(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(files))
	for i, pf := range files {
		names[i] = pf.Name
	}
	return names
}

func TestIntegrationMCPAttachUploadedFiles(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	stage := func(name, body string) string {
		return stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, name, []byte(body))
	}

	t.Run("adds every file in one call", func(t *testing.T) {
		one, two := stage("one.txt", "First\n"), stage("two.txt", "Second\nThird\n")
		var out attachedFilesOut
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID, "files": filesArg(one, two),
		}, &out); isErr {
			t.Fatalf("attach_uploaded_files: %s", text)
		}
		if out.Added != 2 || out.Pending != 0 || out.Status != "done" || out.Draft || len(out.Files) != 2 {
			t.Fatalf("result: %+v", out)
		}
		for i, want := range []struct{ id, name string }{{one, "one.txt"}, {two, "two.txt"}} {
			row := out.Files[i]
			if row.UploadID != want.id || row.Status != "added" || row.Error != "" || row.FileID == nil || row.Filename != want.name {
				t.Errorf("row %d = %+v, want %s added", i, row, want.name)
			}
		}
		names := strings.Join(projectFileNames(t, f, f.projectA.ID), ",")
		if !strings.Contains(names, "one.txt") || !strings.Contains(names, "two.txt") {
			t.Fatalf("project files = %s", names)
		}
	})

	t.Run("a failing file leaves the others added", func(t *testing.T) {
		good := stage("good.txt", "Fine\n")
		png := stage("picture.png", "\x89PNG")
		colleague := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "batch-colleague@test.com", "pass", "owner")
		theirs := stageUpload(t, f, store, f.tenantA.ID, colleague.ID, "theirs.txt", []byte("Nope\n"))
		otherTenant := stageUpload(t, f, store, f.tenantB.ID, f.ownerB.ID, "other-tenant.txt", []byte("Nope\n"))
		madeUp := uuid.NewString()

		var out attachedFilesOut
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID, "files": filesArg(theirs, good, png, otherTenant, madeUp),
		}, &out); isErr {
			t.Fatalf("attach_uploaded_files: %s", text)
		}
		if out.Added != 1 || len(out.Files) != 5 {
			t.Fatalf("result: %+v", out)
		}
		if row := out.Files[1]; row.Status != "added" || row.FileID == nil || row.Filename != "good.txt" || row.Error != "" {
			t.Errorf("good row = %+v", row)
		}
		if row := out.Files[2]; row.Status != "failed" || row.FileID != nil || !strings.Contains(row.Error, "unsupported file format") {
			t.Errorf("png row = %+v", row)
		}
		for _, i := range []int{0, 3, 4} {
			row := out.Files[i]
			if row.Status != "failed" || row.FileID != nil {
				t.Errorf("row %d was added: %+v", i, row)
			}
			assertOpaqueNotFound(t, row.Error)
		}
		names := projectFileNames(t, f, f.projectA.ID)
		for _, n := range names {
			if n == "theirs.txt" || n == "other-tenant.txt" || n == "picture.png" {
				t.Errorf("%s reached the project", n)
			}
		}
	})

	t.Run("refuses the call when no upload can be added", func(t *testing.T) {
		otherTenant := stageUpload(t, f, store, f.tenantB.ID, f.ownerB.ID, "theirs-only.txt", []byte("Nope\n"))
		isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID, "files": filesArg(uuid.NewString(), otherTenant),
		}, nil)
		if !isErr || !strings.Contains(text, "no file was added") {
			t.Errorf("all-failed call: %v %s", isErr, text)
		}
	})

	t.Run("refuses bad arguments before adding anything", func(t *testing.T) {
		before := len(projectFileNames(t, f, f.projectA.ID))
		tooMany := make([]string, mcp.MaxAttachFiles+1)
		for i := range tooMany {
			tooMany[i] = stage("many.txt", "Many\n")
		}
		dup := stage("dup.txt", "Dup\n")
		for name, files := range map[string][]map[string]any{
			"none":      {},
			"too many":  filesArg(tooMany...),
			"duplicate": filesArg(dup, dup),
		} {
			isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{"project_id": f.projectA.ID, "files": files}, nil)
			if !isErr || !(strings.Contains(text, "1 to 100") || strings.Contains(text, "listed twice")) {
				t.Errorf("%s: %v %s", name, isErr, text)
			}
		}
		if after := len(projectFileNames(t, f, f.projectA.ID)); after != before {
			t.Errorf("a refused call added files: %d -> %d", before, after)
		}
	})

	t.Run("refuses files that together pass the size limit before adding anything", func(t *testing.T) {
		defer mcp.SetAttachTotalBytesForTest(10)()
		before := len(projectFileNames(t, f, f.projectA.ID))
		isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID, "files": filesArg(stage("a.txt", "Alpha\n"), stage("b.txt", "Bravo\n")),
		}, nil)
		if !isErr || !strings.Contains(text, "together") {
			t.Errorf("over the total: %v %s", isErr, text)
		}
		if after := len(projectFileNames(t, f, f.projectA.ID)); after != before {
			t.Errorf("a refused call added files: %d -> %d", before, after)
		}
		var out attachedFilesOut
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID, "files": filesArg(stage("c.txt", "Char\n"), stage("d.txt", "Delta")),
		}, &out); isErr || out.Added != 2 {
			t.Errorf("at the total: %v %s %+v", isErr, text, out)
		}
	})

	t.Run("refuses another tenant's project and a read-only token", func(t *testing.T) {
		up := stage("guarded.txt", "Guarded\n")
		isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{"project_id": f.projectB.ID, "files": filesArg(up)}, nil)
		if !isErr {
			t.Fatal("attached to another tenant's project")
		}
		assertOpaqueNotFound(t, text)
		if isErr, _ := callTool(t, connect(t, f.url, f.tokenA), "openloc_attach_uploaded_files", map[string]any{"project_id": f.projectA.ID, "files": filesArg(up)}, nil); !isErr {
			t.Error("a read-only token attached files")
		}
		for _, n := range projectFileNames(t, f, f.projectB.ID) {
			if n == "guarded.txt" {
				t.Error("the file reached tenant B's project")
			}
		}
	})

	t.Run("a draft gets its files and no jobs", func(t *testing.T) {
		draft := seedDraftProject(t, f.q, f.tenantA.ID, "Draft with files")
		var out attachedFilesOut
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": draft.ID, "files": filesArg(stage("d1.txt", "One\n"), stage("d2.txt", "Two\n")),
		}, &out); isErr || !out.Draft || out.Added != 2 || out.Status != "done" {
			t.Fatalf("attach to draft: %v %s %+v", isErr, text, out)
		}
		jobs, err := f.q.ListJobsByProject(context.Background(), draft.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 0 {
			t.Fatalf("a draft got jobs before publishing: %+v", jobs)
		}
	})

}

// queueRecorder is the router's enqueuer, keeping the long tasks it is handed.
type queueRecorder struct {
	testutil.RecordingEnqueuer
	mu    sync.Mutex
	tasks []*asynq.Task
}

func (r *queueRecorder) EnqueueLongTask(task *asynq.Task, _ ...asynq.Option) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks = append(r.tasks, task)
	return nil
}

// With a queue, the tool answers before any file is added; the worker's run
// adds them, and openloc_get_attach_batch reports it.
func TestIntegrationMCPAttachUploadedFilesInBackground(t *testing.T) {
	store := file.NewMemoryStore()
	queue := &queueRecorder{}
	f := newFixtureWithRouter(t, func(pool *pgxpool.Pool) http.Handler {
		return apptest.NewTestRouterWith(pool, func(d *api.Deps) {
			d.Storage = store
			d.Enqueuer = queue
		})
	})
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	one := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "bg1.txt", []byte("One\n"))
	two := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "bg2.txt", []byte("Two\n"))

	var out attachedFilesOut
	if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
		"project_id": f.projectA.ID, "files": filesArg(one, two),
	}, &out); isErr {
		t.Fatalf("attach_uploaded_files: %s", text)
	}
	if out.Status != "queued" || out.Pending != 2 || out.Added != 0 || out.BatchID == 0 {
		t.Fatalf("answer: %+v", out)
	}
	for _, n := range projectFileNames(t, f, f.projectA.ID) {
		if n == "bg1.txt" || n == "bg2.txt" {
			t.Fatalf("%s was added before the run", n)
		}
	}
	if len(queue.tasks) != 1 || queue.tasks[0].Type() != attachbatch.TaskRun {
		t.Fatalf("queued tasks = %d", len(queue.tasks))
	}

	worker := attachbatch.New(f.pool, file.NewHandler(f.q, f.pool, store, &testutil.RecordingEnqueuer{}), store, nil)
	if err := worker.Handle(context.Background(), queue.tasks[0]); err != nil {
		t.Fatalf("run: %v", err)
	}
	var got attachedFilesOut
	if isErr, text := callTool(t, s, "openloc_get_attach_batch", map[string]any{"batch_id": out.BatchID}, &got); isErr {
		t.Fatalf("get_attach_batch: %s", text)
	}
	if got.Status != "done" || got.Added != 2 || got.Pending != 0 {
		t.Fatalf("after the run: %+v", got)
	}

	sB := connect(t, f.url, writeToken(t, f, f.tenantB.ID, f.ownerB.ID))
	isErr, text := callTool(t, sB, "openloc_get_attach_batch", map[string]any{"batch_id": out.BatchID}, nil)
	if !isErr {
		t.Fatal("tenant B read tenant A's batch")
	}
	assertOpaqueNotFound(t, text)
}

// A platform operator signed in as the org has no membership row there: the
// batch records the impersonation, so its run adds the files in their name.
func TestIntegrationMCPAttachUploadedFilesAsOperator(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	files := file.NewHandler(f.q, f.pool, store, &testutil.RecordingEnqueuer{})
	backend := mcp.NewDirectBackendWithPool(f.q, f.pool, nil, nil, mtengine.Languages{}, store)
	mcp.WireProjectOps(backend, mcp.ProjectOpsServices{Files: files, AttachBatches: attachbatch.New(f.pool, files, store, nil)})
	srv, err := mcp.NewServer(mcp.Deps{Backend: backend, Audit: f.q, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	operator := testutil.SeedIdentity(t, f.q, "attach-operator@test.com")
	up := stageUpload(t, f, store, f.tenantA.ID, operator.ID, "operator.txt", []byte("Operator\n"))
	ctx := auth.WithWriteGrant(auth.WithClaims(context.Background(), &auth.Claims{
		TenantID: f.tenantA.ID, UserID: operator.ID, Role: "owner", Impersonated: true,
	}))
	cs, err := srv.ConnectInProcess(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	isErr, text := callInProcess(t, cs, "openloc_attach_uploaded_files", map[string]any{
		"project_id": f.projectA.ID, "files": filesArg(up),
	})
	if isErr {
		t.Fatalf("attach as operator: %s", text)
	}
	var out attachedFilesOut
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("answer %q: %v", text, err)
	}
	if out.Added != 1 || out.Files[0].Status != "added" {
		t.Fatalf("operator's batch = %+v", out)
	}
}
