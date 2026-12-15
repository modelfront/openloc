package portal_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/portal"
	"openloc/internal/testutil"
)

// A client gone while a later file reopens the finished request keeps the
// add: its earlier file is already stored, and the reopen still runs.
func TestIntegrationPortalAddFilesReopenSurvivesACancel(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []db.ProjectStatus
	met := false
	ing := completingIngester{at: "c.txt", calls: &calls, met: &met, onMeet: cancel}
	req, err := portal.NewService(f.q, f.pool, nil).AddFiles(ctx, ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("b.txt", []byte("Two.")), bytesFile("c.txt", []byte("Three."))})
	if err != nil {
		t.Fatalf("AddFiles = %v, want the add kept: b.txt is stored", err)
	}
	if len(req.NotSent) != 0 {
		t.Fatalf("not sent = %+v, want c.txt stored on the reopened request", req.NotSent)
	}
	if s := f.status(first.ID); s != "in_progress" {
		t.Fatalf("status = %q, want in_progress", s)
	}
}

// A reopen that fails on a later file leaves that file out and keeps the
// files stored before it; with nothing stored, the add fails.
func TestIntegrationPortalAddFilesReopenFailureLeavesTheFileOut(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	refuseReopen(t, f, first.ID)

	var calls []db.ProjectStatus
	met := false
	ing := completingIngester{at: "c.txt", calls: &calls, met: &met}
	svc := portal.NewService(f.q, f.pool, nil)
	req, err := svc.AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("b.txt", []byte("Two.")), bytesFile("c.txt", []byte("Three."))})
	if err != nil {
		t.Fatalf("AddFiles = %v, want the add kept: b.txt is stored", err)
	}
	if len(req.NotSent) != 1 || req.NotSent[0].Name != "c.txt" {
		t.Fatalf("not sent = %+v, want c.txt", req.NotSent)
	}

	met = false
	if _, err := svc.AddFiles(context.Background(), ing, f.tenant, f.req, first.ID,
		[]portal.InFile{bytesFile("c.txt", []byte("Three."))}); err == nil {
		t.Fatal("AddFiles with no file stored succeeded, want the reopen's error")
	}
}

// refuseReopen makes the database refuse to reopen the project, as a lost
// connection would.
func refuseReopen(t *testing.T, f *fixture, projectID int64) {
	t.Helper()
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE FUNCTION refuse_reopen() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN RAISE EXCEPTION 'reopen refused'; END $$`,
		path(`CREATE TRIGGER refuse_reopen BEFORE UPDATE ON projects FOR EACH ROW
		 WHEN (NEW.id = %d AND NEW.status = 'in_progress') EXECUTE FUNCTION refuse_reopen()`, projectID),
	} {
		if _, err := f.pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(ctx, `DROP TRIGGER IF EXISTS refuse_reopen ON projects; DROP FUNCTION IF EXISTS refuse_reopen()`); err != nil {
			t.Error(err)
		}
	})
}

// A draft whose send stopped after some files started is sent again with the
// same languages only: the files that run keep the languages they started
// with.
func TestIntegrationPortalResendKeepsTheStartedLanguages(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "One."), txt("b.txt", "Two.")))
	send := path("/api/portal/requests/%d/send", d.ID)
	testutil.AssertStatus(t, f.asReq("POST", send, map[string]any{"source": "en", "targets": []string{"fr"}}), http.StatusOK)
	// A publish that stops partway leaves the draft with jobs.
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = 'draft' WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}

	for name, body := range map[string]map[string]any{
		"other targets": {"source": "en", "targets": []string{"de"}},
		"more targets":  {"source": "en", "targets": []string{"fr", "de"}},
		"other source":  {"source": "es", "targets": []string{"fr"}},
	} {
		rec := f.asReq("POST", send, body)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "fr") {
			t.Fatalf("%s: refusal = %s, want it to name the languages that run", name, rec.Body.String())
		}
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND source_language = 'en' AND target_languages = '{fr}'`, d.ID); n != 1 {
		t.Fatal("a refused send changed the draft's languages")
	}
	testutil.AssertStatus(t, f.asReq("POST", send, map[string]any{"source": "en", "targets": []string{"fr"}}), http.StatusOK)
}

// cancellingSource reads a draft's workbook back and cancels the request as
// it does: the client went away during the checks.
type cancellingSource struct {
	content []byte
	cancel  context.CancelFunc
}

func (c cancellingSource) StoredSource(context.Context, int64, int64) ([]byte, error) {
	c.cancel()
	return c.content, nil
}

// livePublisher records whether the publish ran on a live context.
type livePublisher struct{ err *error }

func (p livePublisher) Publish(ctx context.Context, _, _, _ int64, _ bool) (db.Project, error) {
	*p.err = ctx.Err()
	return db.Project{}, ctx.Err()
}

// A client that goes away once the send's checks passed does not stop it
// halfway: the languages are stored and the publish runs to its end.
func TestIntegrationPortalSendSurvivesACancel(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	book := workbook(t, []string{"en", "fr"}, []string{"Hello", ""})
	d := decodeRequest(t, f.draft(testutil.UploadFile{Name: "catalog.xlsx", Content: book}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var pubErr error
	_, err := portal.NewService(f.q, f.pool, nil).Send(ctx, livePublisher{err: &pubErr}, cancellingSource{content: book, cancel: cancel},
		f.tenant, f.req, d.ID, portal.SendInput{Source: "en", Targets: []string{"fr"}})
	if err != nil {
		t.Fatalf("Send = %v, want it to finish after the client went away", err)
	}
	if pubErr != nil {
		t.Fatalf("publish ran on a cancelled context: %v", pubErr)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND target_languages = '{fr}'`, d.ID); n != 1 {
		t.Fatal("the draft's languages were not stored")
	}
}
