package cms_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/cms"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A connection another sync holds answers 409 on Sync now and syncs nothing;
// a claim older than the sync timeout was cut off and is taken over.
func TestIntegrationCMSSyncClaim(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "claim")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	path := fmt.Sprintf("/api/integrations/connections/%d/sync", c.ID)

	if _, err := pool.Exec(ctx, `UPDATE cms_connections SET sync_started_at = now() WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.do(t, http.MethodPost, path, nil, f.pm, "project_manager"), http.StatusConflict)
	// A queued or scheduled sync reaches Sync itself: the claim refuses it.
	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); !errors.Is(err, cms.ErrSyncQueued) {
		t.Fatalf("Sync while another holds the connection: err = %v, want ErrSyncQueued", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_runs WHERE connection_id = $1`, c.ID); n != 0 {
		t.Fatalf("a sync ran while another held the connection: %d runs", n)
	}

	if _, err := pool.Exec(ctx, `UPDATE cms_connections SET sync_started_at = now() - interval '3 hours' WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	if run := f.syncNow(t, c.ID); run.Status != "succeeded" {
		t.Fatalf("a sync after an abandoned claim = %+v, want succeeded", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND sync_started_at IS NULL`, c.ID); n != 1 {
		t.Error("the finished sync kept its claim")
	}
}

// A sync longer than the closing writes' time limit still records its run
// and frees the connection: that limit starts when the sync ends.
func TestIntegrationCMSSlowSyncRecordsItsEnd(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer cms.SetClosingTimeout(300 * time.Millisecond)()
	f := newFixture(t, pool, q, "slowsync")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	f.cms.setItemsDelay(900 * time.Millisecond)

	run, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil)
	if err != nil {
		t.Fatalf("slow sync: %v", err)
	}
	if run.Status != "succeeded" {
		t.Errorf("slow sync status = %q, want succeeded", run.Status)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_runs WHERE connection_id = $1 AND status = 'succeeded'`, c.ID); n != 1 {
		t.Errorf("succeeded runs recorded = %d, want 1", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND sync_started_at IS NULL`, c.ID); n != 1 {
		t.Error("the slow sync kept its claim on the connection")
	}
}

// The sweep fails a run a timeout or a restart left running.
func TestIntegrationCMSSweepFailsStaleRuns(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "stale")
	c := f.create(t, "Site")
	if _, err := pool.Exec(ctx, `
		INSERT INTO cms_runs (tenant_id, connection_id, kind, started_at) VALUES
		($1, $2, 'sync', now() - interval '3 hours'), ($1, $2, 'sync', now())`, f.tenantID, c.ID); err != nil {
		t.Fatal(err)
	}
	f.sweep(t)
	runs := f.runs(t, c.ID)
	if len(runs) != 2 || runs[0].Status != "running" || runs[1].Status != "failed" || !strings.Contains(runs[1].Error, "cut off") {
		t.Errorf("runs after the sweep = %+v, want the fresh one still running and the old one failed", runs)
	}
}

// A project deleted while its delivery waits for a retry fails the delivery
// with a reason instead of leaving it pending.
func TestIntegrationCMSDeliveryOfDeletedProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "deleted")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	projectID, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	f.cms.setPushStatus(http.StatusBadGateway)
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "pending" {
		t.Fatalf("after a 502: %s, want pending", status)
	}

	if _, err := pool.Exec(ctx, `UPDATE projects SET deleted_at = now() WHERE id = $1`, projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE cms_deliveries SET next_attempt_at = now() WHERE job_id = $1`, frJob); err != nil {
		t.Fatal(err)
	}
	f.sweep(t)
	var status, msg string
	if err := pool.QueryRow(ctx, `SELECT status, error FROM cms_deliveries WHERE job_id = $1`, frJob).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(msg, "project was deleted") {
		t.Errorf("delivery of a deleted project: %s %q, want failed with the reason", status, msg)
	}
}

// A project in Trash fails its waiting delivery like a deleted one, and a
// restore from Trash retries it.
func TestIntegrationCMSDeliveryOfProjectRestoredFromTrash(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "trashed")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	projectID, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	f.cms.setPushStatus(http.StatusBadGateway)
	f.sweep(t)

	path := fmt.Sprintf("/api/projects/%d", projectID)
	testutil.AssertStatus(t, testutil.DoRequest(t, f.router, "DELETE", path, nil, f.owner.ID, f.tenantID), http.StatusNoContent)
	if _, err := pool.Exec(ctx, `UPDATE cms_deliveries SET next_attempt_at = now() WHERE job_id = $1`, frJob); err != nil {
		t.Fatal(err)
	}
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "failed" {
		t.Fatalf("delivery while in Trash: %s, want failed", status)
	}

	// Another tenant, or another project of this one, retries nothing of it.
	other := testutil.SeedTenant(t, q, "trashed-other")
	elsewhere := testutil.SeedProject(t, q, f.tenantID, "Elsewhere", "en", []string{"fr"})
	for _, p := range []db.RearmProjectCMSDeliveriesParams{
		{TenantID: other.ID, ProjectID: projectID},
		{TenantID: f.tenantID, ProjectID: elsewhere.ID},
	} {
		if err := q.RearmProjectCMSDeliveries(ctx, p); err != nil {
			t.Fatal(err)
		}
		if status, _ := f.deliveryStatus(t, frJob); status != "failed" {
			t.Fatalf("rearm for tenant %d, project %d: %s, want failed", p.TenantID, p.ProjectID, status)
		}
	}

	testutil.AssertStatus(t, testutil.DoRequest(t, f.router, "POST", path+"/restore", nil, f.owner.ID, f.tenantID), http.StatusOK)
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 0 {
		t.Errorf("delivery after restore: %s after %d attempts, want pending afresh", status, attempts)
	}
}

// A project with more files than one push carries goes out in several
// pushes, and every job is delivered.
func TestIntegrationCMSDeliveryInChunks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "chunks")
	const perPush, files = 2, 3
	defer cms.SetMaxPushFiles(perPush)()
	for i := 0; i < files; i++ {
		f.cms.set(fmt.Sprintf("i%02d", i), jsonItem(fmt.Sprintf("en/f%02d.json", i), "v1", "Text"))
	}
	c := f.create(t, "Site")
	run := f.syncNow(t, c.ID)
	if run.ProjectID == nil || run.ItemsChanged != files {
		t.Fatalf("sync = %+v, want a project with %d files", run, files)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE jobs SET status = 'completed' WHERE target_language = 'fr'
		AND file_id IN (SELECT id FROM files WHERE project_id = $1)`, *run.ProjectID); err != nil {
		t.Fatal(err)
	}
	f.sweep(t)
	pushes := f.cms.pushed()
	if len(pushes) != 2 || len(pushes[0].Files) != perPush || len(pushes[1].Files) != files-perPush {
		sizes := []int{}
		for _, p := range pushes {
			sizes = append(sizes, len(p.Files))
		}
		t.Fatalf("pushes carried %v files, want [%d %d]", sizes, perPush, files-perPush)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_deliveries WHERE project_id = $1 AND status = 'delivered'`, *run.ProjectID); n != files {
		t.Errorf("%d deliveries delivered, want %d", n, files)
	}
	if latest := f.runs(t, c.ID)[0]; latest.Kind != "deliver" || latest.ItemsChanged != files || latest.Status != "succeeded" {
		t.Errorf("delivery run = %+v, want one succeeded run of %d files", latest, files)
	}
}

// A sync whose every fetched file is refused leaves no empty project
// behind: the run reads no changes and lists the files as skipped.
func TestIntegrationCMSSyncAllFilesRefused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "refused")
	f.cms.set("a", fakeItem{path: "en/broken.json", version: "v1", filename: "broken.json", content: []byte("{not json")})
	c := f.create(t, "Site")
	live := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL`, f.tenantID)
	}
	before := live()
	run := f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ProjectID != nil || len(run.Skipped) != 1 {
		t.Fatalf("sync of only refused files = %+v, want no_changes, no project, one skipped file", run)
	}
	if got := live(); got != before {
		t.Errorf("live projects %d → %d: an empty project was left", before, got)
	}
}

// A link from the connector that is not an https URL is not stored or shown.
func TestIntegrationCMSDeliveryDropsUnsafeLink(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "link")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	f.cms.setPushURL("javascript:alert(1)")
	f.sweep(t)
	run := f.runs(t, c.ID)[0]
	if run.Status != "succeeded" || run.ExternalURL != "" {
		t.Errorf("delivery run = %+v, want succeeded with no link", run)
	}
}

// Two deliveries of one group at once push it once: the first leases the
// rows, the second finds none.
func TestIntegrationCMSDeliveryLease(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "lease")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	projectID, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	f.cms.setPushGate(g)

	first := make(chan error, 1)
	go func() { first <- f.svc.Deliver(ctx, f.tenantID, projectID, "fr") }()
	<-g.started // the first push is in flight with its rows leased
	second := make(chan error, 1)
	go func() { second <- f.svc.Deliver(ctx, f.tenantID, projectID, "fr") }()
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-g.started:
		t.Error("the second delivery pushed while the first held the rows")
	case <-time.After(10 * time.Second):
		t.Fatal("the second delivery waited for the first instead of finding no rows")
	}
	f.cms.setPushGate(nil)
	close(g.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if n := len(f.cms.pushed()); n != 1 {
		t.Errorf("two deliveries at once pushed %d times, want 1", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_runs WHERE connection_id = $1 AND kind = 'deliver'`, c.ID); n != 1 {
		t.Errorf("%d delivery runs, want 1", n)
	}
}

// When a new file cannot be linked to its item, the file is removed and the
// item stays unrecorded, so the next sync takes it in again; a project that
// got no file is removed too.
func TestIntegrationCMSSyncUnlinkedFile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "unlinked")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")

	// The package's tests share one database: the trigger goes with the
	// test, also when it fails before dropping it.
	defer func() {
		if _, err := pool.Exec(context.Background(), `
			DROP TRIGGER IF EXISTS refuse_cms_file ON cms_files;
			DROP FUNCTION IF EXISTS refuse_cms_file();`); err != nil {
			t.Errorf("drop the test trigger: %v", err)
		}
	}()
	if _, err := pool.Exec(ctx, `
		CREATE OR REPLACE FUNCTION refuse_cms_file() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'cms file refused'; END $$;
		CREATE TRIGGER refuse_cms_file BEFORE INSERT ON cms_files FOR EACH ROW EXECUTE FUNCTION refuse_cms_file();`); err != nil {
		t.Fatal(err)
	}
	live := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL`, f.tenantID)
	}
	before := live()
	run := f.syncNow(t, c.ID)
	if run.Status != "failed" {
		t.Fatalf("a sync whose link failed = %+v, want failed", run)
	}
	if got := live(); got != before {
		t.Errorf("live projects %d → %d: the empty project was left", before, got)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files fl JOIN projects p ON p.id = fl.project_id WHERE p.tenant_id = $1 AND fl.name = 'app.json'`, f.tenantID); n != 0 {
		t.Errorf("%d unlinked files left", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_items WHERE connection_id = $1`, c.ID); n != 0 {
		t.Errorf("the item was recorded although its file was removed")
	}

	if _, err := pool.Exec(ctx, `DROP TRIGGER refuse_cms_file ON cms_files`); err != nil {
		t.Fatal(err)
	}
	if run := f.syncNow(t, c.ID); run.Status != "succeeded" || run.ItemsChanged != 1 {
		t.Errorf("the next sync = %+v, want it to take the file in again", run)
	}
}
