package file_test

import (
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An XLIFF exported from another file of the same format carries the same
// trans-unit ids (seg:1, seg:2, …), so it matches by id alone. The source
// check refuses it before anything is written.
func TestIntegrationReimportXLIFF_OtherFilesExport_BadRequest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportOtherFile", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "seg:1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
		{Key: "seg:2", SourceText: "Goodbye", Status: db.TranslationStatusNeedsReview},
	})
	xliff := buildXLIFF(t, "en", "fr", []xliffSpec{
		{Key: "seg:1", Source: "Invoice total", Target: "Total de la facture"},
		{Key: "seg:2", Source: "Due date", Target: "Date d'échéance"},
	})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"other_fr.xlf", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if body := rec.Body.String(); !strings.Contains(body, "2 of 2 segments have a different source text") {
		t.Errorf("want the mismatch count in the message, got %s", body)
	}

	if st := loadTranslation(t, pool, fx.TranslationByKey["seg:1"]); st.ActiveText != "Bonjour" {
		t.Errorf("seg:1 overwritten by another file's export: %q", st.ActiveText)
	}
	if st := loadTranslation(t, pool, fx.TranslationByKey["seg:2"]); st.ActiveText != "" {
		t.Errorf("seg:2 overwritten by another file's export: %q", st.ActiveText)
	}
}

// The preview runs the same check, so the MCP tool's dry run refuses the
// file as well instead of previewing an overwrite.
func TestIntegrationReimportXLIFF_OtherFilesExport_DryRunBadRequest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportOtherDry", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "seg:1", SourceText: "Hello", Status: db.TranslationStatusNeedsReview},
	})
	xliff := buildXLIFF(t, "en", "fr", []xliffSpec{{Key: "seg:1", Source: "Invoice total", Target: "Total"}})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "true", ""),
		"other_fr.xlf", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// A few sources edited in another tool do not refuse the file while most
// sources still match; the edited segment imports too.
func TestIntegrationReimportXLIFF_FewSourceEdits_Applies(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportSrcEdit", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", Status: db.TranslationStatusNeedsReview},
		{Key: "u2", SourceText: "Goodbye", Status: db.TranslationStatusNeedsReview},
		{Key: "u3", SourceText: "Thank  you", Status: db.TranslationStatusNeedsReview},
	})
	xliff := buildXLIFF(t, "en", "fr", []xliffSpec{
		{Key: "u1", Source: "Hello there", Target: "Bonjour à tous"},
		{Key: "u2", Source: "Goodbye", Target: "Au revoir"},
		// Whitespace alone is no difference.
		{Key: "u3", Source: "Thank you", Target: "Merci"},
	})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeReimportResult(t, rec.Body.Bytes()); res.Data.Updated != 3 || !res.Data.Applied {
		t.Fatalf("want 3 updated and applied, got %+v", res.Data)
	}
	if st := loadTranslation(t, pool, fx.TranslationByKey["u1"]); st.ActiveText != "Bonjour à tous" {
		t.Errorf("u1 = %q, want the file's target", st.ActiveText)
	}
}
