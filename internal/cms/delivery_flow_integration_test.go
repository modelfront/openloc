package cms_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/cms"
	"openloc/internal/extension"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
)

// withTestTrigger installs a test-only trigger and returns its drop, to
// defer right away: the package's tests share one database, so the trigger
// goes with the test even when it fails first. (Deferred after the pool's
// cleanup, it runs before the pool closes.)
func withTestTrigger(t *testing.T, f *fixture, name, table, timing, body string) (drop func()) {
	t.Helper()
	drop = func() {
		if _, err := f.pool.Exec(context.Background(), fmt.Sprintf(`
			DROP TRIGGER IF EXISTS %[1]s ON %[2]s; DROP FUNCTION IF EXISTS %[1]s();`, name, table)); err != nil {
			t.Errorf("drop test trigger %s: %v", name, err)
		}
	}
	if _, err := f.pool.Exec(context.Background(), fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN %[4]s END $$;
		CREATE TRIGGER %[1]s %[3]s ON %[2]s FOR EACH ROW EXECUTE FUNCTION %[1]s();`, name, table, timing, body)); err != nil {
		drop()
		t.Fatal(err)
	}
	return drop
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// A group marked queued is not delivered again by the sweep until the mark
// passes; the delivery clears the mark.
func TestIntegrationCMSQueuedGroupWaits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "queued")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")

	f.exec(t, `UPDATE cms_deliveries SET queued_until = now() + interval '5 minutes' WHERE job_id = $1`, frJob)
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Fatalf("a group marked queued was delivered again: %d pushes", n)
	}
	f.exec(t, `UPDATE cms_deliveries SET queued_until = now() - interval '1 minute' WHERE job_id = $1`, frJob)
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Fatalf("a group whose mark passed: %d pushes, want 1", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_deliveries WHERE job_id = $1 AND queued_until IS NULL`, frJob); n != 1 {
		t.Error("the delivery kept its queued mark")
	}
}

// One delivery takes at most the per-delivery limit; the rest of the group
// goes with the next sweeps.
func TestIntegrationCMSDeliveryLimitPerTask(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer cms.SetMaxRowsPerDelivery(2)()
	f := newFixture(t, pool, q, "limit")
	for i := 0; i < 5; i++ {
		f.cms.set(fmt.Sprintf("i%d", i), jsonItem(fmt.Sprintf("en/f%d.json", i), "v1", "Text"))
	}
	c := f.create(t, "Site")
	run := f.syncNow(t, c.ID)
	f.exec(t, `UPDATE jobs SET status = 'completed' WHERE target_language = 'fr' AND file_id IN (SELECT id FROM files WHERE project_id = $1)`, *run.ProjectID)
	delivered := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM cms_deliveries WHERE project_id = $1 AND status = 'delivered'`, *run.ProjectID)
	}
	for _, want := range []int64{2, 4, 5} {
		f.sweep(t)
		if got := delivered(); got != want {
			t.Fatalf("delivered after a sweep = %d, want %d", got, want)
		}
	}
}

// A job reopened before its delivery was pushed is not pushed until it
// completes again.
func TestIntegrationCMSReopenedBeforePush(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "reopenpending")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	f.setJobStatus(t, frJob, "in_progress")
	if status, _ := f.deliveryStatus(t, frJob); status != "reopened" {
		t.Fatalf("a pending delivery of a reopened job = %q, want reopened", status)
	}
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Fatalf("a reopened job was pushed: %d pushes", n)
	}
	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Errorf("after completing again: %d pushes, want 1", n)
	}
}

// A job that completes before its file is linked to its item still gets its
// delivery: the link creates it.
func TestIntegrationCMSCompletedBeforeLink(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "beforelink")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	// Completes the file's jobs just before its link is written.
	defer withTestTrigger(t, f, "complete_before_link", "cms_files", "BEFORE INSERT",
		`UPDATE jobs SET status = 'completed' WHERE file_id = NEW.file_id; RETURN NEW;`)()
	run := f.syncNow(t, c.ID)
	if run.Status != "succeeded" {
		t.Fatalf("sync = %+v", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_deliveries WHERE project_id = $1 AND status = 'pending'`, *run.ProjectID); n != 2 {
		t.Fatalf("%d pending deliveries, want 2 (fr, de)", n)
	}
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 2 {
		t.Errorf("%d pushes, want one per language", n)
	}
}

// Two languages of one project are never pushed at once: while the first
// delivery pushes, the second leaves its rows due and unqueued, and the next
// sweep pushes them.
func TestIntegrationCMSOneDeliveryPerProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "perproject")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	run := f.syncNow(t, c.ID)
	f.exec(t, `UPDATE jobs SET status = 'completed' WHERE file_id IN (SELECT id FROM files WHERE project_id = $1)`, *run.ProjectID)
	// As the sweep leaves them: both groups marked queued.
	f.exec(t, `UPDATE cms_deliveries SET queued_until = now() + interval '10 minutes' WHERE project_id = $1`, *run.ProjectID)
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	f.cms.setPushGate(g)

	first := make(chan error, 1)
	go func() { first <- f.svc.Deliver(ctx, f.tenantID, *run.ProjectID, "fr") }()
	<-g.started // the fr push is in flight and holds the project lock
	if err := f.svc.Deliver(ctx, f.tenantID, *run.ProjectID, "de"); err != nil {
		t.Fatal(err)
	}
	var deStatus string
	var deQueued bool
	if err := pool.QueryRow(ctx, `
		SELECT d.status, d.queued_until IS NOT NULL FROM cms_deliveries d JOIN jobs j ON j.id = d.job_id
		WHERE d.project_id = $1 AND j.target_language = 'de'`, *run.ProjectID).Scan(&deStatus, &deQueued); err != nil {
		t.Fatal(err)
	}
	if deStatus != "pending" || deQueued {
		t.Errorf("de while fr pushes: %s, queued %v; want pending and not queued", deStatus, deQueued)
	}
	f.cms.setPushGate(nil)
	close(g.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if n := len(f.cms.pushed()); n != 1 {
		t.Fatalf("%d pushes while one language held the project, want 1", n)
	}
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 2 {
		t.Errorf("after the next sweep: %d pushes, want 2", n)
	}
}

// stubQueue records connector tasks and refuses the ones for refuseLang.
type stubQueue struct {
	mu         sync.Mutex
	refuseLang string
	queued     []string
}

func (q *stubQueue) EnqueueLongTask(*asynq.Task, ...asynq.Option) error { return nil }

func (q *stubQueue) EnqueueConnectorTask(task *asynq.Task, _ ...asynq.Option) error {
	var p struct {
		TargetLanguage string `json:"target_language"`
	}
	if err := json.Unmarshal(task.Payload(), &p); err != nil {
		return err
	}
	if p.TargetLanguage == q.refuseLang {
		return errors.New("queue refused")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queued = append(q.queued, p.TargetLanguage)
	return nil
}

// A group the queue refuses is due again at once; the sweep still queues
// the others and reports the failure.
func TestIntegrationCMSSweepEnqueueFailure(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "enqueuefail")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	run := f.syncNow(t, c.ID)
	f.exec(t, `UPDATE jobs SET status = 'completed' WHERE file_id IN (SELECT id FROM files WHERE project_id = $1)`, *run.ProjectID)
	// The refused group is due first, so a sweep that stopped at the first
	// refusal would never reach de.
	f.exec(t, `UPDATE cms_deliveries SET next_attempt_at = now() - interval '1 minute' WHERE project_id = $1 AND target_language = 'fr'`, *run.ProjectID)

	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	queue := &stubQueue{refuseLang: "fr"}
	svc := cms.New(cms.Deps{
		Queries: q, Pool: pool, Encryptor: enc,
		Extensions: extension.NewService(q, f.store, enc, extension.NewRuntime(f.cms.srv.Client(), nil)),
		Queue:      queue,
	})
	if err := svc.SweepDeliveries(ctx); err == nil {
		t.Error("the sweep hid the refused enqueue")
	}
	if fmt.Sprint(queue.queued) != "[de]" {
		t.Errorf("queued %v, want only de", queue.queued)
	}
	queued := func(lang string) bool {
		var v bool
		if err := pool.QueryRow(ctx, `
			SELECT d.queued_until IS NOT NULL FROM cms_deliveries d JOIN jobs j ON j.id = d.job_id
			WHERE d.project_id = $1 AND j.target_language = $2`, *run.ProjectID, lang).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if queued("fr") || !queued("de") {
		t.Errorf("queued marks: fr %v, de %v; want fr cleared, de kept", queued("fr"), queued("de"))
	}
}

// Files that landed but could not be recorded as delivered fail the run with
// that reason and stay due within the retry limit.
func TestIntegrationCMSMarkDeliveredFails(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "markfail")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	defer withTestTrigger(t, f, "refuse_delivered", "cms_deliveries", "BEFORE UPDATE",
		`IF NEW.status = 'delivered' THEN RAISE EXCEPTION 'refused'; END IF; RETURN NEW;`)()
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Fatalf("%d pushes, want 1", n)
	}
	r := f.runs(t, c.ID)[0]
	if r.Status != "failed" || !strings.Contains(r.Error, "could not be recorded") {
		t.Errorf("run = %+v, want failed: could not be recorded", r)
	}
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 1 {
		t.Errorf("delivery = %s with %d attempts, want pending with 1", status, attempts)
	}
}
