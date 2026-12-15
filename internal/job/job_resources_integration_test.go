package job_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type jobResources struct {
	TM        bool `json:"tm"`
	TermBase  bool `json:"term_base"`
	MT        bool `json:"mt"`
	QAProfile bool `json:"qa_profile"`
}

func getJobResources(t *testing.T, router http.Handler, jobID, userID, tenantID int64, role string) *jobResources {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/jobs/%d", jobID), nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Resources *jobResources `json:"resources"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.Resources == nil {
		t.Fatalf("job %d: resources missing from the job detail", jobID)
	}
	return resp.Data.Resources
}

// The job detail says which resources the project sets up for the job's
// language pair, so the editor's Resources panel can tell "the project has no
// TM" apart from "no match for this segment". A linguist reads it too: they
// cannot open the project settings.
func TestIntegrationJobDetailResources(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "ResourcesCorp")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "linguist@test.com", "pass", "linguist")
	project := testutil.SeedProject(t, q, tenant.ID, "Resources", "en", []string{"de", "fr"})
	file := testutil.SeedFile(t, q, project.ID, "f.txt", db.FileFormatTxt)
	de := testutil.SeedJob(t, q, file.ID, "de")
	fr := testutil.SeedJob(t, q, file.ID, "fr")
	testutil.SeedJobStep(t, q, project.SettingsProfileID, de.ID, &linguist.ID)

	if got := getJobResources(t, router, de.ID, linguist.ID, tenant.ID, "linguist"); *got != (jobResources{}) {
		t.Fatalf("nothing set up: got %+v, want every flag false", *got)
	}

	// Resources set up for French only: the German job still has none.
	tm := testutil.SeedTMWithLangs(t, q, tenant.ID, "FR TM", "en", []string{"fr"})
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, tm.ID, "read", 1)
	tb := testutil.SeedTermBase(t, q, tenant.ID, "Glossary", "en", "fr")
	if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: project.SettingsProfileID, TermBaseID: tb.ID,
		SourceLanguage: "en", TargetLanguage: "fr", Mode: "read", Priority: 1,
	}); err != nil {
		t.Fatalf("assign term base: %v", err)
	}
	engine := testutil.SeedMTEngine(t, q, tenant.ID, "DeepL", "deepl")
	routerID := testutil.SeedMTRouter(t, q, tenant.ID, "FR only", nil, nil)
	testutil.SeedMTRouterRule(t, q, routerID, "fr", &engine.ID, nil)
	testutil.SetProfileMTRouter(t, q, project.SettingsProfileID, &routerID)
	qaProfile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{TenantID: tenant.ID, Name: "Default QA"})
	if err != nil {
		t.Fatalf("create QA profile: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE settings_profiles SET qa_profile_id = $1 WHERE id = $2`, qaProfile.ID, project.SettingsProfileID); err != nil {
		t.Fatalf("set QA profile: %v", err)
	}

	if got := getJobResources(t, router, de.ID, linguist.ID, tenant.ID, "linguist"); *got != (jobResources{QAProfile: true}) {
		t.Errorf("German job with French-only resources: got %+v, want only qa_profile", *got)
	}

	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	if got := getJobResources(t, router, fr.ID, owner.ID, tenant.ID, "owner"); *got != (jobResources{TM: true, TermBase: true, MT: true, QAProfile: true}) {
		t.Errorf("French job: got %+v, want every flag true", *got)
	}
}
