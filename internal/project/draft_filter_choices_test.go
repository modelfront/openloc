package project_test

// A draft's file configuration per format. The New project page has no
// pickers for it: the server sets it from where the form came from, so the
// upload dialog starts from it and a file left alone is read with it. A
// template picked after the draft exists replaces it, clearing the template
// goes back to the organization's defaults, and a duplicate of a project
// (source_project_id) keeps the original's.

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
)

func TestIntegrationDraftFilterChoices(t *testing.T) {
	f, cleanup := newDraftFixture(t, "draftfilters")
	defer cleanup()
	ctx := testutil.Ctx()
	plainJSON := testutil.BuiltinFilterProfile(t, f.q, "builtin:json_i18n-plain@1")
	plainPO := testutil.BuiltinFilterProfile(t, f.q, "builtin:po-plain@1")
	plainXLSX := testutil.BuiltinFilterProfile(t, f.q, "builtin:xlsx-plain@1")
	if err := filterprofile.SetOrgDefault(ctx, f.q, f.tenant.ID, f.user.ID, "json_i18n", &plainJSON); err != nil {
		t.Fatal(err)
	}
	tmpl := testutil.SeedTemplate(t, f.q, f.tenant.ID, "Plain PO")
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, tmpl.SettingsProfileID, map[string]*int64{"po": &plainPO}); err != nil {
		t.Fatal(err)
	}
	original := testutil.SeedProject(t, f.q, f.tenant.ID, "Original", "en", []string{"de"})
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, original.SettingsProfileID, map[string]*int64{"xlsx": &plainXLSX}); err != nil {
		t.Fatal(err)
	}
	choices := func(t *testing.T, id int64) string {
		t.Helper()
		return fmt.Sprint(testutil.FilterChoices(t, f.q, f.project(t, id).SettingsProfileID))
	}
	want := func(m map[string]int64) string { return fmt.Sprint(m) }
	save := func(t *testing.T, id int64, body map[string]any) {
		t.Helper()
		testutil.AssertStatus(t, f.saveDraft(t, id, body), http.StatusOK)
	}

	t.Run("template_picked_after_the_draft_exists", func(t *testing.T) {
		id := f.createDraft(t, map[string]any{"name": "Later template"})
		if got := choices(t, id); got != want(map[string]int64{"json_i18n": plainJSON}) {
			t.Fatalf("new draft = %s, want the org default", got)
		}
		save(t, id, map[string]any{"name": "Later template", "template_id": tmpl.ID})
		if got := choices(t, id); got != want(map[string]int64{"po": plainPO}) {
			t.Errorf("after picking the template = %s, want the template's only", got)
		}
		save(t, id, map[string]any{"name": "Later template"})
		if got := choices(t, id); got != want(map[string]int64{"json_i18n": plainJSON}) {
			t.Errorf("after clearing the template = %s, want the org default", got)
		}
	})

	t.Run("duplicate_keeps_the_original", func(t *testing.T) {
		id := f.createDraft(t, map[string]any{"name": "Copy", "source_project_id": original.ID})
		if got := choices(t, id); got != want(map[string]int64{"xlsx": plainXLSX}) {
			t.Fatalf("duplicate draft = %s, want the original's", got)
		}
		save(t, id, map[string]any{"name": "Copy", "source_project_id": original.ID})
		if got := choices(t, id); got != want(map[string]int64{"xlsx": plainXLSX}) {
			t.Errorf("after an autosave = %s, want the original's", got)
		}
		// A reopened draft no longer knows its original: the save names none.
		save(t, id, map[string]any{"name": "Copy, reopened"})
		if got := choices(t, id); got != want(map[string]int64{"xlsx": plainXLSX}) {
			t.Errorf("after reopening and saving = %s, want still the original's", got)
		}
	})

	// The page names the original on every save, also after somebody moved it
	// to Trash: the draft holds its choices already and must still save.
	t.Run("original_deleted_while_the_duplicate_is_open", func(t *testing.T) {
		gone := testutil.SeedProject(t, f.q, f.tenant.ID, "Gone soon", "en", []string{"de"})
		if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, gone.SettingsProfileID, map[string]*int64{"xlsx": &plainXLSX}); err != nil {
			t.Fatal(err)
		}
		id := f.createDraft(t, map[string]any{"name": "Copy", "source_project_id": gone.ID})
		if _, err := f.pool.Exec(ctx, `UPDATE projects SET deleted_at = now() WHERE id = $1`, gone.ID); err != nil {
			t.Fatal(err)
		}
		save(t, id, map[string]any{"name": "Copy", "source_project_id": gone.ID})
		if got := choices(t, id); got != want(map[string]int64{"xlsx": plainXLSX}) {
			t.Errorf("after the original was deleted = %s, want still its choices", got)
		}
	})

	t.Run("another_organizations_project_is_refused", func(t *testing.T) {
		other := testutil.SeedTenant(t, f.q, "draftfilters-other")
		theirs := testutil.SeedProject(t, f.q, other.ID, "Theirs", "en", []string{"de"})
		before := testutil.CountRows(t, f.pool, `SELECT count(*) FROM projects WHERE tenant_id = $1`, f.tenant.ID)
		rec := testutil.DoRequestWithRole(t, f.router, "POST", "/api/projects",
			map[string]any{"name": "Stolen", "status": "draft", "source_project_id": theirs.ID}, f.user.ID, f.tenant.ID, "project_manager")
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Errorf("create with another org's project = %d %s, want 400 or 404", rec.Code, rec.Body.String())
		}
		if after := testutil.CountRows(t, f.pool, `SELECT count(*) FROM projects WHERE tenant_id = $1`, f.tenant.ID); after != before {
			t.Errorf("projects %d → %d after a refused create", before, after)
		}
	})
}
