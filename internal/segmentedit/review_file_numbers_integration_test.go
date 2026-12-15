package segmentedit_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"openloc/internal/reviewdoc"
	"openloc/internal/testutil"
)

// The pieces of a split keep the editor's numbers (1, 1.1, 2) in the Word
// review file, and the preview of its import names a piece by that number.
func TestIntegrationSplit_ReviewFileKeepsTheNumbers(t *testing.T) {
	f := newFixture(t)
	res := f.split(t, "de", f.trs["de"][0].ID, len("Press the button"))
	f.exec(t, `UPDATE translations SET active_text = 'und warten Sie auf das Licht' WHERE id = $1`, res.TranslationIDs[1])

	rec := testutil.DoRequest(t, f.router, http.MethodGet,
		fmt.Sprintf("/api/jobs/%d/export?format=review_docx", f.jobs["de"].ID), nil, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body.String())
	}
	doc, err := reviewdoc.ReadDOCX(context.Background(), rec.Body.Bytes())
	if err != nil {
		t.Fatalf("read the review file: %v", err)
	}
	var numbers []string
	for _, row := range doc.Rows {
		numbers = append(numbers, row.Number)
	}
	if want := []string{"1", "1.1", "2"}; !slices.Equal(numbers, want) {
		t.Fatalf("# column = %v, want %v", numbers, want)
	}

	// The reviewer changes the second piece.
	piece := doc.Rows[1]
	edited, err := reviewdoc.WriteDOCX(reviewdoc.Table{
		Meta: reviewdoc.Meta{FileID: f.file.ID, FileName: f.file.Name, SourceLanguage: "en", TargetLanguage: "de"},
		Rows: []reviewdoc.Row{{Number: piece.Number, Key: piece.Key, SourceRich: piece.Source, TargetRich: "und auf das Licht warten"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/files/%d/reimport?lang=de&dry_run=true&force=true", f.file.ID),
		"guide_de_review.docx", "", string(edited), f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	pre := testutil.DecodeData[struct {
		Changes []struct {
			Number  string `json:"number"`
			NewText string `json:"new_text"`
		} `json:"changes"`
	}](t, rec)
	if len(pre.Changes) != 1 || pre.Changes[0].Number != "1.1" || pre.Changes[0].NewText != "und auf das Licht warten" {
		t.Errorf("preview changes = %+v, want the one change on row 1.1", pre.Changes)
	}
}
