package cms_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/cms"
	"openloc/internal/extension"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
)

// Sync all files again takes in every listed item, also the ones taken in
// before, and makes a project of the supported ones. It changes nothing for
// later syncs: the next plain sync still finds no changes.
func TestIntegrationCMSSyncAllTakesEveryItemAgain(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "syncall")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	f.cms.set("b", jsonItem("en/home.json", "v1", "Home"))
	f.cms.set("c", fakeItem{path: "en/app.yaml", version: "v1", filename: "app.yaml", content: []byte("title: App\n")})

	first := f.syncNow(t, c.ID)
	if first.Status != "succeeded" || first.ProjectID == nil {
		t.Fatalf("first sync = %+v, want succeeded with a project", first)
	}
	if run := f.syncNow(t, c.ID); run.Status != "no_changes" {
		t.Fatalf("second sync = %+v, want no_changes", run)
	}

	run := f.syncAll(t, c.ID)
	if run.Status != "succeeded" || run.ItemsSeen != 3 || run.ItemsChanged != 3 || run.ProjectID == nil || *run.ProjectID == *first.ProjectID {
		t.Fatalf("sync all = %+v, want succeeded with 3 seen, 3 changed and a new project", run)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Path != "en/app.yaml" {
		t.Errorf("skipped = %+v, want only en/app.yaml", run.Skipped)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, *run.ProjectID); n != 2 {
		t.Errorf("the new project has %d files, want 2", n)
	}

	if run := f.syncNow(t, c.ID); run.Status != "no_changes" || run.ProjectID != nil {
		t.Errorf("a plain sync after sync all = %+v, want no_changes", run)
	}
}

// Sync all files again on a connection with more items than one sync takes:
// the first sync takes the first ones, and the next plain syncs take the
// rest, so every file comes in.
func TestIntegrationCMSSyncAllReachesItemsPastOneSync(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer cms.SetMaxChangedPerSync(2)()
	f := newFixture(t, pool, q, "syncallcap")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/a.json", "v1", "A"))
	f.cms.set("b", jsonItem("en/b.json", "v1", "B"))
	f.cms.set("c", jsonItem("en/c.json", "v1", "C"))
	if run := f.syncNow(t, c.ID); run.ItemsChanged != 2 {
		t.Fatalf("first sync = %+v, want 2 changed", run)
	}
	if run := f.syncNow(t, c.ID); run.ItemsChanged != 1 {
		t.Fatalf("second sync = %+v, want the last item", run)
	}

	if run := f.syncAll(t, c.ID); run.ItemsChanged != 2 {
		t.Fatalf("sync all = %+v, want the first 2 items", run)
	}
	if run := f.syncNow(t, c.ID); run.Status != "succeeded" || run.ItemsChanged != 1 {
		t.Fatalf("the plain sync after sync all = %+v, want the item sync all left out", run)
	}
	if run := f.syncNow(t, c.ID); run.Status != "no_changes" {
		t.Errorf("then = %+v, want no_changes", run)
	}
}

// An item whose connector gives no version is taken in once: a sync after it
// finds no changes, until Sync all files again.
func TestIntegrationCMSItemWithoutVersion(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "noversion")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/a.json", "", "A"))
	if run := f.syncNow(t, c.ID); run.ItemsChanged != 1 {
		t.Fatalf("first sync = %+v, want 1 changed", run)
	}
	if run := f.syncNow(t, c.ID); run.Status != "no_changes" {
		t.Fatalf("second sync = %+v, want no_changes", run)
	}
	if run := f.syncAll(t, c.ID); run.ItemsChanged != 1 {
		t.Errorf("sync all = %+v, want the item again", run)
	}
}

// The option is checked: a body that is not {"all": bool} is refused and
// starts no sync.
func TestIntegrationCMSSyncRejectsABadBody(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "syncbody")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))

	path := fmt.Sprintf("/api/integrations/connections/%d/sync", c.ID)
	for _, body := range []any{map[string]any{"all": "yes"}, []int{1}} {
		testutil.AssertStatus(t, f.do(t, http.MethodPost, path, body, f.pm, "project_manager"), http.StatusBadRequest)
	}
	if runs := f.runs(t, c.ID); len(runs) != 0 {
		t.Errorf("a refused request started %d syncs", len(runs))
	}
}

// longQueue keeps the long tasks it is given.
type longQueue struct {
	mu    sync.Mutex
	tasks []*asynq.Task
}

func (q *longQueue) EnqueueLongTask(task *asynq.Task, _ ...asynq.Option) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.tasks = append(q.tasks, task)
	return nil
}

func (q *longQueue) EnqueueConnectorTask(*asynq.Task, ...asynq.Option) error { return nil }

// A queued Sync all files again takes in every item when the worker runs it.
func TestIntegrationCMSSyncAllThroughTheQueue(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "syncallq")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	if run := f.syncNow(t, c.ID); run.Status != "succeeded" {
		t.Fatalf("first sync = %+v", run)
	}

	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	queue := &longQueue{}
	queued := cms.New(cms.Deps{
		Queries: q, Pool: pool, Encryptor: enc,
		Extensions: extension.NewService(q, f.store, enc, extension.NewRuntime(f.cms.srv.Client(), nil)),
		Queue:      queue,
	})
	if err := queued.RequestSync(ctx, f.tenantID, c.ID, f.pm.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(queue.tasks) != 1 {
		t.Fatalf("%d tasks queued, want 1", len(queue.tasks))
	}
	mux := asynq.NewServeMux()
	f.svc.RegisterHandlers(mux)
	if err := mux.ProcessTask(ctx, queue.tasks[0]); err != nil {
		t.Fatal(err)
	}
	if run := f.runs(t, c.ID)[0]; run.Status != "succeeded" || run.ItemsChanged != 1 {
		t.Errorf("the queued sync all = %+v, want succeeded with 1 changed item", run)
	}
}
