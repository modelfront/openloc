package filterprofile_test

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A file configuration's extra file endings: stored lower case with the dot,
// only endings OpenLoc does not read, each owned by one configuration of the
// organization, never copied, kept by a save that leaves them out, and freed
// by a delete. Another organization may use the same ending.
func TestIntegrationFilterExtensions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "FilterEndings")
	owner := testutil.SeedUser(t, q, tenant.ID, "o@filter-endings.test", "pass")
	other := testutil.SeedTenant(t, q, "FilterEndingsOther")
	otherOwner := testutil.SeedUser(t, q, other.ID, "o@filter-endings-other.test", "pass")

	call := func(method, path string, body any) (int, string, profileResp) {
		t.Helper()
		rec := testutil.DoRequest(t, router, method, path, body, owner.ID, tenant.ID)
		var out profileResp
		if rec.Code < 300 && rec.Code != http.StatusNoContent {
			testutil.DecodeJSON(t, rec, &out)
		}
		return rec.Code, rec.Body.String(), out
	}
	create := func(name, format string, endings []string) profileResp {
		t.Helper()
		code, body, out := call("POST", "/api/filter-profiles", map[string]any{"name": name, "format": format, "options": map[string]any{}, "extensions": endings})
		if code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, code, body)
		}
		return out
	}

	arb := create("ARB", "json_i18n", []string{" ARB", ".arb", "arb-src"}).Data
	if want := []string{".arb", ".arb-src"}; !reflect.DeepEqual(arb.Extensions, want) {
		t.Errorf("extensions = %v, want %v", arb.Extensions, want)
	}

	t.Run("refused_endings", func(t *testing.T) {
		for _, c := range []struct {
			format  string
			endings []string
			want    string
		}{
			{"json_i18n", []string{".json"}, "already reads .json"},
			{"xml", []string{"xls"}, "already reads .xls"},
			{"xml", []string{".zip"}, "already reads .zip"},
			{"txt", []string{"a.b"}, "not a file ending"},
			{"txt", []string{".prop erties"}, "not a file ending"},
			{"flare", []string{".flx"}, "MadCap Flare"},
		} {
			code, body, _ := call("POST", "/api/filter-profiles", map[string]any{"name": "Refused " + c.format + c.endings[0], "format": c.format, "options": map[string]any{}, "extensions": c.endings})
			if code != http.StatusBadRequest || !strings.Contains(body, c.want) {
				t.Errorf("%s %v: %d %s, want 400 with %q", c.format, c.endings, code, body, c.want)
			}
			// The form shows it under the endings field.
			if !strings.Contains(body, `"field":"extensions"`) {
				t.Errorf("%s %v: %s, want the error on the extensions field", c.format, c.endings, body)
			}
		}
		many := make([]string, 21)
		for i := range many {
			many[i] = fmt.Sprintf(".e%d", i)
		}
		if code, _, _ := call("POST", "/api/filter-profiles", map[string]any{"name": "Many", "format": "txt", "options": map[string]any{}, "extensions": many}); code != http.StatusBadRequest {
			t.Errorf("21 endings: %d, want 400", code)
		}
	})

	t.Run("ending_taken_by_another_configuration", func(t *testing.T) {
		code, body, _ := call("POST", "/api/filter-profiles", map[string]any{"name": "Also ARB", "format": "txt", "options": map[string]any{}, "extensions": []string{".ARB"}})
		if code != http.StatusConflict || !strings.Contains(body, `\"ARB\" already reads .arb`) || !strings.Contains(body, `"field":"extensions"`) {
			t.Errorf("taken ending: %d %s, want 409 naming ARB, on the extensions field", code, body)
		}
		// Nothing of the refused create is stored.
		rec := testutil.DoRequest(t, router, "GET", "/api/filter-profiles?format=txt", nil, owner.ID, tenant.ID)
		if strings.Contains(rec.Body.String(), "Also ARB") {
			t.Error("the refused configuration was stored")
		}
	})

	t.Run("another_organization_may_use_it", func(t *testing.T) {
		rec := testutil.DoRequest(t, router, "POST", "/api/filter-profiles", map[string]any{"name": "Their ARB", "format": "json_i18n", "options": map[string]any{}, "extensions": []string{".arb"}}, otherOwner.ID, other.ID)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		// The list of each organization shows only its own endings.
		rec = testutil.DoRequest(t, router, "GET", "/api/filter-profiles?format=json_i18n", nil, otherOwner.ID, other.ID)
		if strings.Contains(rec.Body.String(), ".arb-src") {
			t.Errorf("the other organization sees this one's endings: %s", rec.Body.String())
		}
	})

	t.Run("a_copy_takes_no_endings", func(t *testing.T) {
		code, body, out := call("POST", "/api/filter-profiles", map[string]any{"name": "ARB copy", "from": arb.ID})
		if code != http.StatusCreated {
			t.Fatalf("copy: %d %s", code, body)
		}
		if out.Data.Extensions == nil || len(out.Data.Extensions) != 0 {
			t.Errorf("copy extensions = %v, want []", out.Data.Extensions)
		}
	})

	t.Run("update_keeps_replaces_and_clears", func(t *testing.T) {
		path := fmt.Sprintf("/api/filter-profiles/%d", arb.ID)
		code, body, kept := call("PUT", path, map[string]any{"name": "ARB files", "options": map[string]any{}, "updated_at": arb.UpdatedAt})
		if code != http.StatusOK || !reflect.DeepEqual(kept.Data.Extensions, arb.Extensions) {
			t.Fatalf("update without extensions: %d %s, want the endings kept", code, body)
		}
		code, body, replaced := call("PUT", path, map[string]any{"name": "ARB files", "options": map[string]any{}, "extensions": []string{".arb"}, "updated_at": kept.Data.UpdatedAt})
		if code != http.StatusOK || !reflect.DeepEqual(replaced.Data.Extensions, []string{".arb"}) {
			t.Fatalf("replace: %d %s", code, body)
		}
		// .arb-src is free again.
		create("ARB source", "json_i18n", []string{".arb-src"})
		code, body, cleared := call("PUT", path, map[string]any{"name": "ARB files", "options": map[string]any{}, "extensions": []string{}, "updated_at": replaced.Data.UpdatedAt})
		if code != http.StatusOK || len(cleared.Data.Extensions) != 0 {
			t.Fatalf("clear: %d %s", code, body)
		}
	})

	t.Run("delete_frees_the_endings", func(t *testing.T) {
		pxml := create("PXML", "xml", []string{".pxml"}).Data
		if code, body, _ := call("DELETE", fmt.Sprintf("/api/filter-profiles/%d", pxml.ID), nil); code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", code, body)
		}
		create("PXML again", "xml", []string{".pxml"})
	})
}
