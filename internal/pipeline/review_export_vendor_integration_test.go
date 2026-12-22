package pipeline_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
	"openloc/internal/reviewdoc"
	"openloc/internal/testutil"
)

// A comment written for a vendor names the vendor org and never the person,
// except to that vendor's own people. That holds for a reviewer a vendor
// member imported from a review file too, and for the review file itself,
// which leaves OpenLoc with the comments' authors in it.
func TestIntegrationReviewExport_CommentAuthorsAcrossVendors(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "ReviewClient")
	vendorA := testutil.SeedVendorTenant(t, q, client.ID, "Vendor Alpha")
	vendorB := testutil.SeedVendorTenant(t, q, client.ID, "Vendor Beta")
	colleague := testutil.SeedUserWithRole(t, q, vendorA.ID, "ali@alpha.test", "pass", "linguist")
	stranger := testutil.SeedUserWithRole(t, q, vendorB.ID, "bea@beta.test", "pass", "linguist")
	for id, name := range map[int64]string{colleague.ID: "Ali Colleague", stranger.ID: "Bea Stranger"} {
		if _, err := pool.Exec(ctx, `UPDATE users SET name = $2 WHERE id = $1`, id, name); err != nil {
			t.Fatal(err)
		}
	}

	project := testutil.SeedProject(t, q, client.ID, "Review vendors", "en", []string{"fr"})
	file := testutil.SeedFile(t, q, project.ID, "guide.txt", db.FileFormatTxt)
	key := "line:1"
	seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: file.ID, SourceText: "Hello", SegmentKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	var tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text)
		VALUES ($1, 'fr', 'needs_review', 'Bonjour') RETURNING id`, seg.ID).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	add := func(userID, vendorID int64, content, external string) {
		t.Helper()
		// Shared with the client, so the other vendor reads them too.
		if _, err := pool.Exec(ctx, `INSERT INTO segment_comments (translation_id, user_id, content, vendor_tenant_id, external_author, shared_at)
			VALUES ($1, $2, $3, $4, nullif($5, ''), now())`, tid, userID, content, vendorID, external); err != nil {
			t.Fatal(err)
		}
	}
	add(colleague.ID, vendorA.ID, "From my colleague", "")
	add(stranger.ID, vendorB.ID, "From the other vendor", "")
	add(stranger.ID, vendorB.ID, "From their reviewer", "Rita Reviewer")
	if _, err := pool.Exec(ctx, `INSERT INTO translation_history (translation_id, kind, created_by, vendor_tenant_id, details)
		VALUES ($1, 'file_import', $2, $3, '{"source":"review_docx","reviewer":"Rita Reviewer"}')`, tid, stranger.ID, vendorB.ID); err != nil {
		t.Fatal(err)
	}

	// The review file vendor A's member downloads.
	actingA := auth.WithActingVendorForTest(ctx, auth.ActingVendor{VendorTenantID: vendorA.ID, ClientTenantID: client.ID, VendorName: vendorA.Name})
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	docx, _, err := svc.ExportReview(actingA, client.ID, file.ID, "en", "fr", reviewdoc.FormatDOCX, true)
	if err != nil {
		t.Fatalf("ExportReview docx: %v", err)
	}
	xlsx, _, err := svc.ExportReview(actingA, client.ID, file.ID, "en", "fr", reviewdoc.FormatXLSX, true)
	if err != nil {
		t.Fatalf("ExportReview xlsx: %v", err)
	}
	// The Excel file shows the comments in its Existing comments column (G).
	for format, authors := range map[string]string{"Word": commentAuthors(t, docx), "Excel": reviewSheet(t, xlsx)[1][6]} {
		for _, want := range []string{"Ali Colleague", "Vendor Beta"} {
			if !strings.Contains(authors, want) {
				t.Errorf("%s review file authors %q lack %q", format, authors, want)
			}
		}
		for _, hidden := range []string{"Bea Stranger", "Rita Reviewer"} {
			if strings.Contains(authors, hidden) {
				t.Errorf("%s review file for vendor A names %q: %q", format, hidden, authors)
			}
		}
	}

	// The comment list and the history, as the client, vendor A and vendor B see them.
	for _, tc := range []struct {
		name   string
		viewer *int64
		sees   bool
	}{{"client", nil, false}, {"vendor A", &vendorA.ID, false}, {"vendor B", &vendorB.ID, true}} {
		comments, err := q.ListCommentsByTranslation(ctx, db.ListCommentsByTranslationParams{
			TranslationID: tid, TenantID: client.ID, ViewerVendorID: tc.viewer,
		})
		if err != nil {
			t.Fatal(err)
		}
		var external string
		for _, c := range comments {
			if c.Content == "From their reviewer" {
				external = ptr.Deref(c.ExternalAuthor)
			}
		}
		if got := external == "Rita Reviewer"; got != tc.sees {
			t.Errorf("%s: comment external_author = %q, shown = %v, want %v", tc.name, external, got, tc.sees)
		}
		history, err := q.ListTranslationHistory(ctx, db.ListTranslationHistoryParams{
			TranslationID: tid, TenantID: client.ID, ViewerVendorID: tc.viewer,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(history[0].Details), "Rita Reviewer"); got != tc.sees {
			t.Errorf("%s: history details %s, reviewer shown = %v, want %v", tc.name, history[0].Details, got, tc.sees)
		}
	}
}

// commentAuthors is every w:author of the review file's comments, joined.
func commentAuthors(t *testing.T, docx []byte) string {
	t.Helper()
	var out []string
	for _, part := range strings.Split(string(zipEntry(t, docx, "word/comments.xml")), `w:author="`)[1:] {
		out = append(out, part[:strings.Index(part, `"`)])
	}
	return strings.Join(out, " | ")
}
