package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// reviewSheet returns the rows of an Excel review file's Review sheet.
func reviewSheet(t *testing.T, xlsx []byte) [][]string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatalf("open review workbook: %v", err)
	}
	defer f.Close()
	rows, err := f.GetRows("Review")
	if err != nil {
		t.Fatalf("read Review sheet: %v", err)
	}
	return rows
}

// reviewKeys are the Key column (H) of a Review sheet, below the header.
func reviewKeys(rows [][]string) []string {
	var keys []string
	for _, r := range rows[1:] {
		if len(r) > 7 {
			keys = append(keys, r[7])
		}
	}
	return keys
}

// The project download zips one Excel review file per job, named like the
// single export, each with its job's rows, and logs the format.
func TestIntegration_ProjectDownload_ExcelReviewFilesZipped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := setupDownloadFixture(t, q, "reviewxlsxzip", "a.txt", "b.txt")
	w := postDownload(t, q, pool, stubStorage{byPath: fx.Contents}, fx, fx.TenantID, map[string]any{
		"format": "review_xlsx", "job_ids": fx.jobIDs(),
	})
	if w.Code != http.StatusOK {
		t.Fatalf("review download: %d %s", w.Code, w.Body.String())
	}
	names := zipNames(t, w.Body.Bytes())
	if len(names) != 2 {
		t.Fatalf("entries = %v, want one per job", names)
	}
	for i, name := range names {
		if !strings.HasSuffix(name, "_es_review.xlsx") {
			t.Errorf("entry %q is not named like the single Excel review export", name)
		}
		rows := reviewSheet(t, zipEntry(t, w.Body.Bytes(), name))
		if len(rows) != 2 || rows[1][1] != fmt.Sprintf("Source line %d", i+1) || rows[1][7] != "line:1" {
			t.Errorf("entry %q rows = %q", name, rows)
		}
	}

	events, err := q.ListProjectEvents(ctx, db.ListProjectEventsParams{ProjectID: fx.ProjectID, TenantID: fx.TenantID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	exported := 0
	for _, ev := range events {
		var details map[string]any
		if err := json.Unmarshal(ev.Details, &details); err != nil {
			t.Fatal(err)
		}
		if ev.EventType == "job.exported" && details["format"] == "review_xlsx" {
			exported++
		}
	}
	if exported != 2 {
		t.Errorf("job.exported events with format review_xlsx = %d, want 2", exported)
	}
}

// The job and file routes serve the Excel review file as a workbook, with
// locked rows unless include_locked=false.
func TestIntegration_ExcelReviewExport_Routes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupDownloadFixture(t, q, "reviewxlsxroutes", "a.txt")
	key := "line:2"
	seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: fx.Files[0].ID, SourceText: "Locked line", SegmentKey: &key, Position: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text, locked)
		VALUES ($1, 'es', 'approved', 'Línea bloqueada', true)`, seg.ID); err != nil {
		t.Fatal(err)
	}

	for _, route := range []string{
		fmt.Sprintf("/api/files/%d/export?format=review_xlsx&lang=es", fx.Files[0].ID),
		fmt.Sprintf("/api/jobs/%d/export?format=review_xlsx", fx.Jobs[0].ID),
	} {
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, route, nil, fx.UserID, fx.TenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "spreadsheetml") {
			t.Errorf("%s: content type %q", route, ct)
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "_es_review.xlsx") {
			t.Errorf("%s: content disposition %q", route, cd)
		}
		if keys := reviewKeys(reviewSheet(t, rec.Body.Bytes())); fmt.Sprint(keys) != "[line:1 line:2]" {
			t.Errorf("%s: keys %v, want both rows", route, keys)
		}
		rec = testutil.DoRequestWithRole(t, router, http.MethodGet, route+"&include_locked=false", nil, fx.UserID, fx.TenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		if keys := reviewKeys(reviewSheet(t, rec.Body.Bytes())); fmt.Sprint(keys) != "[line:1]" {
			t.Errorf("%s include_locked=false: keys %v, want only the unlocked row", route, keys)
		}
	}
}

// A segment longer than an Excel cell holds refuses the Excel review file on
// every route, naming the segment, and the Word file still downloads.
func TestIntegration_ExcelReviewExport_SegmentTooLong(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupDownloadFixture(t, q, "reviewxlsxlong", "a.txt")
	key := "line:2"
	seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: fx.Files[0].ID, SourceText: "Long line", SegmentKey: &key, Position: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text)
		VALUES ($1, 'es', 'needs_review', $2)`, seg.ID, strings.Repeat("a", 32768)); err != nil {
		t.Fatal(err)
	}

	for _, route := range []string{
		fmt.Sprintf("/api/files/%d/export?format=review_xlsx&lang=es", fx.Files[0].ID),
		fmt.Sprintf("/api/jobs/%d/export?format=review_xlsx", fx.Jobs[0].ID),
	} {
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, route, nil, fx.UserID, fx.TenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		// Positions count from 0, so the segment at position 2 is row 3.
		if !strings.Contains(rec.Body.String(), "segment 3 is too long for an Excel cell") {
			t.Errorf("%s: body %s", route, rec.Body.String())
		}
	}
	w := postDownload(t, q, pool, stubStorage{byPath: fx.Contents}, fx, fx.TenantID, map[string]any{
		"format": "review_xlsx", "job_ids": fx.jobIDs(),
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too long for an Excel cell") {
		t.Errorf("project download: %d %s", w.Code, w.Body.String())
	}

	rec := testutil.DoRequestWithRole(t, router, http.MethodGet,
		fmt.Sprintf("/api/jobs/%d/export?format=review_docx", fx.Jobs[0].ID), nil, fx.UserID, fx.TenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
}
