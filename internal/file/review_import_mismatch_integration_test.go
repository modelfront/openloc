package file_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// withoutPart is docx with one part removed, as an editor that drops the
// custom properties saves it.
func withoutPart(t *testing.T, docx []byte, name string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	found := false
	for _, f := range zr.File {
		if f.Name == name {
			found = true
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatalf("the review file has no %s", name)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Segment keys are per-file counters, so a review file whose properties an
// editor dropped matches another file's segments by key alone. Its source
// texts tell the two apart: imported into a file whose sources differ, it is
// refused and changes nothing; into its own file it still imports.
func TestIntegrationReviewDOCX_WithoutPropertiesIntoAnotherFile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewStrip")
	ctx := context.Background()

	sibling := testutil.SeedFile(t, q, fx.ProjectID, "other.xliff", db.FileFormatXliff)
	siblingRows := map[string]int64{}
	for i, src := range []string{"Other one", "Other two", "Other three"} {
		key := fmt.Sprintf("u%d", i+1)
		seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: sibling.ID, SourceText: src, SegmentKey: &key, Position: int32(i)})
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text)
			VALUES ($1, 'fr', 'needs_review', 'Autre') RETURNING id`, seg.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		siblingRows[key] = id
	}

	stripped := withoutPart(t, reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")), "docProps/custom.xml")

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&dry_run=true&force=true"),
		"guide_fr_review.docx", string(stripped), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()); r.Data.Updated == 0 {
		t.Errorf("into its own file the stripped review file changes nothing: %+v", r)
	}

	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(sibling.ID, "fr", "&force=true&confirm_changed=true"),
		"guide_fr_review.docx", string(stripped), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "not an export of other.xliff") {
		t.Errorf("body %s", rec.Body.String())
	}
	for key, id := range siblingRows {
		if got := loadReviewRow(t, pool, id); got.Text != "Autre" || got.Status != "needs_review" {
			t.Errorf("sibling %s changed: %+v", key, got)
		}
	}
}

// A review file names the language it was exported for: imported into the
// same file's other language it is refused.
func TestIntegrationReviewDOCX_OtherLanguageRefused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReimportFixture(t, pool, q, "ReviewLang", "Review", []string{"fr", "de"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
	})

	docx := exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "de", "&force=true"),
		"guide_fr_review.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "belongs to another task") {
		t.Errorf("body %s", rec.Body.String())
	}
}

// Without its properties, a review file still names its language in its
// heading: imported into the same file's other language it is refused.
func TestIntegrationReviewDOCX_WithoutPropertiesOtherLanguageRefused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReimportFixture(t, pool, q, "ReviewStripLang", "Review", []string{"fr", "de"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
	})

	stripped := withoutPart(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"), "docProps/custom.xml")
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "de", "&force=true"),
		"guide_fr_review.docx", string(stripped), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "belongs to another task") {
		t.Errorf("body %s", rec.Body.String())
	}
}

// Someone approves a segment between the preview and Import: the apply that
// carries the preview's snapshot writes nothing and says the task changed.
func TestIntegrationReviewDOCX_ApplyRefusesAChangedTask(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewStale")
	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&dry_run=true&force=true"),
		"r.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var preview struct {
		Data struct {
			Snapshot string `json:"snapshot"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil || preview.Data.Snapshot == "" {
		t.Fatalf("preview snapshot %q (%v)", preview.Data.Snapshot, err)
	}

	if _, err := pool.Exec(context.Background(), `UPDATE translations SET status = 'approved' WHERE id = $1`, fx.TranslationByKey["u1"]); err != nil {
		t.Fatal(err)
	}
	before := loadReviewRow(t, pool, fx.TranslationByKey["u1"])

	rec = testutil.DoMultipartUpload(t, router, importReviewPath(fx.FileID, "fr", "&force=true"), "r.docx", edited,
		map[string]string{"if_snapshot": preview.Data.Snapshot}, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var applied struct {
		Data struct {
			Applied bool `json:"applied"`
			Stale   bool `json:"stale"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	if applied.Data.Applied || !applied.Data.Stale {
		t.Errorf("apply after a change: applied %v, stale %v; want nothing applied and stale", applied.Data.Applied, applied.Data.Stale)
	}
	if got := loadReviewRow(t, pool, fx.TranslationByKey["u1"]); got != before {
		t.Errorf("u1 changed after a stale apply: %+v, was %+v", got, before)
	}
}
