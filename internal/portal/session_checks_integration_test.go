package portal_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/portal"
	"openloc/internal/testutil"
)

// workbook is an Excel file with these rows on its first sheet.
func workbook(t *testing.T, rows ...[]string) []byte {
	t.Helper()
	x := excelize.NewFile()
	defer x.Close()
	for r, row := range rows {
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := x.SetCellValue("Sheet1", cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	buf, err := x.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Files added to a request run only while its portal setup is still
// offered: an admin who takes a workflow off the portal stops its engines for
// old requests too.
func TestIntegrationPortalAddFilesNeedsOfferedWorkflow(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.queue.take()

	other := f.rawMTTemplate("Other")
	rec := f.as(f.owner, "owner", "PUT", "/api/portal/settings", map[string]any{
		"org_setups": []map[string]any{{"template_id": other.ID, "label": "Other", "is_default": true}},
	})
	testutil.AssertStatus(t, rec, http.StatusOK)

	rec = f.addFiles(f.req, "requester", first.ID, txt("b.txt", "Two."))
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1`, first.ID); n != 1 {
		t.Fatalf("%d files in the request, want the first only", n)
	}
	if n := len(f.queue.take()); n != 0 {
		t.Fatalf("%d runs queued for a workflow no longer offered, want none", n)
	}
}

// A draft's workbook is checked against the languages it is sent with: one
// whose columns do not fit is refused before anything runs.
func TestIntegrationPortalSendChecksDraftWorkbooks(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	book := workbook(t, []string{"en", "es"}, []string{"Hello", ""})
	d := decodeRequest(t, f.draft(testutil.UploadFile{Name: "catalog.xlsx", Content: book}))
	if d.Status != "draft" {
		t.Fatalf("draft = %+v", d)
	}

	rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "catalog.xlsx") || !strings.Contains(rec.Body.String(), "No target column") {
		t.Fatalf("refusal = %s, want it to name the workbook and why", rec.Body.String())
	}
	if n := f.jobsOf(d.ID); n != 0 {
		t.Fatalf("%d jobs made for a refused send, want the draft kept", n)
	}

	rec = f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"es"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// A sent draft's language whose translation cannot be queued fails at once,
// as on a new request, instead of running forever.
func TestIntegrationPortalSendFailsWhatIsNotQueued(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "Queue down.")))
	f.queue.failLang = "de"
	rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr", "de"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	f.run()

	got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", d.ID), nil))
	states := map[string]string{}
	for _, l := range got.languages() {
		states[l.Language] = l.Status
	}
	if states["fr"] != "done" || states["de"] != "failed" {
		t.Fatalf("languages = %v, want fr done and de failed", states)
	}
}

// Files added to a draft wait with it, and run with the others once it is
// sent.
func TestIntegrationPortalDraftTakesMoreFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "One.")))
	rec := f.addFiles(f.req, "requester", d.ID, txt("b.txt", "Two."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if got := decodeRequest(t, rec); got.Status != "draft" || len(got.Files) != 2 {
		t.Fatalf("draft after add = %+v, want a draft of 2 files", got)
	}
	if n := f.jobsOf(d.ID); n != 0 {
		t.Fatalf("%d jobs for a draft, want none until it is sent", n)
	}
	if n := len(f.queue.take()); n != 0 {
		t.Fatalf("%d runs queued for a draft, want none", n)
	}

	rec = f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr", "de"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	calls := f.queue.take()
	files := map[int64]int{}
	for _, c := range calls {
		files[c.FileID]++
	}
	if len(calls) != 4 || len(files) != 2 {
		t.Fatalf("send queued %d runs over %d files, want 4 over both files", len(calls), len(files))
	}
}

// A request on hold, or one whose portal setup is gone, takes no more
// files.
func TestIntegrationPortalAddFilesRefusals(t *testing.T) {
	for name, change := range map[string]string{
		"on hold":     `UPDATE projects SET status = 'on_hold' WHERE id = $1`,
		"no workflow": `UPDATE projects SET template_id = NULL WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.enable(nil)
			first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
			f.queue.take()
			if _, err := f.pool.Exec(t.Context(), change, first.ID); err != nil {
				t.Fatal(err)
			}
			rec := f.addFiles(f.req, "requester", first.ID, txt("b.txt", "Two."))
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1`, first.ID); n != 1 {
				t.Fatalf("%d files in the request, want the first only", n)
			}
			if n := len(f.queue.take()); n != 0 {
				t.Fatalf("%d runs queued, want none", n)
			}
		})
	}
}

// completingIngester stands for a store that meets a completed project: the
// named file is refused as completed once, then every call follows `then`.
type completingIngester struct {
	at    string
	then  error
	calls *[]db.ProjectStatus
	met   *bool
	// onRetry runs when the named file is stored again, before it fails.
	onRetry func()
	// onMeet runs when the named file meets the completed request, before
	// the reopen.
	onMeet func()
}

func (c completingIngester) Ingest(_ context.Context, p db.Project, name string, _ []byte, _ file.IngestOptions) (file.IngestResult, error) {
	*c.calls = append(*c.calls, p.Status)
	if name == c.at && !*c.met {
		*c.met = true
		if c.onMeet != nil {
			c.onMeet()
		}
		return file.IngestResult{}, file.ErrProjectCompleted
	}
	if name == c.at {
		if c.onRetry != nil {
			c.onRetry()
		}
		return file.IngestResult{}, c.then
	}
	return file.IngestResult{}, nil
}

// A file that meets a request its earlier files' jobs just completed reopens
// it and is stored: no file of a long add is dropped.
func TestIntegrationPortalAddFilesReopensMidBatch(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	if s := f.status(first.ID); s != "completed" {
		t.Fatalf("status after the run = %q, want completed", s)
	}
	var calls []db.ProjectStatus
	met := false
	ing := completingIngester{at: "c.txt", calls: &calls, met: &met}
	req, err := portal.NewService(f.q, f.pool, nil).AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("b.txt", []byte("Two.")), bytesFile("c.txt", []byte("Three."))})
	if err != nil {
		t.Fatalf("AddFiles: %v", err)
	}
	if len(req.NotSent) != 0 {
		t.Fatalf("not sent = %+v, want both files stored", req.NotSent)
	}
	if len(calls) != 3 || calls[2] != db.ProjectStatusInProgress {
		t.Fatalf("store calls = %v, want c.txt stored again on the reopened request", calls)
	}
	if s := f.status(first.ID); s != "in_progress" {
		t.Fatalf("status = %q, want in_progress", s)
	}
	if n := f.events(first.ID, "project.auto_reopened"); n != 1 {
		t.Fatalf("%d reopen entries in the history, want 1", n)
	}
}

// A finished request reopened for a file that then cannot be stored is
// completed again, not left open with nothing to finish it.
func TestIntegrationPortalAddFilesRestoresWhenNothingStored(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	if s := f.status(first.ID); s != "completed" {
		t.Fatalf("status after the run = %q, want completed", s)
	}
	var calls []db.ProjectStatus
	met := false
	ing := completingIngester{at: "b.txt", then: httputil.NewClientError("the file could not be read"), calls: &calls, met: &met}
	_, err := portal.NewService(f.q, f.pool, nil).AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("b.txt", []byte("Two."))})
	if _, ok := httputil.AsClientError(err); !ok {
		t.Fatalf("AddFiles = %v, want the file's refusal", err)
	}
	if len(calls) != 2 {
		t.Fatalf("%d store calls, want the retry on the reopened request", len(calls))
	}
	if s := f.status(first.ID); s != "completed" {
		t.Fatalf("status = %q, want completed again", s)
	}
}

// Sending a draft counts against the user's rate: each send reads the
// draft's workbooks back.
func TestIntegrationPortalSendIsRateLimited(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	limited := false
	for range 250 {
		rec := f.asReq("POST", "/api/portal/requests/999999/send", map[string]any{"source": "en", "targets": []string{"fr"}})
		if rec.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	}
	if !limited {
		t.Fatal("250 sends in a row were never rate limited")
	}
}

// A request reopened for nothing stays open when another add's job started
// meanwhile, and a hold set meanwhile is never undone.
func TestIntegrationPortalStatusWritesAreConditional(t *testing.T) {
	for name, tc := range map[string]struct{ meanwhile, want string }{
		"another job runs": {`UPDATE jobs SET status = 'in_progress' WHERE file_id IN (SELECT id FROM files WHERE project_id = $1)`, "in_progress"},
		"put on hold":      {`UPDATE projects SET status = 'on_hold' WHERE id = $1`, "on_hold"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.enable(nil)
			first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
			f.run()
			completions := f.events(first.ID, "project.auto_completed")
			var calls []db.ProjectStatus
			met := false
			ing := completingIngester{at: "b.txt", then: httputil.NewClientError("the file could not be read"), calls: &calls, met: &met,
				onRetry: func() {
					if _, err := f.pool.Exec(context.Background(), tc.meanwhile, first.ID); err != nil {
						t.Error(err)
					}
				}}
			_, err := portal.NewService(f.q, f.pool, nil).AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
				[]portal.InFile{bytesFile("b.txt", []byte("Two."))})
			if _, ok := httputil.AsClientError(err); !ok {
				t.Fatalf("AddFiles = %v, want the file's refusal", err)
			}
			if s := f.status(first.ID); s != tc.want {
				t.Fatalf("status = %q, want %q left as it is", s, tc.want)
			}
			if n := f.events(first.ID, "project.auto_completed"); n != completions {
				t.Fatalf("%d completion entries in the history, want the %d from before the add", n, completions)
			}
		})
	}
}

// A hold set after the add's checks, before the reopen, stays: the reopen
// changes a completed request only, and writes no history entry otherwise.
func TestIntegrationPortalReopenLeavesAHold(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	var calls []db.ProjectStatus
	met := false
	ing := completingIngester{at: "b.txt", then: httputil.NewClientError("the file could not be read"), calls: &calls, met: &met,
		onMeet: func() {
			if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = 'on_hold' WHERE id = $1`, first.ID); err != nil {
				t.Error(err)
			}
		}}
	_, err := portal.NewService(f.q, f.pool, nil).AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("b.txt", []byte("Two."))})
	if _, ok := httputil.AsClientError(err); !ok {
		t.Fatalf("AddFiles = %v, want the file's refusal", err)
	}
	if s := f.status(first.ID); s != "on_hold" {
		t.Fatalf("status = %q, want the hold left as it is", s)
	}
	if n := f.events(first.ID, "project.auto_reopened"); n != 0 {
		t.Fatalf("%d reopen entries in the history, want none", n)
	}
}

// events counts a project's history entries of one type.
func (f *fixture) events(projectID int64, eventType string) int {
	f.t.Helper()
	return f.count(`SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type = $2`, projectID, eventType)
}

// failingPublisher stands for a publish that made a job it could not queue,
// then stopped at a later file.
type failingPublisher struct{ notQueued int64 }

func (p failingPublisher) Publish(ctx context.Context, _, _, _ int64, _ bool) (db.Project, error) {
	file.RecordNotQueued(ctx, []int64{p.notQueued})
	return db.Project{}, errors.New("a later file failed")
}

// A send that stops partway still fails the languages it could not queue: a
// second send skips their file, so nothing else would.
func TestIntegrationPortalSendFailsNotQueuedWhenPublishStops(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	other := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	jobID := other.languages()[0].JobID
	d := decodeRequest(t, f.draft(txt("b.txt", "Two.")))

	_, err := portal.NewService(f.q, f.pool, nil).Send(context.Background(), failingPublisher{notQueued: jobID}, nil,
		f.tenant, f.req, d.ID, portal.SendInput{Source: "en", Targets: []string{"fr"}})
	if err == nil || !strings.Contains(err.Error(), "a later file failed") {
		t.Fatalf("Send = %v, want the publish error", err)
	}
	if n := f.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'failed'`, jobID); n != 1 {
		t.Fatal("the job that was not queued should be failed")
	}
}
