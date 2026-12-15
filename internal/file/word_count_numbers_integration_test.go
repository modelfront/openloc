package file_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/xuri/excelize/v2"

	"openloc/internal/testutil"
)

// numbersSource has two words and two standalone numbers.
const numbersSource = `{"a": "Order 42 items: $9.99"}`

// A standalone number is a word by default. An owner may turn that off; files
// uploaded after the change are counted without numbers, files uploaded
// before keep their counts, and publishing a draft keeps each file's count.
func TestIntegrationWordCountFollowsOrgNumberChoice(t *testing.T) {
	f := newDraftUploadFixture(t, "WordCountNumbers")
	owner := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "owner@wordcountnumbers.test", "pass", "owner")

	before := f.upload(t, "before.json", numbersSource)
	if n := f.count(t, `SELECT word_count FROM segments WHERE file_id = $1`, before); n != 4 {
		t.Errorf("default: segment word_count = %d, want 4 (numbers are words)", n)
	}

	// Only an owner or admin changes it.
	rec := testutil.DoRequestWithRole(t, f.router, "PUT", "/api/org/settings",
		map[string]any{"count_numbers_as_words": false}, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	rec = testutil.DoRequestWithRole(t, f.router, "PUT", "/api/org/settings",
		map[string]any{"count_numbers_as_words": false}, owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var settings struct {
		CountNumbersAsWords bool `json:"count_numbers_as_words"`
	}
	testutil.DecodeJSON(t, rec, &settings)
	if settings.CountNumbersAsWords {
		t.Fatal("PUT response still counts numbers as words")
	}
	// A change of another setting leaves it as it is.
	rec = testutil.DoRequestWithRole(t, f.router, "PUT", "/api/org/settings",
		map[string]any{"open_registration": true}, owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequestWithRole(t, f.router, "GET", "/api/org/settings", nil, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &settings)
	if settings.CountNumbersAsWords {
		t.Error("an open_registration change turned counting numbers back on")
	}

	after := f.upload(t, "after.json", numbersSource)
	if n := f.count(t, `SELECT word_count FROM segments WHERE file_id = $1`, after); n != 2 {
		t.Errorf("numbers off: segment word_count = %d, want 2", n)
	}
	if n := f.count(t, `SELECT word_count FROM segments WHERE file_id = $1`, before); n != 4 {
		t.Errorf("file uploaded before the change: word_count = %d, want 4 kept", n)
	}

	rec = testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/publish", f.draftID),
		map[string]any{"analyze": false}, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	for fileID, want := range map[int64]int{before: 4, after: 2} {
		if n := f.count(t, `SELECT count(*) FROM jobs WHERE file_id = $1 AND word_count = $2`, fileID, want); n != 2 {
			t.Errorf("file %d: %d jobs with word_count %d, want both languages", fileID, n, want)
		}
	}
}

// A draft whose stored segments no longer match a parse is parsed again at
// publish, and counted the way the file was at upload, not by today's choice.
func TestIntegrationDraftReparseKeepsFileNumberChoice(t *testing.T) {
	f := newDraftUploadFixture(t, "WordCountReparse")
	fileID := f.upload(t, "numbers.json", numbersSource)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET source_text = 'stale' WHERE file_id = $1`, fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET count_numbers_as_words = false WHERE id = $1`, f.tenant.ID); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/publish", f.draftID),
		map[string]any{"analyze": false}, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if n := f.count(t, `SELECT word_count FROM segments WHERE file_id = $1`, fileID); n != 4 {
		t.Errorf("reparsed segment word_count = %d, want 4 (the file counts numbers)", n)
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE file_id = $1 AND word_count = 4`, fileID); n != 2 {
		t.Errorf("%d jobs with word_count 4, want both languages", n)
	}
}

// A new column layout for a draft workbook segments it again, counted the way
// the file was at upload, not by today's choice.
func TestIntegrationXLSXRelayoutKeepsFileNumberChoice(t *testing.T) {
	f := newDraftUploadFixture(t, "WordCountRelayout")
	book := excelize.NewFile()
	if err := book.SetSheetName("Sheet1", "Prices"); err != nil {
		t.Fatal(err)
	}
	for cell, v := range map[string]string{"A1": "Pay $9.99 now", "B1": "Ships in 2 days"} {
		if err := book.SetCellValue("Prices", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := book.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", f.draftID), "prices.xlsx", buf.Bytes(),
		map[string]string{"xlsx_layout": `{"sheets":[{"name":"Prices","columns":["A"]}]}`}, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	fileID := resp.Data.ID
	// Uploaded while the org counted no numbers; the org counts them now.
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE files SET count_numbers_as_words = false WHERE id = $1`, fileID); err != nil {
		t.Fatal(err)
	}

	testutil.AssertStatus(t, f.setLayout(t, fileID, `{"sheets":[{"name":"Prices"}]}`), http.StatusOK)
	if n := f.count(t, `SELECT count(*) FROM segments WHERE file_id = $1`, fileID); n != 2 {
		t.Fatalf("segments after the relayout = %d, want both cells", n)
	}
	if n := f.count(t, `SELECT sum(word_count) FROM segments WHERE file_id = $1`, fileID); n != 5 {
		t.Errorf("word_count after the relayout = %d, want 5 (Pay now + Ships in days; the file counts no numbers)", n)
	}
}
