package portal_test

// The portal takes a file by an extra file ending of the organization's file
// configurations, as a project upload does: read in the configuration's
// format. Endings belong to one organization only.

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
)

func TestIntegrationPortalTakesExtraFileEndings(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	ctx := testutil.Ctx()
	svc := filterprofile.NewService(f.q, f.pool)
	if _, err := svc.Create(ctx, f.tenant, 0, filterprofile.Input{Name: "ARB", Format: "json_i18n",
		Options: &filterprofile.Options{}, Extensions: &[]string{".arb"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, f.tenant, 0, filterprofile.Input{Name: "Sheets", Format: "xlsx",
		Options: &filterprofile.Options{}, Extensions: &[]string{".sheet"}}); err != nil {
		t.Fatal(err)
	}
	// Another organization's ending, which this one neither lists nor takes.
	if _, err := svc.Create(ctx, f.other, 0, filterprofile.Input{Name: "Other", Format: "json_i18n",
		Options: &filterprofile.Options{}, Extensions: &[]string{".other"}}); err != nil {
		t.Fatal(err)
	}
	arb := testutil.UploadFile{Name: "app_en.arb", Content: []byte(`{"title": "Hello world"}`)}
	formatOf := func(t *testing.T, projectID int64) string {
		t.Helper()
		var got string
		if err := f.pool.QueryRow(ctx, `SELECT format::text FROM files WHERE project_id = $1`, projectID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("config_lists_the_orgs_endings", func(t *testing.T) {
		rec := f.asReq("GET", "/api/portal/config", nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var cfg struct {
			Data struct {
				FileEndings []string `json:"file_endings"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &cfg)
		if strings.Join(cfg.Data.FileEndings, ",") != ".arb,.sheet" {
			t.Fatalf("file_endings = %v, want [.arb .sheet]", cfg.Data.FileEndings)
		}
	})

	t.Run("new_request", func(t *testing.T) {
		rec := f.uploadFiles([]testutil.UploadFile{arb}, []string{"fr"})
		testutil.AssertStatus(t, rec, http.StatusCreated)
		if got := formatOf(t, decodeRequest(t, rec).ID); got != "json_i18n" {
			t.Fatalf("format = %s, want json_i18n", got)
		}
	})

	t.Run("added_to_a_request", func(t *testing.T) {
		rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file.")}, []string{"fr"})
		testutil.AssertStatus(t, rec, http.StatusCreated)
		id := decodeRequest(t, rec).ID
		rec = f.addFiles(f.req, "requester", id, arb)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1 AND format = 'json_i18n'`, id); n != 1 {
			t.Fatalf("%d JSON files in the request, want the .arb file", n)
		}
	})

	t.Run("draft_workbook_sent", func(t *testing.T) {
		book := workbook(t, []string{"en", "fr"}, []string{"Hello", ""})
		d := decodeRequest(t, f.draft(testutil.UploadFile{Name: "catalog.sheet", Content: book}))
		if d.Status != "draft" || len(d.Files) != 1 {
			t.Fatalf("draft = %+v, want the workbook in it", d)
		}
		rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
		testutil.AssertStatus(t, rec, http.StatusOK)
	})

	t.Run("another_orgs_ending_is_refused", func(t *testing.T) {
		rec := f.uploadFiles([]testutil.UploadFile{{Name: "app_en.other", Content: arb.Content}}, []string{"fr"})
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "app_en.other") {
			t.Fatalf("refusal = %s, want it to name the file", rec.Body.String())
		}
	})
}
