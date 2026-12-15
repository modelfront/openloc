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

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/reviewdoc"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// reviewResult is the part of the import report these tests read.
type reviewResult struct {
	Data struct {
		Updated             int  `json:"updated"`
		SkippedLocked       int  `json:"skipped_locked"`
		SkippedApproved     int  `json:"skipped_approved"`
		ApprovedOverwritten int  `json:"approved_overwritten"`
		UntouchedNoChange   int  `json:"untouched_no_change"`
		MissingFromUpload   int  `json:"missing_from_upload"`
		Rejected            int  `json:"rejected"`
		Comments            int  `json:"comments"`
		ForceRequired       bool `json:"force_required"`
		Applied             bool `json:"applied"`
		Changes             []struct {
			Key       string `json:"key"`
			Number    string `json:"number"`
			OldText   string `json:"old_text"`
			NewText   string `json:"new_text"`
			NewStatus string `json:"new_status"`
		} `json:"changes"`
		RejectedRows []struct {
			Key    string `json:"key"`
			Number string `json:"number"`
			Reason string `json:"reason"`
		} `json:"rejected_rows"`
	} `json:"data"`
}

func decodeReview(t *testing.T, body []byte) reviewResult {
	t.Helper()
	var r reviewResult
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("decode import report: %v (body %s)", err, body)
	}
	return r
}

// editDocument returns the review file with word/document.xml (and, when
// comments is set, word/comments.xml) changed: what a reviewer's Word saves.
func editDocument(t *testing.T, docx []byte, doc func(string) string, comments func(string) string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatalf("open review file: %v", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case f.Name == "word/document.xml":
			body = []byte(doc(string(body)))
		case f.Name == "word/comments.xml" && comments != nil:
			body = []byte(comments(string(body)))
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// replace swaps old for new once and fails when the export no longer holds old.
func replace(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("review file lacks %q", old)
	}
	return strings.Replace(s, old, new, 1)
}

// replaceNth swaps the n-th (1-based) occurrence of old for new.
func replaceNth(t *testing.T, s, old, new string, n int) string {
	t.Helper()
	idx := -1
	for i := 0; i < n; i++ {
		next := strings.Index(s[idx+1:], old)
		if next < 0 {
			t.Fatalf("review file has fewer than %d %q", n, old)
		}
		idx += 1 + next
	}
	return s[:idx] + new + s[idx+len(old):]
}

func exportReview(t *testing.T, router http.Handler, fileID int64, lang string, userID, tenantID int64, role string) []byte {
	t.Helper()
	return exportReviewAs(t, router, reviewdoc.FormatDOCX, fileID, lang, userID, tenantID, role)
}

func exportReviewAs(t *testing.T, router http.Handler, format reviewdoc.Format, fileID int64, lang string, userID, tenantID int64, role string) []byte {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, http.MethodGet,
		fmt.Sprintf("/api/files/%d/export?lang=%s&format=%s", fileID, lang, format), nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	kind := map[reviewdoc.Format]string{reviewdoc.FormatDOCX: "wordprocessingml", reviewdoc.FormatXLSX: "spreadsheetml"}[format]
	if ct := rec.Header().Get("Content-Type"); kind == "" || !strings.Contains(ct, kind) {
		t.Fatalf("content type %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "_"+lang+"_review."+format.Ext()) {
		t.Fatalf("content disposition %q", cd)
	}
	return rec.Body.Bytes()
}

func importReviewPath(fileID int64, lang, query string) string {
	return fmt.Sprintf("/api/files/%d/reimport?lang=%s%s", fileID, lang, query)
}

type reviewRowState struct {
	Status, Text, Rich, ConfirmedVia string
	Locked                           bool
}

func loadReviewRow(t *testing.T, pool *pgxpool.Pool, id int64) reviewRowState {
	t.Helper()
	var s reviewRowState
	if err := pool.QueryRow(context.Background(),
		`SELECT status::text, COALESCE(active_text, ''), COALESCE(active_rich_text, ''), confirmed_via, locked
		 FROM translations WHERE id = $1`, id).Scan(&s.Status, &s.Text, &s.Rich, &s.ConfirmedVia, &s.Locked); err != nil {
		t.Fatalf("load translation %d: %v", id, err)
	}
	return s
}

// seedReviewFixture: five segments covering the cases a reviewer creates.
// u3 carries a bold tag; u4 is locked; u1 has a comment from the team.
func seedReviewFixture(t *testing.T, pool *pgxpool.Pool, q db.Querier, name string) reimportFixture {
	t.Helper()
	fx := seedReimportFixture(t, pool, q, name, "Review", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
		{Key: "u2", SourceText: "Goodbye", ActiveText: "Au revoir", Status: db.TranslationStatusApproved},
		{Key: "u3", SourceText: "Save now", ActiveText: "Enregistrer maintenant",
			ActiveRich: `<g id="1">Enregistrer</g> maintenant`, Status: db.TranslationStatusApproved},
		{Key: "u4", SourceText: "Locked", ActiveText: "Verrouillé", Status: db.TranslationStatusApproved, Locked: true},
		{Key: "u5", SourceText: "Untouched", ActiveText: "Intact", Status: db.TranslationStatusNeedsReview},
	})
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE segments SET source_rich_text = '<g id="1">Save</g> now'
		WHERE file_id = $1 AND segment_key = 'u3'`, fx.FileID); err != nil {
		t.Fatal(err)
	}
	admin := fx.AdminID
	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: fx.TranslationByKey["u1"], UserID: &admin, Content: "Keep it short.",
	}); err != nil {
		t.Fatal(err)
	}
	return fx
}

// reviewerEdits is what the reviewer does in Word: a tracked edit of u1 and a
// Word comment on it, a plain edit of the approved u2, a deleted tag in u3, an
// edit of the locked u4, and a remark in u5's Comment column.
func reviewerEdits(t *testing.T, docx []byte) []byte {
	t.Helper()
	return editDocument(t, docx, func(s string) string {
		s = replace(t, s, `<w:r><w:t xml:space="preserve">Bonjour</w:t></w:r>`,
			`<w:del w:id="90" w:author="Anna"><w:r><w:delText>Bonjour</w:delText></w:r></w:del>`+
				`<w:ins w:id="91" w:author="Anna"><w:r><w:t>Salut</w:t></w:r></w:ins>`+
				`<w:commentRangeStart w:id="77"/><w:r><w:commentReference w:id="77"/></w:r>`)
		s = replace(t, s, `>Au revoir<`, `>À bientôt<`)
		// The first </1> is in the Source column; the second is the target's.
		s = replaceNth(t, s, `<w:t xml:space="preserve">&lt;/1&gt;</w:t>`, `<w:t xml:space="preserve"></w:t>`, 2)
		s = replace(t, s, `>Verrouillé<`, `>Ouvert<`)
		return replaceNth(t, s, `<w:p/></w:tc>`, `<w:p><w:r><w:t>Should we keep this?</w:t></w:r></w:p></w:tc>`, 5)
	}, func(c string) string {
		return replace(t, c, `</w:comments>`,
			`<w:comment w:id="77" w:author="Anna Reviewer"><w:p><w:r><w:t>Too casual?</w:t></w:r></w:p></w:comment></w:comments>`)
	})
}

// The whole round trip: export, a reviewer's edits in Word, the preview, the
// apply, and a second import of the same file.
func TestIntegrationReviewDOCX_RoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewRoundTrip")
	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))

	// Preview: nothing written, every case reported.
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&dry_run=true&force=true"),
		"guide_fr_review.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	pre := decodeReview(t, rec.Body.Bytes()).Data
	if pre.Applied || pre.Updated != 2 || pre.SkippedLocked != 1 || pre.Rejected != 1 || pre.Comments != 2 ||
		pre.ApprovedOverwritten != 1 || pre.MissingFromUpload != 0 {
		t.Fatalf("preview counts: %+v", pre)
	}
	if len(pre.Changes) != 2 || pre.Changes[0].Key != "u1" || pre.Changes[0].NewText != "Salut" ||
		pre.Changes[0].OldText != "Bonjour" || pre.Changes[1].Number != "2" {
		t.Errorf("preview rows: %+v", pre.Changes)
	}
	if len(pre.RejectedRows) != 1 || pre.RejectedRows[0].Key != "u3" || pre.RejectedRows[0].Number != "3" || pre.RejectedRows[0].Reason != "tags" {
		t.Errorf("rejected rows: %+v", pre.RejectedRows)
	}
	if got := loadReviewRow(t, pool, fx.TranslationByKey["u1"]); got.Text != "Bonjour" {
		t.Fatalf("a dry run wrote: %+v", got)
	}
	var comments int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM segment_comments`).Scan(&comments); err != nil || comments != 1 {
		t.Fatalf("a dry run added comments: %d (%v)", comments, err)
	}

	// Without force the approved row waits.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""),
		"guide_fr_review.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()).Data; r.Applied || !r.ForceRequired || r.SkippedApproved != 1 {
		t.Fatalf("approved row must wait for force: %+v", r)
	}

	// Apply, confirming the changed rows, with the reviewer's name.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&confirm_changed=true&reviewer=Anna"),
		"guide_fr_review.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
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

	// A confirmation from the file stays out of TM until a person confirms it.
	tm, err := q.ListApprovedForTM(context.Background(), db.ListApprovedForTMParams{FileID: fx.FileID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range tm {
		if r.ID == fx.TranslationByKey["u1"] || r.ID == fx.TranslationByKey["u2"] {
			t.Errorf("translation %d confirmed by a review file is listed for TM", r.ID)
		}
	}

	// Comments: the reviewer's, named; the team's own comment not repeated.
	rows, err := pool.Query(context.Background(), `SELECT t.id, sc.content, COALESCE(sc.external_author, ''), sc.user_id
		FROM segment_comments sc JOIN translations t ON t.id = sc.translation_id ORDER BY sc.id`)
	if err != nil {
		t.Fatal(err)
	}
	type note struct {
		tid            int64
		text, external string
		user           int64
	}
	var notes []note
	for rows.Next() {
		var n note
		if err := rows.Scan(&n.tid, &n.text, &n.external, &n.user); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, n)
	}
	rows.Close()
	wantNotes := []note{
		{fx.TranslationByKey["u1"], "Keep it short.", "", fx.AdminID},
		{fx.TranslationByKey["u1"], "Too casual?", "Anna Reviewer", fx.AdminID},
		{fx.TranslationByKey["u5"], "Should we keep this?", "Anna", fx.AdminID},
	}
	if fmt.Sprint(notes) != fmt.Sprint(wantNotes) {
		t.Errorf("comments\n got %+v\nwant %+v", notes, wantNotes)
	}

	// History and the project event name the review file and the reviewer.
	var source, reviewer string
	if err := pool.QueryRow(context.Background(), `SELECT details->>'source', details->>'reviewer' FROM translation_history
		WHERE translation_id = $1 AND kind = 'file_import'`, fx.TranslationByKey["u1"]).Scan(&source, &reviewer); err != nil {
		t.Fatal(err)
	}
	if source != "review_docx" || reviewer != "Anna" {
		t.Errorf("history source %q reviewer %q", source, reviewer)
	}
	var ev struct {
		Format   string `json:"format"`
		Rejected int    `json:"rejected"`
		Comments int    `json:"comments"`
	}
	var evCount int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM project_events WHERE file_id = $1 AND event_type = 'file.reimported'`, fx.FileID).Scan(&evCount); err != nil || evCount != 1 {
		t.Fatalf("events: %d (%v)", evCount, err)
	}
	reimportEvent(t, pool, fx.FileID, &ev)
	if ev.Format != "review_docx" || ev.Rejected != 1 || ev.Comments != 2 {
		t.Errorf("event details %+v", ev)
	}

	// The same file again changes nothing and adds no comment.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&confirm_changed=true&reviewer=Anna"),
		"guide_fr_review.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()).Data; r.Updated != 0 || r.Comments != 0 {
		t.Errorf("second import: %+v", r)
	}
}

// Without confirm_changed, a changed row goes back to review.
func TestIntegrationReviewDOCX_ChangedRowsGoToReview(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewToReview")
	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true"),
		"r.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	for _, key := range []string{"u1", "u2"} {
		if got := loadReviewRow(t, pool, fx.TranslationByKey[key]); got.Status != "needs_review" {
			t.Errorf("%s: status %s, want needs_review", key, got.Status)
		}
	}
}

// Access: another tenant, a linguist without the task, and a file of another
// task are all refused, for the export and the import.
func TestIntegrationReviewDOCX_Access(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewAccess")
	docx := exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")

	other := seedReimportFixture(t, pool, q, "ReviewAccessOther", "Other", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
	})
	// Another tenant's admin cannot reach the file.
	rec := testutil.DoRequestWithRole(t, router, http.MethodGet,
		fmt.Sprintf("/api/files/%d/export?lang=fr&format=review_docx", fx.FileID), nil, other.AdminID, other.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.docx", string(docx), other.AdminID, other.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	// A linguist with no task on the file.
	linguist := testutil.SeedUserWithRole(t, q, fx.TenantID, "linguist-review@test.com", "pass", "linguist")
	rec = testutil.DoRequestWithRole(t, router, http.MethodGet,
		fmt.Sprintf("/api/files/%d/export?lang=fr&format=review_docx", fx.FileID), nil, linguist.ID, fx.TenantID, "linguist")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("unassigned linguist export: %d", rec.Code)
	}
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.docx", string(docx), linguist.ID, fx.TenantID, "linguist")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("unassigned linguist import: %d", rec.Code)
	}

	// A review file of this file, imported into another file of the same
	// organization.
	sibling := testutil.SeedFile(t, q, fx.ProjectID, "other.xliff", db.FileFormatXliff)
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(sibling.ID, "fr", ""), "r.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "belongs to another task") {
		t.Errorf("body %s", rec.Body.String())
	}

	// Something that is not a Word file.
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", ""), "r.docx", "not a zip", fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}
