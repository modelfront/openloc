package file_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/reviewdoc"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// editWorkbook opens an Excel review file, lets edit change its Review sheet
// as a reviewer's Excel would, and saves it. row finds a segment's row by the
// Key column (H), so a change of row order in the export does not mislead.
func editWorkbook(t *testing.T, xlsx []byte, edit func(f *excelize.File, row func(key string) int)) []byte {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatalf("open review workbook: %v", err)
	}
	defer f.Close()
	rows, err := f.GetRows("Review")
	if err != nil {
		t.Fatal(err)
	}
	row := func(key string) int {
		t.Helper()
		for i, r := range rows {
			if len(r) > 7 && r[7] == key {
				return i + 1
			}
		}
		t.Fatalf("no row with key %q", key)
		return 0
	}
	edit(f, row)
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setCell(t *testing.T, f *excelize.File, col string, row int, value string) {
	t.Helper()
	if err := f.SetCellValue("Review", fmt.Sprintf("%s%d", col, row), value); err != nil {
		t.Fatal(err)
	}
}

func cell(t *testing.T, f *excelize.File, col string, row int) string {
	t.Helper()
	v, err := f.GetCellValue("Review", fmt.Sprintf("%s%d", col, row))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// reviewerEditsXLSX is what the reviewer does in Excel: an edit of u1 with a
// note on it, an edit of the approved u2, a deleted tag in u3, an edit of the
// locked u4, a remark in u5's Comment column, and a line typed into u1's
// existing comments, which the import never reads.
func reviewerEditsXLSX(t *testing.T, xlsx []byte) []byte {
	t.Helper()
	return editWorkbook(t, xlsx, func(f *excelize.File, row func(string) int) {
		setCell(t, f, "C", row("u1"), "Salut")
		if err := f.AddComment("Review", excelize.Comment{
			Cell: fmt.Sprintf("C%d", row("u1")), Author: "Anna Reviewer", Text: "Anna Reviewer:\nToo casual?",
		}); err != nil {
			t.Fatal(err)
		}
		earlier := cell(t, f, "G", row("u1"))
		if !strings.Contains(earlier, "Keep it short.") {
			t.Fatalf("existing comments of u1 = %q, want the team's comment", earlier)
		}
		setCell(t, f, "G", row("u1"), earlier+"\nTyped where it is never read")
		setCell(t, f, "C", row("u2"), "À bientôt")
		target := cell(t, f, "C", row("u3"))
		if !strings.Contains(target, "</1>") {
			t.Fatalf("u3 target %q has no closing tag", target)
		}
		setCell(t, f, "C", row("u3"), strings.Replace(target, "</1>", "", 1))
		setCell(t, f, "C", row("u4"), "Ouvert")
		setCell(t, f, "D", row("u5"), "Should we keep this?")
	})
}

// The whole Excel round trip: export, a reviewer's edits in Excel, the
// preview, the apply, and a second import of the same file.
func TestIntegrationReviewXLSX_RoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewXLSXRoundTrip")
	edited := string(reviewerEditsXLSX(t, exportReviewAs(t, router, reviewdoc.FormatXLSX, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")))

	// Preview: nothing written, every case reported.
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&dry_run=true&force=true"),
		"guide_fr_review.xlsx", edited, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	pre := decodeReview(t, rec.Body.Bytes()).Data
	if pre.Applied || pre.Updated != 2 || pre.SkippedLocked != 1 || pre.Rejected != 1 || pre.Comments != 2 ||
		pre.ApprovedOverwritten != 1 || pre.MissingFromUpload != 0 {
		t.Fatalf("preview counts: %+v", pre)
	}
	if len(pre.RejectedRows) != 1 || pre.RejectedRows[0].Key != "u3" || pre.RejectedRows[0].Reason != "tags" {
		t.Errorf("rejected rows: %+v", pre.RejectedRows)
	}
	if got := loadReviewRow(t, pool, fx.TranslationByKey["u1"]); got.Text != "Bonjour" {
		t.Fatalf("a dry run wrote: %+v", got)
	}

	// Apply, confirming the changed rows, with the reviewer's name.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&confirm_changed=true&reviewer=Anna"),
		"guide_fr_review.xlsx", edited, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()).Data; !r.Applied || r.Updated != 2 || r.Comments != 2 {
		t.Fatalf("apply: %+v", r)
	}
	want := map[string]reviewRowState{
		"u1": {Status: "approved", Text: "Salut", ConfirmedVia: "file_import"},
		"u2": {Status: "approved", Text: "À bientôt", ConfirmedVia: "file_import"},
		"u3": {Status: "approved", Text: "Enregistrer maintenant", Rich: `<g id="1">Enregistrer</g> maintenant`, ConfirmedVia: "user"},
		"u4": {Status: "approved", Text: "Verrouillé", ConfirmedVia: "user", Locked: true},
		"u5": {Status: "needs_review", Text: "Intact", ConfirmedVia: "user"},
	}
	for key, w := range want {
		if got := loadReviewRow(t, pool, fx.TranslationByKey[key]); got != w {
			t.Errorf("%s: got %+v, want %+v", key, got, w)
		}
	}

	// Comments: the note under its author, the Comment column under the
	// reviewer; nothing from the existing comments column.
	rows, err := pool.Query(ctx, `SELECT sc.translation_id, sc.content, COALESCE(sc.external_author, '')
		FROM segment_comments sc ORDER BY sc.id`)
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for rows.Next() {
		var tid int64
		var text, external string
		if err := rows.Scan(&tid, &text, &external); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, fmt.Sprintf("%d|%s|%s", tid, text, external))
	}
	rows.Close()
	wantNotes := []string{
		fmt.Sprintf("%d|Keep it short.|", fx.TranslationByKey["u1"]),
		fmt.Sprintf("%d|Too casual?|Anna Reviewer", fx.TranslationByKey["u1"]),
		fmt.Sprintf("%d|Should we keep this?|Anna", fx.TranslationByKey["u5"]),
	}
	if fmt.Sprint(notes) != fmt.Sprint(wantNotes) {
		t.Errorf("comments\n got %q\nwant %q", notes, wantNotes)
	}

	// History and the project event name the Excel review file.
	var source string
	if err := pool.QueryRow(ctx, `SELECT details->>'source' FROM translation_history
		WHERE translation_id = $1 AND kind = 'file_import'`, fx.TranslationByKey["u1"]).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if source != "review_xlsx" {
		t.Errorf("history source %q", source)
	}
	var ev struct {
		Format string `json:"format"`
	}
	reimportEvent(t, pool, fx.FileID, &ev)
	if ev.Format != "review_xlsx" {
		t.Errorf("event format %q", ev.Format)
	}

	// The same file again changes nothing and adds no comment.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&confirm_changed=true&reviewer=Anna"),
		"guide_fr_review.xlsx", edited, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()).Data; r.Updated != 0 || r.Comments != 0 {
		t.Errorf("second import: %+v", r)
	}
}

// A sort of some columns that moves Source away from its Key rejects those
// rows instead of putting a target on the wrong segment.
func TestIntegrationReviewXLSX_PartialSortRejectsRows(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewXLSXSort")
	edited := editWorkbook(t, exportReviewAs(t, router, reviewdoc.FormatXLSX, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"),
		func(f *excelize.File, row func(string) int) {
			setCell(t, f, "B", row("u1"), "Untouched")
			setCell(t, f, "C", row("u1"), "Intact")
			setCell(t, f, "B", row("u5"), "Hello")
			setCell(t, f, "C", row("u5"), "Bonjour")
		})
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true"),
		"guide_fr_review.xlsx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	r := decodeReview(t, rec.Body.Bytes()).Data
	if r.Updated != 0 || r.Rejected != 2 {
		t.Fatalf("counts: %+v", r)
	}
	for _, rej := range r.RejectedRows {
		if rej.Reason != "source_changed" || (rej.Key != "u1" && rej.Key != "u5") {
			t.Errorf("rejected row %+v", rej)
		}
	}
	for key, text := range map[string]string{"u1": "Bonjour", "u5": "Intact"} {
		if got := loadReviewRow(t, pool, fx.TranslationByKey[key]); got.Text != text {
			t.Errorf("%s: text %q, want %q", key, got.Text, text)
		}
	}
}

// Access for the Excel file: another tenant, a linguist without the task, a
// file of another task and a workbook that is not a review file are refused.
func TestIntegrationReviewXLSX_Access(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewXLSXAccess")
	xlsx := string(exportReviewAs(t, router, reviewdoc.FormatXLSX, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))
	exportPath := fmt.Sprintf("/api/files/%d/export?lang=fr&format=review_xlsx", fx.FileID)

	other := seedReimportFixture(t, pool, q, "ReviewXLSXAccessOther", "Other", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
	})
	rec := testutil.DoRequestWithRole(t, router, http.MethodGet, exportPath, nil, other.AdminID, other.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.xlsx", xlsx, other.AdminID, other.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	linguist := testutil.SeedUserWithRole(t, q, fx.TenantID, "linguist-review-xlsx@test.com", "pass", "linguist")
	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, exportPath, nil, linguist.ID, fx.TenantID, "linguist")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("unassigned linguist export: %d", rec.Code)
	}
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.xlsx", xlsx, linguist.ID, fx.TenantID, "linguist")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("unassigned linguist import: %d", rec.Code)
	}

	sibling := testutil.SeedFile(t, q, fx.ProjectID, "other.xliff", db.FileFormatXliff)
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(sibling.ID, "fr", ""), "r.xlsx", xlsx, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "belongs to another task") {
		t.Errorf("body %s", rec.Body.String())
	}

	// A translated workbook picked by mistake.
	plain := excelize.NewFile()
	if err := plain.SetCellValue("Sheet1", "A1", "Bonjour"); err != nil {
		t.Fatal(err)
	}
	buf, err := plain.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.xlsx", buf.String(), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "this Excel file has no review table") {
		t.Errorf("plain workbook body %s", rec.Body.String())
	}

	// Files that cannot be read say what to fix.
	for _, tc := range []struct{ name, content, want string }{
		{"password", string(cfbFile("EncryptedPackage")), "the review file is password-protected"},
		{"Excel 97-2003", string(cfbFile("Workbook")), "save it as .xlsx and import it again"},
		{"not a workbook", "not a zip", "check that it is a .xlsx file"},
	} {
		rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.xlsx", tc.content, fx.AdminID, fx.TenantID, "admin")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want 400 with %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}
