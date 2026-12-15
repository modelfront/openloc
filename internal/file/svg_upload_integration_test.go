package file_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An uploaded SVG drawing stores one segment per text element, with its
// lines as tags and its group's title as context.
func TestIntegrationUploadSVG_StoresSegments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "ArtworkCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "artwork@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Stickers", "en", []string{"de"})

	src, err := os.ReadFile("../parser/testdata/svg/illustrator.svg")
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "sticker.svg", src, nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			ID     int64  `json:"id"`
			Format string `json:"format"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.Format != "svg" {
		t.Errorf("format = %q, want svg", resp.Data.Format)
	}

	rows, err := pool.Query(ctx, `
		SELECT source_text, COALESCE(context, ''), COALESCE(source_rich_text, '')
		FROM segments WHERE file_id = $1 ORDER BY position`, resp.Data.ID)
	if err != nil {
		t.Fatalf("query segments: %v", err)
	}
	defer rows.Close()
	type seg struct{ text, context, rich string }
	var got []seg
	for rows.Next() {
		var s seg
		if err := rows.Scan(&s.text, &s.context, &s.rich); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	wantTexts := []string{"Window sticker", "Energy saving window", "The frame keeps the warmth inside the house.", "Safe & sound"}
	if len(got) != len(wantTexts) {
		t.Fatalf("stored %d segments %+v, want %d", len(got), got, len(wantTexts))
	}
	for i, w := range wantTexts {
		if got[i].text != w {
			t.Errorf("segment %d = %q, want %q", i, got[i].text, w)
		}
	}
	if got[1].context != "Window sticker" {
		t.Errorf("context = %q, want the group title", got[1].context)
	}
	if !strings.Contains(got[2].rich, `ctype="x-xml-tspan"`) {
		t.Errorf("rich = %q, want a tag per line", got[2].rich)
	}
}

// Illustrator files and SVG files the app cannot read get a message that
// says how to save them as SVG.
func TestIntegrationUpload_IllustratorErrorsSayHowToFix(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "FixArtworkCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "fixartwork@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Fixes", "en", []string{"de"})

	outlines, err := os.ReadFile("../parser/testdata/svg/outlines.svg")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		filename string
		content  []byte
		want     string
	}{
		{"logo.ai", []byte("%PDF-1.6\n%âãÏÓ"), "select SVG (svg) as the format"},
		{"logo.eps", []byte("%!PS-Adobe-3.0 EPSF-3.0"), "select SVG (svg) as the format"},
		{"logo.svgz", []byte{0x1f, 0x8b, 0x08}, "not SVG Compressed"},
		{"broken.svg", []byte("<svg><text>open"), "not a valid SVG file"},
		{"outlines.svg", outlines, "converted to outlines"},
	}
	for _, tc := range cases {
		t.Run(tc.filename, func(t *testing.T) {
			rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), tc.filename, tc.content, nil, user.ID, tenant.ID, "")
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("body %s, want it to contain %q", rec.Body.String(), tc.want)
			}
		})
	}
}
