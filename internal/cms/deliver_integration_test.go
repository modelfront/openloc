package cms_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/cms"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// syncedJob syncs one item and returns the project and its job for lang.
func (f *fixture) syncedJob(t *testing.T, connID int64, lang string) (projectID, jobID int64) {
	t.Helper()
	run := f.syncNow(t, connID)
	if run.ProjectID == nil {
		t.Fatalf("the sync created no project: %+v", run)
	}
	err := f.pool.QueryRow(context.Background(), `
		SELECT j.id FROM jobs j JOIN files fl ON fl.id = j.file_id
		WHERE fl.project_id = $1 AND j.target_language = $2`, *run.ProjectID, lang).Scan(&jobID)
	if err != nil {
		t.Fatalf("find the %s job: %v", lang, err)
	}
	// The project list's Platform filter files it under Integration.
	if p, err := f.q.GetProject(context.Background(), db.GetProjectParams{ID: *run.ProjectID, TenantID: f.tenantID}); err != nil || p.CreatedVia != "integration" {
		t.Errorf("created_via = %q (err %v), want integration", p.CreatedVia, err)
	}
	return *run.ProjectID, jobID
}

func (f *fixture) setJobStatus(t *testing.T, jobID int64, status string) {
	t.Helper()
	if err := f.q.UpdateJobStatus(context.Background(), db.UpdateJobStatusParams{ID: jobID, Status: status, CurrentStep: status}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) sweep(t *testing.T) {
	t.Helper()
	if err := f.svc.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
}

func (f *fixture) nextAttempt(t *testing.T, jobID int64) time.Time {
	t.Helper()
	var at time.Time
	if err := f.pool.QueryRow(context.Background(),
		`SELECT next_attempt_at FROM cms_deliveries WHERE job_id = $1`, jobID).Scan(&at); err != nil {
		t.Fatalf("read the next attempt of job %d: %v", jobID, err)
	}
	return at
}

func (f *fixture) deliveryStatus(t *testing.T, jobID int64) (status string, attempts int32) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(),
		`SELECT status, attempts FROM cms_deliveries WHERE job_id = $1`, jobID).Scan(&status, &attempts); err != nil {
		t.Fatalf("read the delivery of job %d: %v", jobID, err)
	}
	return status, attempts
}

// A completed job is pushed once, with its translated file, its language
// and its project; sweeping again pushes nothing new. A job that is reopened
// and completed again is pushed again.
func TestIntegrationCMSDeliversCompletedJobs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "deliver")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	projectID, frJob := f.syncedJob(t, c.ID, "fr")

	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Fatalf("%d pushes before any job completed", n)
	}

	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	pushes := f.cms.pushed()
	if len(pushes) != 1 {
		t.Fatalf("%d pushes after the fr job completed, want 1", len(pushes))
	}
	p := pushes[0]
	if p.Context.TargetLang != "fr" || len(p.Files) != 1 || p.Files[0].SourcePath != "en/app.json" ||
		p.Files[0].ItemID != "a" || !strings.Contains(string(p.Files[0].Content), "title") {
		t.Errorf("push = %+v, want the fr file of en/app.json", p)
	}
	if p.Meta.ProjectID != strconv.FormatInt(projectID, 10) || p.Meta.ConnectionName != "Site" ||
		p.Meta.ProjectURL != fmt.Sprintf("https://app.example.com/projects/%d", projectID) {
		t.Errorf("push meta = %+v, want project %d of connection Site", p.Meta, projectID)
	}
	if status, _ := f.deliveryStatus(t, frJob); status != "delivered" {
		t.Errorf("delivery status = %q, want delivered", status)
	}
	if run := f.runs(t, c.ID)[0]; run.Kind != "deliver" || run.Status != "succeeded" ||
		run.TargetLanguage != "fr" || run.ExternalURL != "https://cms.example.com/pr/1" {
		t.Errorf("delivery run = %+v, want a succeeded fr delivery with the pull request link", run)
	}

	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Fatalf("a second sweep pushed again: %d pushes", n)
	}

	f.setJobStatus(t, frJob, "in_progress")
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "reopened" {
		t.Errorf("a reopened job's delivery = %q, want reopened", status)
	}
	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 2 {
		t.Errorf("a job completed again was pushed %d times in all, want 2", n)
	}
}

// A push the content system fails is tried again later with a delay; one it
// refuses (a 4xx) fails for good until an admin saves the connection again.
func TestIntegrationCMSDeliveryRetriesAndFailures(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "retry")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")

	f.cms.setPushStatus(http.StatusBadGateway)
	f.sweep(t)
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 1 {
		t.Fatalf("after a 502: %s with %d attempts, want pending with 1", status, attempts)
	}
	if run := f.runs(t, c.ID)[0]; run.Status != "failed" || !strings.Contains(run.Error, "tried again") {
		t.Errorf("the failed delivery run = %+v, want failed and tried again", run)
	}
	f.sweep(t)
	if _, attempts := f.deliveryStatus(t, frJob); attempts != 1 {
		t.Errorf("a delivery was retried before its delay: %d attempts", attempts)
	}

	if _, err := pool.Exec(ctx, `UPDATE cms_deliveries SET next_attempt_at = now() WHERE job_id = $1`, frJob); err != nil {
		t.Fatal(err)
	}
	f.cms.setPushStatus(http.StatusForbidden)
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "failed" {
		t.Fatalf("after a 403: %s, want failed", status)
	}

	f.cms.setPushStatus(http.StatusOK)
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Fatalf("a failed delivery was pushed without the connection being saved: %d pushes", n)
	}
	edit := f.input("Site")
	edit["token"] = ""
	testutil.AssertStatus(t, f.do(t, http.MethodPatch, fmt.Sprintf("/api/integrations/connections/%d", c.ID), edit, f.owner, "owner"), http.StatusOK)
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "delivered" || len(f.cms.pushed()) != 1 {
		t.Errorf("after saving the connection again: %s with %d pushes, want delivered with 1", status, len(f.cms.pushed()))
	}
}

// A connector that says its vendor's 403 is a used-up quota or a rate
// limit gets the delivery tried again later, as a 429 would; a plain 403
// still fails it for good. A used-up quota (a daily API limit) waits the
// longest delay, so the tries outlast the day the limit takes to free up.
func TestIntegrationCMSDeliveryLimitIsRetried(t *testing.T) {
	for _, tc := range []struct {
		kind             string
		minWait, maxWait time.Duration
	}{
		{extsdk.ErrorQuota, 6*time.Hour - time.Minute, 6*time.Hour + time.Minute},
		{extsdk.ErrorRateLimit, 30 * time.Second, 5 * time.Minute},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()
			f := newFixture(t, pool, q, "limit-"+tc.kind)
			f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
			c := f.create(t, "Site")
			_, frJob := f.syncedJob(t, c.ID, "fr")
			f.setJobStatus(t, frJob, "completed")

			f.cms.setPushSteps(pushStep{status: http.StatusForbidden, kind: tc.kind})
			f.sweep(t)
			if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 1 {
				t.Fatalf("after a 403 the connector calls %s: %s with %d attempts, want pending with 1", tc.kind, status, attempts)
			}
			var wait time.Duration
			if err := pool.QueryRow(ctx, `SELECT next_attempt_at - now() FROM cms_deliveries WHERE job_id = $1`, frJob).Scan(&wait); err != nil {
				t.Fatal(err)
			}
			if wait < tc.minWait || wait > tc.maxWait {
				t.Errorf("the next try is in %s, want between %s and %s", wait, tc.minWait, tc.maxWait)
			}
			if _, err := pool.Exec(ctx, `UPDATE cms_deliveries SET next_attempt_at = now() WHERE job_id = $1`, frJob); err != nil {
				t.Fatal(err)
			}
			f.sweep(t)
			if status, _ := f.deliveryStatus(t, frJob); status != "delivered" || len(f.cms.pushed()) != 1 {
				t.Errorf("the retry: %s with %d pushes, want delivered with 1", status, len(f.cms.pushed()))
			}
		})
	}
}

// A file the content system refuses for good fails alone: the other files
// of the same push are delivered and not pushed again, and the run names
// the refused file and its reason.
func TestIntegrationCMSDeliveryRefusedFile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "refused")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	f.cms.set("b", jsonItem("en/home.json", "v1", "Home"))
	c := f.create(t, "Site")
	projectID, _ := f.syncedJob(t, c.ID, "fr")
	jobs := f.completedFrJobs(t, projectID)
	if len(jobs) != 2 {
		t.Fatalf("fr jobs = %v, want app.json and home.json", jobs)
	}

	f.cms.setPushRefuse(map[string]string{"a": "The entry was deleted."})
	f.sweep(t)
	if p := f.cms.pushed(); len(p) != 1 || len(p[0].Files) != 2 {
		t.Fatalf("pushes = %+v, want one push of both files", p)
	}
	if status, _ := f.deliveryStatus(t, jobs["home.json"]); status != "delivered" {
		t.Errorf("the accepted file's delivery = %q, want delivered", status)
	}
	status, _ := f.deliveryStatus(t, jobs["app.json"])
	var reason string
	if err := pool.QueryRow(ctx, `SELECT error FROM cms_deliveries WHERE job_id = $1`, jobs["app.json"]).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(reason, "The entry was deleted.") {
		t.Errorf("the refused file's delivery = %q (%q), want failed with the reason", status, reason)
	}
	run := f.runs(t, c.ID)[0]
	if run.Kind != "deliver" || run.Status != "failed" || run.ItemsChanged != 1 ||
		!strings.Contains(run.Error, "en/app.json") || !strings.Contains(run.Error, "The entry was deleted.") {
		t.Errorf("delivery run = %+v, want failed, 1 delivered, naming en/app.json and its reason", run)
	}

	if _, err := pool.Exec(ctx, `UPDATE cms_deliveries SET next_attempt_at = now() WHERE job_id = ANY($1)`,
		[]int64{jobs["app.json"], jobs["home.json"]}); err != nil {
		t.Fatal(err)
	}
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Errorf("a later sweep pushed again: %d pushes, want 1", n)
	}
}

// completedFrJobs completes the project's fr jobs and returns their ids by
// file name.
func (f *fixture) completedFrJobs(t *testing.T, projectID int64) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	jobs := map[string]int64{}
	rows, err := f.pool.Query(ctx, `
		SELECT fl.name, j.id FROM jobs j JOIN files fl ON fl.id = j.file_id
		WHERE fl.project_id = $1 AND j.target_language = 'fr'`, projectID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var id int64
		if err := rows.Scan(&name, &id); err != nil {
			t.Fatal(err)
		}
		jobs[name] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, id := range jobs {
		f.setJobStatus(t, id, "completed")
	}
	return jobs
}

func (f *fixture) deliveryError(t *testing.T, jobID int64) string {
	t.Helper()
	var e string
	if err := f.pool.QueryRow(context.Background(), `SELECT error FROM cms_deliveries WHERE job_id = $1`, jobID).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

// A delivery in two pushes: the first push's file is refused, the second
// push fails. The refused file keeps its own reason and is not tried again;
// the second file waits for a retry with the push error alone; the run's
// error says both.
func TestIntegrationCMSDeliveryRefusedThenFailedPush(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer cms.SetMaxPushFiles(1)()
	f := newFixture(t, pool, q, "refusedthenfailed")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	f.cms.set("b", jsonItem("en/home.json", "v1", "Home"))
	c := f.create(t, "Site")
	projectID, _ := f.syncedJob(t, c.ID, "fr")
	jobs := f.completedFrJobs(t, projectID)

	f.cms.setPushSteps(pushStep{refuseAll: "The entry was deleted."}, pushStep{status: http.StatusServiceUnavailable})
	f.sweep(t)
	pushes := f.cms.pushed()
	if len(pushes) != 1 || len(pushes[0].Files) != 1 {
		t.Fatalf("pushes = %+v, want the first push of one file", pushes)
	}
	first, second := "app.json", "home.json"
	if pushes[0].Files[0].ItemID == "b" {
		first, second = second, first
	}
	if status, _ := f.deliveryStatus(t, jobs[first]); status != "failed" || f.deliveryError(t, jobs[first]) != "The entry was deleted." {
		t.Errorf("the refused file = %s (%q), want failed with its own reason", status, f.deliveryError(t, jobs[first]))
	}
	rowErr := f.deliveryError(t, jobs[second])
	if status, _ := f.deliveryStatus(t, jobs[second]); status != "pending" || !strings.Contains(rowErr, "tried again") || strings.Contains(rowErr, "deleted") {
		t.Errorf("the file of the failed push = %s (%q), want pending with the push error alone", status, rowErr)
	}
	run := f.runs(t, c.ID)[0]
	if run.Status != "failed" || run.ItemsChanged != 0 || !strings.Contains(run.Error, "tried again") ||
		!strings.Contains(run.Error, "1 file was refused") || !strings.Contains(run.Error, "The entry was deleted.") {
		t.Errorf("delivery run = %+v, want failed naming the push error and the refused file", run)
	}
}

// A connector that refuses an item it was not sent is at fault: none of the
// push's files counts as delivered, and the push is tried again.
func TestIntegrationCMSDeliveryRefusedUnknownItem(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "refusedunknown")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")

	f.cms.setPushSteps(pushStep{refuseID: "not-sent"})
	f.sweep(t)
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 1 {
		t.Errorf("after a refusal of an unknown item: %s with %d attempts, want pending with 1", status, attempts)
	}
	if run := f.runs(t, c.ID)[0]; run.Status != "failed" || run.ItemsChanged != 0 {
		t.Errorf("delivery run = %+v, want failed with nothing delivered", run)
	}
}

// A removed connection's completed jobs are not delivered.
func TestIntegrationCMSRemovedConnectionDeliversNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "removed")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	testutil.AssertStatus(t, f.do(t, http.MethodDelete, fmt.Sprintf("/api/integrations/connections/%d", c.ID), nil, f.owner, "owner"), http.StatusNoContent)

	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Errorf("a removed connection pushed %d times", n)
	}
}

// A job completed while its connector is uninstalled waits: its delivery
// stays pending, untried, and is pushed once the connector is uploaded again.
func TestIntegrationCMSUninstalledConnectorDeliveryWaits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "uninstalled")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	projectID, frJob := f.syncedJob(t, c.ID, "fr")
	testutil.AssertStatus(t, f.do(t, http.MethodDelete, "/api/ai/extensions/"+apptest.MockConnectorID, nil, f.owner, "owner"), http.StatusNoContent)

	f.setJobStatus(t, frJob, "completed")
	due := f.nextAttempt(t, frJob)
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 0 {
		t.Fatalf("pushed %d times with the connector uninstalled", n)
	}
	// The sweep leaves the group alone: no task claims and gives it back.
	if got := f.nextAttempt(t, frJob); !got.Equal(due) {
		t.Errorf("the sweep touched a group whose connector is uninstalled: next attempt %v, was %v", got, due)
	}
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 0 {
		t.Fatalf("delivery with the connector uninstalled = %s after %d attempts, want pending, untried", status, attempts)
	}
	// A group the sweep queued just before the uninstall is given back too.
	if err := f.svc.Deliver(context.Background(), f.tenantID, projectID, "fr"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if status, attempts := f.deliveryStatus(t, frJob); status != "pending" || attempts != 0 {
		t.Fatalf("delivery after a queued task ran = %s after %d attempts, want pending, untried", status, attempts)
	}
	if run := f.runs(t, c.ID)[0]; run.Kind == "deliver" {
		t.Errorf("a delivery run was recorded with the connector uninstalled: %+v", run)
	}

	apptest.InstallMockConnector(t, q, f.store, f.tenantID)
	f.sweep(t)
	if n := len(f.cms.pushed()); n != 1 {
		t.Fatalf("pushed %d times after the connector was uploaded again, want 1", n)
	}
	if status, _ := f.deliveryStatus(t, frJob); status != "delivered" {
		t.Errorf("delivery after the upload = %q, want delivered", status)
	}
}

// A connection whose saved token cannot be read records a failed delivery
// that says so, as any refused push does, instead of waiting without a word.
func TestIntegrationCMSUnreadableTokenFailsDelivery(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "badtoken")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	if _, err := pool.Exec(context.Background(),
		`UPDATE cms_connections SET token_encrypted = 'not-a-sealed-token' WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}

	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "failed" {
		t.Errorf("delivery with an unreadable token = %q, want failed", status)
	}
	if run := f.runs(t, c.ID)[0]; run.Kind != "deliver" || run.Status != "failed" || !strings.Contains(run.Error, "cannot be read") {
		t.Errorf("latest run = %+v, want a failed delivery saying the token cannot be read", run)
	}
}
