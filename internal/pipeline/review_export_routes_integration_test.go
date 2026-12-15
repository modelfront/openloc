package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Several jobs' review files come back as one ZIP from the project download,
// one Word file per job named like the single export, each with the job's
// rows, and each job logs a job.exported event naming the format.
func TestIntegration_ProjectDownload_ReviewFilesZipped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := setupDownloadFixture(t, q, "reviewzip", "a.txt", "b.txt")
	w := postDownload(t, q, pool, stubStorage{byPath: fx.Contents}, fx, fx.TenantID, map[string]any{
		"format": "review_docx", "job_ids": fx.jobIDs(),
	})
	if w.Code != http.StatusOK {
		t.Fatalf("review download: %d %s", w.Code, w.Body.String())
	}
	names := zipNames(t, w.Body.Bytes())
	if len(names) != 2 {
		t.Fatalf("entries = %v, want one per job", names)
	}
	for i, name := range names {
		if !strings.HasSuffix(name, "_es_review.docx") {
			t.Errorf("entry %q is not named like the single review export", name)
		}
		doc := string(zipEntry(t, zipEntry(t, w.Body.Bytes(), name), "word/document.xml"))
		if !strings.Contains(doc, `openloc-seg:line:1`) || !strings.Contains(doc, fmt.Sprintf("Source line %d", i+1)) {
			t.Errorf("entry %q lacks its job's row", name)
		}
	}

	events, err := q.ListProjectEvents(ctx, db.ListProjectEventsParams{ProjectID: fx.ProjectID, TenantID: fx.TenantID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	exported := 0
	for _, ev := range events {
		if ev.EventType != "job.exported" {
			continue
		}
		var details map[string]any
		if err := json.Unmarshal(ev.Details, &details); err != nil {
			t.Fatal(err)
		}
		if details["format"] == "review_docx" {
			exported++
		}
	}
	if exported != 2 {
		t.Errorf("job.exported events with format review_docx = %d, want 2", exported)
	}
}

// include_locked=false leaves locked segments out of the review file; by
// default they are in it, greyed out.
func TestIntegration_ReviewExport_IncludeLocked(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupDownloadFixture(t, q, "reviewlocked", "a.txt")
	key := "line:2"
	seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: fx.Files[0].ID, SourceText: "Locked line", SegmentKey: &key, Position: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text, locked)
		VALUES ($1, 'es', 'approved', 'Línea bloqueada', true)`, seg.ID); err != nil {
		t.Fatal(err)
	}

	export := func(path string) string {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, path, nil, fx.UserID, fx.TenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		return string(zipEntry(t, rec.Body.Bytes(), "word/document.xml"))
	}
	for _, route := range []string{
		fmt.Sprintf("/api/files/%d/export?format=review_docx&lang=es", fx.Files[0].ID),
		fmt.Sprintf("/api/jobs/%d/export?format=review_docx", fx.Jobs[0].ID),
	} {
		all := export(route)
		if !strings.Contains(all, "openloc-seg:line:2") {
			t.Errorf("%s: the default export lacks the locked row", route)
		}
		unlocked := export(route + "&include_locked=false")
		if strings.Contains(unlocked, "openloc-seg:line:2") {
			t.Errorf("%s: include_locked=false still has the locked row", route)
		}
		if !strings.Contains(unlocked, "openloc-seg:line:1") {
			t.Errorf("%s: include_locked=false dropped the unlocked row too", route)
		}
	}
}
