package llmlog_test

import (
	"context"
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/llmdebug"
	"openloc/internal/llmlog"
	"openloc/internal/testutil"
)

// newestOnly is a log whose cross-org window no longer holds anything, as when
// other orgs' newer calls have pushed a quiet org's calls out of it.
type newestOnly struct{ *llmdebug.Ring }

func (newestOnly) Snapshot(context.Context) ([]llmdebug.Entry, bool) { return nil, true }

// The support team's search for one job, file or project reads that org's
// own calls, so it finds what the org's managers still see.
func TestIntegrationLLMLogSupportSearchReadsTheTargetOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	_, tenantID := testutil.RegisterUser(t, q, "llmlog-support")
	proj := testutil.SeedProject(t, q, tenantID, "Quiet", "en", []string{"de"})
	f := testutil.SeedFile(t, q, proj.ID, "quiet.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, f.ID, "de")

	ring := llmdebug.NewRing(10)
	ring.Record(context.Background(), llmdebug.Entry{TenantID: tenantID, Kind: llmdebug.KindMT, JobID: job.ID, FileID: f.ID, User: "old call"})
	svc := llmlog.New(db.New(pool), newestOnly{ring})

	for name, in := range map[string]llmlog.Query{
		"job":     {JobID: job.ID, Limit: 10},
		"file":    {FileID: f.ID, Limit: 10},
		"project": {ProjectID: proj.ID, Limit: 10},
	} {
		res, err := svc.All(context.Background(), in)
		if err != nil || len(res.Entries) != 1 || res.Entries[0].User != "old call" {
			t.Errorf("support search by %s: %+v, %v; want the org's old call", name, res.Entries, err)
		}
	}
	if _, err := svc.All(context.Background(), llmlog.Query{JobID: job.ID + 1000, Limit: 10}); !errors.Is(err, llmlog.ErrNotFound) {
		t.Errorf("an unknown job: err %v, want ErrNotFound", err)
	}
}

// A call link into a project the org deleted is not found, like the list
// that hides it.
func TestIntegrationLLMLogCallOfADeletedProjectIsNotFound(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	_, tenantID := testutil.RegisterUser(t, q, "llmlog-deleted")
	live := testutil.SeedProject(t, q, tenantID, "Live", "en", []string{"de"})
	gone := testutil.SeedProject(t, q, tenantID, "Gone", "en", []string{"de"})
	liveFile := testutil.SeedFile(t, q, live.ID, "live.txt", db.FileFormatTxt)
	goneFile := testutil.SeedFile(t, q, gone.ID, "gone.txt", db.FileFormatTxt)

	ring := llmdebug.NewRing(10)
	ring.Record(context.Background(), llmdebug.Entry{TenantID: tenantID, Kind: llmdebug.KindMT, FileID: liveFile.ID, User: "live"})
	ring.Record(context.Background(), llmdebug.Entry{TenantID: tenantID, Kind: llmdebug.KindMT, FileID: goneFile.ID, User: "gone"})
	if _, err := q.MarkProjectDeleted(context.Background(), db.MarkProjectDeletedParams{ID: gone.ID, TenantID: tenantID}); err != nil {
		t.Fatal(err)
	}
	svc := llmlog.New(db.New(pool), ring)
	calls, _ := ring.TenantSnapshot(context.Background(), tenantID)
	ids := map[string]string{}
	for _, e := range calls {
		ids[e.User] = e.ID
	}
	if len(calls) != 2 || ids["live"] == "" || ids["gone"] == "" {
		t.Fatalf("setup: the org's calls are %+v, want live and gone", calls)
	}

	if got, err := svc.Call(context.Background(), tenantID, ids["live"]); err != nil || got.User != "live" {
		t.Errorf("call of a live project: %+v, %v", got, err)
	}
	if _, err := svc.Call(context.Background(), tenantID, ids["gone"]); !errors.Is(err, llmlog.ErrNotFound) {
		t.Errorf("call of a deleted project: err %v, want ErrNotFound", err)
	}
}
