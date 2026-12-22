package filterprofile_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A regex text configuration is reached only through its endings: it needs
// at least one and at least one rule, and no project, template or org
// default may name one.
func TestIntegrationFilterRegexProfile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "FilterRegex")
	owner := testutil.SeedUser(t, q, tenant.ID, "o@filter-regex.test", "pass")
	call := func(method, path string, body any) (int, string, profileResp) {
		t.Helper()
		rec := testutil.DoRequest(t, router, method, path, body, owner.ID, tenant.ID)
		var out profileResp
		if rec.Code < 300 && rec.Code != http.StatusNoContent {
			testutil.DecodeJSON(t, rec, &out)
		}
		return rec.Code, rec.Body.String(), out
	}
	rules := map[string]any{"regex": map[string]any{"rules": []map[string]string{{"name": "Entry", "pattern": `^(?P<key>\w+)=(?P<source>.*)$`}}}}

	code, body, _ := call("POST", "/api/filter-profiles", map[string]any{"name": "No ending", "format": "regex", "options": rules})
	if code != http.StatusBadRequest || !strings.Contains(body, "at least one file ending") || !strings.Contains(body, `"field":"extensions"`) {
		t.Errorf("no ending: %d %s, want 400 on the extensions field", code, body)
	}
	code, body, _ = call("POST", "/api/filter-profiles", map[string]any{"name": "No rule", "format": "regex", "options": map[string]any{}, "extensions": []string{".dat"}})
	if code != http.StatusBadRequest || !strings.Contains(body, "at least one rule") {
		t.Errorf("no rule: %d %s, want 400", code, body)
	}

	code, body, created := call("POST", "/api/filter-profiles", map[string]any{"name": "Dat", "format": "regex", "options": rules, "extensions": []string{".dat"}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	p := created.Data
	if p.Format != filterprofile.FormatRegex || p.Options.Regex == nil || len(p.Options.Regex.Rules) != 1 || p.Options.InlineHTML != nil {
		t.Errorf("created = %+v, want the rule and nothing else", p.Options)
	}

	path := fmt.Sprintf("/api/filter-profiles/%d", p.ID)
	code, body, _ = call("PUT", path, map[string]any{"name": "Dat", "options": rules, "extensions": []string{}, "updated_at": p.UpdatedAt})
	if code != http.StatusBadRequest || !strings.Contains(body, "at least one file ending") {
		t.Errorf("clearing the endings: %d %s, want 400", code, body)
	}
	// A save that leaves the endings out keeps them.
	if code, body, _ = call("PUT", path, map[string]any{"name": "Dat files", "options": rules, "updated_at": p.UpdatedAt}); code != http.StatusOK {
		t.Errorf("rename: %d %s", code, body)
	}

	code, body, _ = call("PUT", "/api/filter-profiles/defaults", map[string]any{"format": "regex", "filter_profile_id": p.ID})
	if code != http.StatusBadRequest || !strings.Contains(body, "cannot be an organization default") {
		t.Errorf("org default: %d %s, want 400 saying it cannot be the default", code, body)
	}
	project := testutil.SeedProject(t, q, tenant.ID, "Regex", "en", []string{"fr"})
	if err := filterprofile.SetChoices(testutil.Ctx(), q, tenant.ID, project.SettingsProfileID, map[string]*int64{"regex": &p.ID}); err == nil {
		t.Error("a project named a regex text configuration")
	}
}
