package file_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The review file carries the segment's own comments as Word comments, so the
// reviewer sees them. On the way back they are the team's, not the
// reviewer's: one deleted since the export stays deleted, one with a tab
// reads back whole, and one whose spacing the editor changed is not added a
// second time.
func TestIntegrationReviewDOCX_ExportedCommentsDoNotComeBack(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewComments")
	ctx := context.Background()

	admin := fx.AdminID
	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: fx.TranslationByKey["u1"], UserID: &admin, Content: "Line one\tline two",
	}); err != nil {
		t.Fatal(err)
	}
	// The AI step writes comments that start with a line break.
	for _, content := range []string{"Mind the gap", "\n\nAI returned inline tags"} {
		if _, err := q.CreateComment(ctx, db.CreateCommentParams{
			TranslationID: fx.TranslationByKey["u1"], UserID: &admin, Content: content,
		}); err != nil {
			t.Fatal(err)
		}
	}
	docx := exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")
	// The reviewer's editor saves one team comment with other spacing.
	docx = editDocument(t, docx, func(d string) string { return d },
		func(c string) string { return replace(t, c, "Mind the gap", "Mind  the gap ") })

	// Someone deletes the team's first remark while the reviewer works.
	if _, err := pool.Exec(ctx, `UPDATE segment_comments SET deleted_at = now()
		WHERE translation_id = $1 AND content = 'Keep it short.'`, fx.TranslationByKey["u1"]); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&reviewer=Anna"),
		"guide_fr_review.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()); r.Data.Comments != 0 {
		t.Errorf("comments added = %d, want 0: the file holds only the team's own comments", r.Data.Comments)
	}

	var live, deleted int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE deleted_at IS NULL), count(*) FILTER (WHERE deleted_at IS NOT NULL)
		FROM segment_comments WHERE translation_id = $1`, fx.TranslationByKey["u1"]).Scan(&live, &deleted); err != nil {
		t.Fatal(err)
	}
	if live != 3 || deleted != 1 {
		t.Errorf("u1 comments: %d live, %d deleted; want 3 live (tab, spaced, line break) and 1 deleted", live, deleted)
	}
}

// The reviewer's name is a person's name, so the app sends it in the form
// body, not in the URL; the comments from the file's Comment column carry it.
func TestIntegrationReviewDOCX_ReviewerFromTheFormBody(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewForm")

	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))
	rec := testutil.DoMultipartUpload(t, router, importReviewPath(fx.FileID, "fr", "&force=true"),
		"guide_fr_review.docx", edited, map[string]string{"reviewer": "Form Reviewer"}, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)

	var author string
	if err := pool.QueryRow(context.Background(), `SELECT coalesce(external_author, '') FROM segment_comments
		WHERE translation_id = $1 AND content = 'Should we keep this?'`, fx.TranslationByKey["u5"]).Scan(&author); err != nil {
		t.Fatal(err)
	}
	if author != "Form Reviewer" {
		t.Errorf("Comment-column remark authored %q, want the reviewer from the form body", author)
	}
}

// A team comment that mentions someone leaves OpenLoc with the person's name,
// never the stored token, and is still the team's on the way back. A remark
// of the reviewer that starts with "@" is theirs, also next to a team comment
// that is only a mention. A token a reviewer typed in Word is stored as plain
// text: it mentions nobody.
func TestIntegrationReviewDOCX_Mentions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewMentions")
	ctx := context.Background()

	admin := fx.AdminID
	if _, err := pool.Exec(ctx, `UPDATE users SET name = 'Mia Manager' WHERE id = $1`, admin); err != nil {
		t.Fatal(err)
	}
	token := fmt.Sprintf("@[user:%d]", admin)
	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: fx.TranslationByKey["u1"], UserID: &admin, Content: "Ask " + token + " about 100% of this_one",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: fx.TranslationByKey["u3"], UserID: &admin, Content: token,
	}); err != nil {
		t.Fatal(err)
	}
	// % and _ in a stored comment are plain characters, not wildcards.
	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: fx.TranslationByKey["u2"], UserID: &admin, Content: "Ready 100%_now",
	}); err != nil {
		t.Fatal(err)
	}

	docx := exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")
	var exported string
	docx = editDocument(t, docx, func(d string) string {
		// The reviewer's own remarks, in the Comment column of u5, u3 and u2.
		d = replaceNth(t, d, `<w:p/></w:tc>`, `<w:p><w:r><w:t>Tell `+token+`</w:t></w:r></w:p></w:tc>`, 5)
		d = replaceNth(t, d, `<w:p/></w:tc>`, `<w:p><w:r><w:t>@Mia this term is wrong</w:t></w:r></w:p></w:tc>`, 3)
		return replaceNth(t, d, `<w:p/></w:tc>`, `<w:p><w:r><w:t>Ready 100 kg now</w:t></w:r></w:p></w:tc>`, 2)
	}, func(c string) string { exported = c; return c })
	if !strings.Contains(exported, "Ask @Mia Manager about 100% of this_one") || strings.Contains(exported, "@[user:") {
		t.Fatalf("exported comments: want the mention by name and no token:\n%s", exported)
	}

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&reviewer=Anna"),
		"guide_fr_review.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()); r.Data.Comments != 3 {
		t.Errorf("comments added = %d, want 3: the reviewer's three remarks, and not the team's comments with a mention", r.Data.Comments)
	}
	for key, remark := range map[string]string{"u2": "Ready 100 kg now", "u3": "@Mia this term is wrong"} {
		var kept int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM segment_comments
			WHERE translation_id = $1 AND external_author = 'Anna' AND content = $2`, fx.TranslationByKey[key], remark).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		if kept != 1 {
			t.Errorf("the reviewer's remark %q on %s was skipped as one of the team's", remark, key)
		}
	}
	var content string
	if err := pool.QueryRow(ctx, `SELECT content FROM segment_comments
		WHERE translation_id = $1 AND external_author = 'Anna'`, fx.TranslationByKey["u5"]).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if content != fmt.Sprintf("Tell [user:%d]", admin) {
		t.Errorf("the reviewer's remark is stored as %q, want the token as plain text", content)
	}

	// The file names a person as they were called at export. After a rename
	// the two team comments with a mention read differently, so the same file
	// brings each back once, under the reviewer's name.
	if _, err := pool.Exec(ctx, `UPDATE users SET name = 'Mia Director' WHERE id = $1`, admin); err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&reviewer=Anna"),
		"guide_fr_review.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()); r.Data.Comments != 2 {
		t.Errorf("comments added after a rename = %d, want 2: the two team comments that mention the renamed person", r.Data.Comments)
	}
}

// A reviewer's comment that was deleted while it has a reply is listed as a
// placeholder, and the placeholder does not name the reviewer.
func TestIntegrationReviewDOCX_DeletedCommentNamesNoReviewer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewDeleted")
	ctx := context.Background()

	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&reviewer=Anna"),
		"guide_fr_review.docx", string(edited), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)

	tr := fx.TranslationByKey["u5"]
	var root int64
	if err := pool.QueryRow(ctx, `SELECT id FROM segment_comments
		WHERE translation_id = $1 AND external_author = 'Anna'`, tr).Scan(&root); err != nil {
		t.Fatal(err)
	}
	admin := fx.AdminID
	if _, err := q.CreateComment(ctx, db.CreateCommentParams{
		TranslationID: tr, UserID: &admin, Content: "We keep it.", ParentID: &root,
	}); err != nil {
		t.Fatal(err)
	}

	type listed struct {
		ID             int64   `json:"id"`
		Deleted        bool    `json:"deleted"`
		ExternalAuthor *string `json:"external_author"`
	}
	list := func() map[int64]listed {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/translations/%d/comments", tr), nil, fx.AdminID, fx.TenantID, "admin")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct{ Data []listed }
		testutil.DecodeJSON(t, rec, &out)
		byID := make(map[int64]listed, len(out.Data))
		for _, c := range out.Data {
			byID[c.ID] = c
		}
		return byID
	}
	if c := list()[root]; c.Deleted || c.ExternalAuthor == nil || *c.ExternalAuthor != "Anna" {
		t.Fatalf("the live comment: %+v, want the reviewer named", c)
	}
	if _, err := pool.Exec(ctx, `UPDATE segment_comments SET deleted_at = now() WHERE id = $1`, root); err != nil {
		t.Fatal(err)
	}
	c, ok := list()[root]
	if !ok || !c.Deleted || c.ExternalAuthor != nil {
		t.Errorf("the deleted comment: %+v (listed %v), want a placeholder that names no reviewer", c, ok)
	}
}

// A thread the team resolved is settled: it stays out of the review file, its
// replies too. An open thread goes in with its replies, and none of them comes
// back as the reviewer's.
func TestIntegrationReviewDOCX_ResolvedThreadsStayOut(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewResolved")
	ctx := context.Background()

	admin := fx.AdminID
	thread := func(key, first, reply string) int64 {
		t.Helper()
		root, err := q.CreateComment(ctx, db.CreateCommentParams{TranslationID: fx.TranslationByKey[key], UserID: &admin, Content: first})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := q.CreateComment(ctx, db.CreateCommentParams{
			TranslationID: fx.TranslationByKey[key], UserID: &admin, Content: reply, ParentID: &root.ID,
		}); err != nil {
			t.Fatal(err)
		}
		return root.ID
	}
	thread("u2", "Is this the right tone?", "Yes, keep it.")
	settled := thread("u3", "Wrong term here.", "Fixed last week.")
	if _, err := pool.Exec(ctx, `UPDATE segment_comments SET resolved_at = now(), resolved_by = $2 WHERE id = $1`, settled, admin); err != nil {
		t.Fatal(err)
	}

	docx := exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin")
	var exported string
	editDocument(t, docx, func(d string) string { return d }, func(c string) string { exported = c; return c })
	for _, want := range []string{"Is this the right tone?", "Yes, keep it."} {
		if !strings.Contains(exported, want) {
			t.Errorf("the review file misses %q of an open thread", want)
		}
	}
	for _, gone := range []string{"Wrong term here.", "Fixed last week."} {
		if strings.Contains(exported, gone) {
			t.Errorf("the review file holds %q of a resolved thread", gone)
		}
	}

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&reviewer=Anna"),
		"guide_fr_review.docx", string(docx), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()); r.Data.Comments != 0 {
		t.Errorf("comments added = %d, want 0: the file holds only the team's own comments", r.Data.Comments)
	}
}
