package file_test

import (
	"context"
	"testing"
)

// An Excel upload whose layout names a context column stores that column's
// cell as the context of its row's segments, after publish too, never
// segments the column, and exports it unchanged.
func TestIntegrationXLSXContextColumn(t *testing.T) {
	f := newDraftUploadFixture(t, "XLSXContextColumn")
	fileID := f.uploadLayout(t, `{"sheets":[{"name":"Products","header_row":true,"context_column":"c"}]}`)

	want := "Products!A2=P-1|Products!B2=Blue chair|Products!A3=P-2|Products!B3=Red table"
	contexts := func() map[string]string {
		t.Helper()
		rows, err := f.pool.Query(context.Background(), `SELECT segment_key, context FROM segments WHERE file_id = $1`, fileID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var key, ctx string
			if err := rows.Scan(&key, &ctx); err != nil {
				t.Fatal(err)
			}
			out[key] = ctx
		}
		return out
	}
	check := func(when string) {
		t.Helper()
		if got := f.segmentKeys(t, fileID); got != want {
			t.Fatalf("segments %s %q, want %q (column C is context, not text)", when, got, want)
		}
		got := contexts()
		if got["Products!A2"] != "Bestseller" || got["Products!B2"] != "Bestseller" || got["Products!B3"] != "" {
			t.Errorf("contexts %s %v, want Bestseller on row 2 and none on row 3", when, got)
		}
	}
	check("after upload")

	f.publish(t)
	check("after publish")

	de := f.approveAndExport(t, fileID, "de")
	cellIs(t, de, "Products", "B2", "de:Blue chair")
	cellIs(t, de, "Products", "C2", "Bestseller")
}
