package publicapi_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// A pending entry is listed with its status and project, `?status=` filters
// the list, a value outside confirmed|pending is a 400, and a memory's
// entry_count and its default TMX export hold the confirmed entries only.
func TestIntegrationV1_TMPendingEntries(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "PendingV1")
	c := f.client
	tmPath := f.path("/tms/{tmID}")
	testutil.Exec(t, pool, `
		INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
		VALUES ($1, 'en', 'de', 'Good night.', 'Gute Nacht.', md5('Good night.'), md5('Gute Nacht.'), '', '', '', 'pending', $2, 'editor')`,
		f.ids["tmID"], f.project.ID)

	list := func(query string) []publicapi.TMEntry {
		t.Helper()
		rec := c.do(http.MethodGet, tmPath+"/entries"+query, nil, f.key(t, "admin"))
		wantStatus(t, rec, http.StatusOK)
		return testutil.DecodeData[[]publicapi.TMEntry](t, rec)
	}
	if got := list("?status=pending"); len(got) != 1 || got[0].SourceText != "Good night." || got[0].Status != "pending" ||
		got[0].ProjectID == nil || *got[0].ProjectID != f.project.ID {
		t.Fatalf("pending entries = %+v, want the one pending entry with its project", got)
	}
	if got := list("?status=confirmed"); len(got) != 1 || got[0].SourceText != "Good morning." || got[0].Status != "confirmed" {
		t.Fatalf("confirmed entries = %+v, want the one confirmed entry", got)
	}
	if got := list(""); len(got) != 2 {
		t.Fatalf("unfiltered list = %+v, want both entries", got)
	}
	rec := c.do(http.MethodGet, tmPath+"/entries?status=final", nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusBadRequest)

	rec = c.do(http.MethodGet, tmPath, nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[publicapi.TM](t, rec); got.EntryCount != 1 {
		t.Fatalf("entry_count = %d, want 1 (confirmed only)", got.EntryCount)
	}
	rec = c.do(http.MethodGet, tmPath+"/export", nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); strings.Contains(body, "Good night.") || !strings.Contains(body, "Good morning.") {
		t.Fatalf("default TMX export = %s, want the confirmed entry only", body)
	}
	rec = c.do(http.MethodGet, tmPath+"/export?status=pending", nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); !strings.Contains(body, "Good night.") || strings.Contains(body, "Good morning.") {
		t.Fatalf("pending TMX export = %s, want the pending entry only", body)
	}
}
