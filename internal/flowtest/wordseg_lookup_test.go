package flowtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// TestIntegrationTermLookup_JapaneseSourceWithoutSpaces: the editor sidebar's
// lookup for a ja→en segment lists the glossary term ウィンドウ, which stands
// as a word inside a sentence with no spaces, and not 窓, which is only part of
// 窓口 in the next one. Each org sees its own glossary only.
func TestIntegrationTermLookup_JapaneseSourceWithoutSpaces(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	userA, tenantA := testutil.RegisterUser(t, db.New(pool), "ja-lookup-a")
	userB, tenantB := testutil.RegisterUser(t, db.New(pool), "ja-lookup-b")
	projectA := jaENProject(t, router, q, userA, tenantA, map[string]string{"ウィンドウ": "window", "窓": "pane"})
	projectB := jaENProject(t, router, q, userB, tenantB, map[string]string{"ウィンドウ": "window (org B)"})

	lookup := func(projectID, userID, tenantID int64, source string) *httptest.ResponseRecorder {
		return testutil.DoRequest(t, router, "GET", fmt.Sprintf(
			"/api/terminology/lookup?project_id=%d&source_language=ja&target_language=en&source_text=%s",
			projectID, url.QueryEscape(source)), nil, userID, tenantID)
	}
	terms := func(rec *httptest.ResponseRecorder) map[string]string {
		t.Helper()
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []struct {
				SourceTerm string `json:"source_term"`
				TargetTerm string `json:"target_term"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		out := make(map[string]string, len(resp.Data))
		for _, d := range resp.Data {
			out[d.SourceTerm] = d.TargetTerm
		}
		return out
	}

	got := terms(lookup(projectA, userA, tenantA, "ここをクリックして新しいウィンドウを開く"))
	if len(got) != 1 || got["ウィンドウ"] != "window" {
		t.Fatalf("lookup for the window sentence = %v, want only ウィンドウ → window", got)
	}
	if got := terms(lookup(projectA, userA, tenantA, "窓口に行ってください。")); len(got) != 0 {
		t.Fatalf("lookup for the counter sentence = %v, want nothing: 窓 is only part of 窓口", got)
	}

	if got := terms(lookup(projectB, userB, tenantB, "ここをクリックして新しいウィンドウを開く")); len(got) != 1 || got["ウィンドウ"] != "window (org B)" {
		t.Fatalf("org B's lookup = %v, want only its own ウィンドウ → window (org B)", got)
	}
	testutil.AssertStatus(t, lookup(projectA, userB, tenantB, "ここをクリックして新しいウィンドウを開く"), http.StatusNotFound)
}

// jaENProject makes a ja→en term base with the given terms (Japanese source →
// approved English target), a template that reads it, and a project on that
// template, and returns the project's id.
func jaENProject(t *testing.T, router http.Handler, q db.Querier, userID, tenantID int64, glossary map[string]string) int64 {
	t.Helper()
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	rec := testutil.DoRequest(t, router, "POST", "/api/terminology", map[string]string{
		"name": "UI terms (ja→en)", "source_language": "ja", "target_language": "en",
	}, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	testutil.DecodeJSON(t, rec, &created)
	baseID := created.Data.ID

	for ja, en := range glossary {
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/terminology/%d/concepts", baseID), map[string]any{
			"terms": []map[string]string{
				{"language": "ja", "text": ja},
				{"language": "en", "text": en, "status": "approved"},
			},
		}, userID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusCreated)
	}

	rec = testutil.DoRequest(t, router, "POST", "/api/templates", map[string]any{
		"workflow_id": testutil.LibraryWorkflow(t, q, tenantID),
		"name":        "ja→en template",
	}, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	testutil.DecodeJSON(t, rec, &created)
	templateID := created.Data.ID

	rec = testutil.DoRequest(t, router, "PUT", fmt.Sprintf("/api/templates/%d/terminology", templateID), map[string]any{
		"assignments": []map[string]any{{
			"term_base_id": baseID, "source_language": "ja", "target_language": "en", "mode": "read", "priority": 1,
		}},
	}, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	rec = testutil.DoRequest(t, router, "POST", "/api/projects", map[string]any{
		"name": "Japanese manual", "source_language": "ja", "target_languages": []string{"en"}, "template_id": templateID,
	}, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	testutil.DecodeJSON(t, rec, &created)
	return created.Data.ID
}
