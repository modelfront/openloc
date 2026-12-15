package file_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// vendorDraft is a draft (en → de) whose human steps default to a vendor
// with an admin and a project manager, holding one.json and two.json.
type vendorDraft struct {
	pool                *pgxpool.Pool
	router              http.Handler
	tenant, vendor      db.Tenant
	pm, admin, vendorPM db.User
	id                  int64
	files               []int64
}

func newVendorDraft(t *testing.T) vendorDraft {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	d := vendorDraft{pool: pool}
	d.router, _ = apptest.NewTestRouterWithNotifications(pool, file.NewMemoryStore(), nil)
	d.tenant = testutil.SeedTenant(t, q, "Publisher")
	d.pm = testutil.SeedUserWithRole(t, q, d.tenant.ID, "pm@publisher.test", "pass", "project_manager")
	d.vendor = testutil.SeedVendorTenant(t, q, d.tenant.ID, "Vendor One")
	d.admin = testutil.SeedUserWithRole(t, q, d.vendor.ID, "admin@vendor.test", "pass", "admin")
	d.vendorPM = testutil.SeedUserWithRole(t, q, d.vendor.ID, "pm@vendor.test", "pass", "project_manager")

	rec := testutil.DoRequestWithRole(t, d.router, "POST", "/api/projects", map[string]any{
		"status": "draft", "name": "Vendor draft", "source_language": "en", "target_languages": []string{"de"},
		"workflow_id": testutil.LibraryWorkflow(t, q, d.tenant.ID),
	}, d.pm.ID, d.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	d.id = created.Data.ID
	if _, err := pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1, default_assignee = NULL
		WHERE settings_profile_id = (SELECT settings_profile_id FROM projects WHERE id = $2) AND step_type IN ('human', 'hybrid')`, d.vendor.ID, d.id); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.json", "two.json"} {
		rec := testutil.DoFileUploadWithRole(t, d.router, fmt.Sprintf("/api/projects/%d/files", d.id), name, `{"a": "Hello world"}`, d.pm.ID, d.tenant.ID, "project_manager")
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var up struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &up)
		d.files = append(d.files, up.Data.ID)
	}
	return d
}

func (d vendorDraft) publish(t *testing.T, want int) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, d.router, "POST", fmt.Sprintf("/api/projects/%d/publish", d.id), map[string]any{"analyze": false}, d.pm.ID, d.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, want)
}

// notices counts the vendor_task_received notices of the vendor's managers.
func (d vendorDraft) notices(t *testing.T) int64 {
	t.Helper()
	return testutil.CountRows(t, d.pool, `SELECT count(*) FROM notifications WHERE event_type = 'vendor_task_received' AND tenant_id = $1 AND user_id = ANY($2)`,
		d.vendor.ID, []int64{d.admin.ID, d.vendorPM.ID})
}

// openTasks counts the vendor's open tasks in the draft's files.
func (d vendorDraft) openTasks(t *testing.T, files []int64) int64 {
	t.Helper()
	return testutil.CountRows(t, d.pool, `SELECT count(*) FROM job_step_assignments jsa JOIN jobs j ON j.id = jsa.job_id
		WHERE j.file_id = ANY($1) AND jsa.vendor_tenant_id = $2 AND jsa.status IN ('pending', 'in_progress')`, files, d.vendor.ID)
}

// wantCountNotice checks each manager has one notice naming n tasks.
func (d vendorDraft) wantCountNotice(t *testing.T, n int64) {
	t.Helper()
	want := fmt.Sprintf("%d tasks", n)
	for _, u := range []int64{d.admin.ID, d.vendorPM.ID} {
		if got := testutil.CountRows(t, d.pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received' AND subject LIKE '%' || $2 || '%'`, u, want); got != 1 {
			t.Errorf("user %d: %d notices naming %q, want 1", u, got, want)
		}
	}
}

// Publishing tells each of the vendor's managers once, with the tasks of
// every file, and a publish retried after its files are done tells nobody
// again.
func TestIntegrationDraftPublishTellsTheVendorOnce(t *testing.T) {
	d := newVendorDraft(t)
	d.publish(t, http.StatusOK)
	testutil.WaitFor(t, func() bool { return d.notices(t) >= 2 }, "the vendor's notices")
	open := d.openTasks(t, d.files)
	if open < 2 {
		t.Fatalf("%d open vendor tasks after publish, want one per file at least", open)
	}
	d.wantCountNotice(t, open)

	// A retry of a publish whose files are done: back to draft, publish again.
	if _, err := d.pool.Exec(context.Background(), `UPDATE projects SET status = 'draft' WHERE id = $1`, d.id); err != nil {
		t.Fatal(err)
	}
	d.publish(t, http.StatusOK)
	testutil.Settle()
	if n := d.notices(t); n != 2 {
		t.Errorf("%d vendor notices after the retry, want the first publish's 2", n)
	}
}

// A publish that fails on its second file still tells the vendor about the
// first file's tasks; the retry tells it about the second file's.
func TestIntegrationDraftPublishFailingHalfwayTellsTheVendor(t *testing.T) {
	d := newVendorDraft(t)
	ctx := context.Background()
	var path string
	if err := d.pool.QueryRow(ctx, `SELECT storage_path FROM files WHERE id = $1`, d.files[1]).Scan(&path); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, `UPDATE files SET storage_path = 'missing/two.json' WHERE id = $1`, d.files[1]); err != nil {
		t.Fatal(err)
	}
	d.publish(t, http.StatusInternalServerError)
	testutil.WaitFor(t, func() bool { return d.notices(t) >= 2 }, "the first file's notices")
	d.wantCountNotice(t, d.openTasks(t, d.files[:1]))

	if _, err := d.pool.Exec(ctx, `UPDATE files SET storage_path = $1 WHERE id = $2`, path, d.files[1]); err != nil {
		t.Fatal(err)
	}
	d.publish(t, http.StatusOK)
	testutil.WaitFor(t, func() bool { return d.notices(t) >= 4 }, "the second file's notices")
	testutil.Settle()
	if n := d.notices(t); n != 4 {
		t.Errorf("%d vendor notices, want 2 per publish", n)
	}
	// The retry names the second file's tasks only, never both files'.
	second, both := d.openTasks(t, d.files[1:]), d.openTasks(t, d.files)
	for _, u := range []int64{d.admin.ID, d.vendorPM.ID} {
		var subject string
		if err := d.pool.QueryRow(ctx, `SELECT subject FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received' ORDER BY id DESC LIMIT 1`, u).Scan(&subject); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(subject, fmt.Sprintf(" %d tasks", second)) || strings.Contains(subject, fmt.Sprintf(" %d tasks", both)) {
			t.Errorf("user %d: the retry's notice says %q, want %d tasks", u, subject, second)
		}
	}
}
