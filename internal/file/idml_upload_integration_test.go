package file_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/parser/idmltest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An uploaded InDesign file stores one segment per sentence, in reading
// order, each with the place it comes from and its chips; text on a hidden
// layer is not stored.
func TestIntegrationUploadIDML_StoresSegments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "LayoutCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "layout@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Brochures", "en", []string{"fr"})

	rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "brochure.idml", idmltest.Build(idmltest.JourneyDoc()), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			ID     int64  `json:"id"`
			Format string `json:"format"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.Format != "idml" {
		t.Errorf("format = %q, want idml", resp.Data.Format)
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
	want := []seg{
		{"Summer brochure", "spread:1", ""},
		{"Our trails open in June.", "spread:1", ""},
		{"Book early on our website.", "spread:1", `<g id="1" ctype="bold">Book</g> early on <g id="2" ctype="x-html-a">our website</g>.`},
		{"Trail", "spread:1/table", ""},
		{"Length", "spread:1/table", ""},
		{"Printed on recycled paper", "master:1", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("stored %d segments %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("segment %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// An InDesign document the app cannot read gets a message that says how to
// save it as IDML.
func TestIntegrationUpload_InDesignErrorsSayHowToFix(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "FixLayoutCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "fixlayout@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Fixes", "en", []string{"fr"})

	blank := idmltest.Build(idmltest.Doc{
		Spreads: []string{idmltest.TextFrame("tf1", "u1", idmltest.DefaultLayer, "")},
		Stories: []idmltest.Story{{Self: "u1", Body: idmltest.PSR("$ID/NormalParagraphStyle", idmltest.CSR("", idmltest.Content(" ")))}},
	})
	cases := []struct {
		filename string
		content  []byte
		want     string
	}{
		{"brochure.indd", []byte{0x06, 0x06, 0xED, 0xF5, 0xD8, 0x1D, 0x46, 0xE5}, "select InDesign CS4 or later (IDML)"},
		{"template.indt", []byte{0x06, 0x06, 0xED, 0xF5}, "select InDesign CS4 or later (IDML)"},
		{"layout.inx", []byte("<?xml version=\"1.0\"?><Document/>"), "select InDesign CS4 or later (IDML)"},
		{"broken.idml", []byte("not a zip"), "not a valid InDesign Markup file (.idml)"},
		{"blank.idml", blank, "InDesign file has no text to translate"},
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
