package file_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

var cellText = regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)

// matchColumn is the Match cell of a review row, counted from 1.
const matchColumn = 5

// reviewCell is the text of one cell of the row of key.
func reviewCell(t *testing.T, doc, key string, column int) string {
	t.Helper()
	for _, row := range strings.Split(doc, "<w:tr>") {
		if !strings.Contains(row, `w:val="openloc-seg:`+key+`"`) {
			continue
		}
		cells := strings.Split(row, "<w:tc>")
		if len(cells) != 7 {
			t.Fatalf("row %s has %d cells, want 6", key, len(cells)-1)
		}
		var b strings.Builder
		for _, m := range cellText.FindAllStringSubmatch(cells[column], -1) {
			b.WriteString(m[1])
		}
		return b.String()
	}
	t.Fatalf("review file has no row for %s", key)
	return ""
}

// reviewDocument is word/document.xml of a review file.
func reviewDocument(t *testing.T, docx []byte) string {
	t.Helper()
	var doc string
	editDocument(t, docx, func(d string) string { doc = d; return d }, func(c string) string { return c })
	return doc
}

// The review file's Match column says where each translation came from, as
// the editor's Match column does, so a reviewer can leave exact matches out.
func TestIntegrationReviewDOCX_MatchColumn(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewMatch")
	ctx := context.Background()

	for key, set := range map[string]string{
		"u1": `origin = 'tm', tm_match_percent = 100`,
		"u2": `origin = 'tm', tm_match_percent = 101`,
		"u3": `origin = 'tm', tm_match_percent = 85, origin_edited = true`,
		"u4": `origin = 'mt'`,
	} {
		tag, err := pool.Exec(ctx, `UPDATE translations SET `+set+` WHERE id = $1`, fx.TranslationByKey[key])
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("set the match of %s: %v, %d rows", key, err, tag.RowsAffected())
		}
	}

	doc := reviewDocument(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"))

	if c, m, s := strings.Index(doc, ">Comment</w:t>"), strings.Index(doc, ">Match</w:t>"), strings.Index(doc, ">Status</w:t>"); c < 0 || c > m || m > s {
		t.Errorf("header order: Comment at %d, Match at %d, Status at %d; want Comment, Match, Status", c, m, s)
	}
	for key, want := range map[string]string{
		"u1": "100%", "u2": "101%", "u3": "85%, edited", "u4": "MT", "u5": "",
	} {
		if got := reviewCell(t, doc, key, matchColumn); got != want {
			t.Errorf("Match of %s = %q, want %q", key, got, want)
		}
	}
}

var contentControlOpen = regexp.MustCompile(`<w:sdt><w:sdtPr>.*?</w:sdtPr><w:sdtContent>`)

// An editor that drops content controls leaves the number as plain text: the
// import finds each segment by the number in its # cell, and the preview
// names the changed row by it.
func TestIntegrationReviewDOCX_WithoutControlsMatchesByNumber(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewFlattened")

	flattened := editDocument(t, exportReview(t, router, fx.FileID, "fr", fx.AdminID, fx.TenantID, "admin"), func(d string) string {
		d = contentControlOpen.ReplaceAllString(d, "")
		d = strings.ReplaceAll(d, `</w:sdtContent></w:sdt>`, "")
		if strings.Contains(d, "openloc-seg:") {
			t.Fatal("the segment keys are still in the file")
		}
		return replace(t, d, `>Au revoir<`, `>À bientôt<`)
	}, func(c string) string { return c })

	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&dry_run=true&force=true"),
		"guide_fr_review.docx", string(flattened), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	pre := decodeReview(t, rec.Body.Bytes()).Data
	if pre.Rejected != 0 || len(pre.Changes) != 1 || pre.Changes[0].Key != "u2" || pre.Changes[0].Number != "2" || pre.Changes[0].NewText != "À bientôt" {
		t.Errorf("preview: %d rejected %+v, changes %+v; want the one change on row 2", pre.Rejected, pre.RejectedRows, pre.Changes)
	}
}
