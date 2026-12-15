package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Contract tests validate that API JSON responses match the TypeScript interfaces
// in web/src/types/generated.ts. If a field is renamed or removed in Go, these tests break,
// preventing silent Go/TS type drift.

// TestContractProjectListResponse validates GET /api/projects matches TS Project interface.
func TestContractProjectListResponse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ContractCo")
	user := testutil.SeedUser(t, q, tenant.ID, "contract@test.com", "pass")
	testutil.SeedProject(t, q, tenant.ID, "Test", "en", []string{"fr", "de"})

	rec := testutil.DoRequest(t, router, "GET", "/api/projects", nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// /api/projects is cursor-paginated (httputil.Paginated): the
	// response is {data: [...], cursor: 0, has_more: false} with cursor as a
	// number, so decode data as RawMessage first.
	var envelope map[string]json.RawMessage
	testutil.DecodeJSON(t, rec, &envelope)
	var data []map[string]json.RawMessage
	if err := json.Unmarshal(envelope["data"], &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}

	if len(data) == 0 {
		t.Fatal("expected at least 1 project")
	}

	// TS: interface Project — see web/src/types/generated.ts. Pins
	// status / customer_id / created_by too, so accidental JSON tag drops
	// are caught by the contract gate.
	requiredKeys := []string{
		"id", "name", "description", "source_language", "target_languages",
		"template_id", "created_at", "updated_at",
		"status", "customer_id", "created_by",
	}
	assertKeysPresent(t, "Project", data[0], requiredKeys)
}

// TestContractTMListResponse validates GET /api/tms matches TS TMCollection interface.
func TestContractTMListResponse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ContractCo")
	user := testutil.SeedUser(t, q, tenant.ID, "contract@test.com", "pass")
	testutil.SeedTM(t, q, tenant.ID, "Test TM")

	rec := testutil.DoRequest(t, router, "GET", "/api/tms", nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var raw map[string][]map[string]json.RawMessage
	testutil.DecodeJSON(t, rec, &raw)

	if len(raw["data"]) == 0 {
		t.Fatal("expected at least 1 TM")
	}

	// TS: interface TMCollection { id, name, created_at, updated_at }
	requiredKeys := []string{"id", "name", "created_at", "updated_at"}
	assertKeysPresent(t, "TMCollection", raw["data"][0], requiredKeys)
}

// TestContractTemplateListResponse validates GET /api/templates matches TS Template interface.
func TestContractTemplateListResponse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ContractCo")
	user := testutil.SeedUser(t, q, tenant.ID, "contract@test.com", "pass")
	testutil.SeedTemplate(t, q, tenant.ID, "Test Template")

	rec := testutil.DoRequest(t, router, "GET", "/api/templates", nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// The list is cursor-paginated, so the envelope carries `cursor` and
	// `has_more` beside `data` — only `data` is the contract under test here.
	var raw struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &raw)

	if len(raw.Data) == 0 {
		t.Fatal("expected at least 1 template")
	}

	// TS: interface Template { id, name, created_at, updated_at, tenant_id, settings_profile_id }.
	// mt_on_upload + fuzzy_threshold come from settings_profile via
	// GET /api/templates/:id (templateResponse), NOT the list endpoint — list
	// returns the raw db.Template rows for cheapness.
	requiredKeys := []string{"id", "name", "created_at", "updated_at", "tenant_id", "settings_profile_id"}
	assertKeysPresent(t, "Template", raw.Data[0], requiredKeys)
}

// TestContractOrgAnalysisBands validates the analysis_bands of GET
// /api/org/settings against the TS AnalysisBandsSetup, and that no live
// analysis or weights route is registered.
func TestContractOrgAnalysisBands(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ContractCo")
	user := testutil.SeedUser(t, q, tenant.ID, "contract@test.com", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Test", "en", []string{"es"})
	file := testutil.SeedFile(t, q, project.ID, "j.txt", db.FileFormatJsonI18n)
	job := testutil.SeedJob(t, q, file.ID, "es")

	rec := testutil.DoRequest(t, router, "GET", "/api/org/settings", nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var raw map[string]json.RawMessage
	testutil.DecodeJSON(t, rec, &raw)
	var bands map[string]json.RawMessage
	if err := json.Unmarshal(raw["analysis_bands"], &bands); err != nil {
		t.Fatalf("analysis_bands: %v", err)
	}
	// TS: interface Setup { repetitions, tm_101, tm_100, fuzzy, new, qe }
	assertRawKeysPresent(t, "AnalysisBandsSetup", bands, []string{"repetitions", "tm_101", "tm_100", "fuzzy", "new", "qe"})

	for _, path := range []string{
		"/api/analytics/weights",
		fmt.Sprintf("/api/projects/%d/analysis", project.ID),
		fmt.Sprintf("/api/projects/%d/analysis/v2", project.ID),
		fmt.Sprintf("/api/projects/%d/analysis.csv", project.ID),
		fmt.Sprintf("/api/jobs/%d/analysis", job.ID),
	} {
		rec := testutil.DoRequest(t, router, "GET", path, nil, user.ID, tenant.ID)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d, want the route gone", path, rec.Code)
		}
	}
}

// TestContractProductivityResponse validates GET /api/projects/:id/productivity
// returns the ProductivityEntry shape.
func TestContractProductivityResponse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ContractCo")
	user := testutil.SeedUser(t, q, tenant.ID, "contract@test.com", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Test", "en", []string{"es"})
	file := testutil.SeedFile(t, q, project.ID, "p.txt", db.FileFormatJsonI18n)
	seg := testutil.SeedSegment(t, q, file.ID, "Productivity test.", 1)
	tr := testutil.SeedTranslation(t, q, seg.ID, "es", db.TranslationStatusNeedsReview)
	// Productivity counts only translations with an editor and editing time.
	if _, err := pool.Exec(testutil.Ctx(),
		`UPDATE translations SET edited_by = $1, editing_time_ms = 5000, edit_distance = 3 WHERE id = $2`,
		user.ID, tr.ID); err != nil {
		t.Fatalf("mark translation edited: %v", err)
	}

	rec := testutil.DoRequest(t, router, "GET",
		fmt.Sprintf("/api/projects/%d/productivity", project.ID),
		nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var raw struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &raw)
	if len(raw.Data) != 1 {
		t.Fatalf("expected 1 productivity entry, got %d", len(raw.Data))
	}

	assertKeysPresent(t, "ProductivityEntry", raw.Data[0], []string{
		"user_id", "user_name", "target_language", "segments_edited", "words_edited",
		"total_editing_time_ms", "words_per_hour", "avg_edit_distance",
	})
}

// --- Helpers ---

func assertKeysPresent(t *testing.T, typeName string, obj map[string]json.RawMessage, keys []string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := obj[key]; !ok {
			t.Errorf("%s: missing JSON key %q (Go struct field not serialized or renamed?)", typeName, key)
		}
	}
}

func assertRawKeysPresent(t *testing.T, typeName string, obj map[string]json.RawMessage, keys []string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := obj[key]; !ok {
			t.Errorf("%s: missing JSON key %q (Go struct field not serialized or renamed?)", typeName, key)
		}
	}
}
