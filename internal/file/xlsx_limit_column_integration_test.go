package file_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/parser"
	"openloc/internal/testutil"
)

// maxLengths is each segment's stored limit by its cell; a segment without
// one is absent.
func (f draftUploadFixture) maxLengths(t *testing.T, fileID int64) map[string]int32 {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT segment_key, max_length FROM segments WHERE file_id = $1`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int32{}
	for rows.Next() {
		var key string
		var limit *int32
		if err := rows.Scan(&key, &limit); err != nil {
			t.Fatal(err)
		}
		if limit != nil {
			out[key] = *limit
		}
	}
	return out
}

// An Excel upload whose layout names a limit column stores that column's
// number as the limit of its row's segments, after publish too, gives a row
// without a number no limit, never segments the column, and exports it
// unchanged.
func TestIntegrationXLSXLimitColumn(t *testing.T) {
	f := newDraftUploadFixture(t, "XLSXLimitColumn")
	fileID := f.uploadLayout(t, `{"sheets":[{"name":"Products","header_row":true,"columns":["B"],"limit_column":"f"}]}`)

	layout, err := parser.ParseXLSXLayout([]byte(f.storedLayout(t, fileID)))
	if err != nil || len(layout.Sheets) != 1 || layout.Sheets[0].LimitColumn != "F" {
		t.Errorf("stored layout %+v (%v), want limit column F", layout, err)
	}
	check := func(when string) {
		t.Helper()
		if got, want := f.segmentKeys(t, fileID), "Products!B2=Blue chair|Products!B3=Red table"; got != want {
			t.Fatalf("segments %s %q, want %q", when, got, want)
		}
		got := f.maxLengths(t, fileID)
		if len(got) != 1 || got["Products!B2"] != 12 {
			t.Errorf("limits %s %v, want 12 on row 2 and none on row 3", when, got)
		}
	}
	check("after upload")

	f.publish(t)
	check("after publish")

	de := f.approveAndExport(t, fileID, "de")
	cellIs(t, de, "Products", "B2", "de:Blue chair")
	cellIs(t, de, "Products", "F2", "12")
}

// A layout change on a draft file reads the limits of the new limit column,
// and a limit column that is also translated is refused.
func TestIntegrationXLSXLimitColumn_SetLayout(t *testing.T) {
	f := newDraftUploadFixture(t, "XLSXLimitColumnSet")
	fileID := f.uploadLayout(t, `{"sheets":[{"name":"Products","header_row":true,"columns":["B"]}]}`)
	if got := f.maxLengths(t, fileID); len(got) != 0 {
		t.Fatalf("limits without a limit column %v, want none", got)
	}

	rec := f.setLayout(t, fileID, `{"sheets":[{"name":"Products","header_row":true,"columns":["B"],"limit_column":"F"}]}`)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.maxLengths(t, fileID); len(got) != 1 || got["Products!B2"] != 12 {
		t.Errorf("limits after the layout change %v, want 12 on row 2", got)
	}

	rec = f.setLayout(t, fileID, `{"sheets":[{"name":"Products","header_row":true,"columns":["B"],"limit_column":"B"}]}`)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "both translated and the character limit") {
		t.Errorf("body %s, want the limit column refusal", rec.Body.String())
	}
}
