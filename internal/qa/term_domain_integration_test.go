package qa_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type domainLookupRow struct {
	ConceptID  int64  `json:"concept_id"`
	Domain     string `json:"domain"`
	TargetTerm string `json:"target_term"`
	Status     string `json:"status"`
	Preferred  bool   `json:"preferred"`
	OffDomain  bool   `json:"off_domain"`
}

// "bank" has a Finance concept (Bank) and a Geography concept (Ufer, with
// Bank forbidden). The project's Domain label says Finance. With Match term
// domain on, the QA run and the editor lookup both leave Geography out; off,
// both keep it.
func TestIntegration_MatchTermDomain_QAAndEditorAgree(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	user, tenant := testutil.RegisterUser(t, db.New(pool), "termdomain")

	rec := testutil.DoRequest(t, router, "POST", "/api/projects", map[string]any{
		"name": "Domain project", "source_language": "en", "target_languages": []string{"de"},
		"workflow_id": testutil.LibraryWorkflow(t, q, tenant),
	}, user, tenant)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var proj struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &proj)
	projectID := proj.Data.ID
	testutil.SeedProjectSystemLabel(t, q, tenant, projectID, "domain", "Finance")
	project, err := q.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}

	base, err := q.CreateTermBase(ctx, db.CreateTermBaseParams{TenantID: tenant, Name: "Banking", SourceLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ci := range []terminology.ConceptInput{
		{Domain: "Finance", Terms: []terminology.ConceptTermInput{
			{Language: "en", Text: "bank", Status: "approved"}, {Language: "de", Text: "Bank", Status: "approved"}}},
		{Domain: "Geography", Terms: []terminology.ConceptTermInput{
			{Language: "en", Text: "bank", Status: "approved"}, {Language: "de", Text: "Ufer", Status: "approved"},
			{Language: "de", Text: "Bank", Status: "forbidden"}}},
	} {
		if _, err := terminology.CreateConcept(ctx, q, base, ci, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: project.SettingsProfileID, TermBaseID: base.ID,
		SourceLanguage: "en", TargetLanguage: "de", Mode: "read", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}

	rec = testutil.DoRequest(t, router, "POST", "/api/qa-profiles", map[string]string{"name": "Domain QA"}, user, tenant)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	testutil.DecodeJSON(t, rec, &proj)
	qaProfileID := proj.Data.ID
	setRules := func(matchDomain bool) {
		t.Helper()
		for _, body := range []map[string]any{
			{"check_type": "terminology", "enabled": true, "severity": "error", "config": map[string]bool{"match_domain": matchDomain}},
			{"check_type": "forbidden_terms", "enabled": true, "severity": "error"},
		} {
			rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", qaProfileID), body, user, tenant)
			testutil.AssertStatus(t, rec, http.StatusOK)
		}
	}
	rec = testutil.DoRequest(t, router, "PATCH", fmt.Sprintf("/api/projects/%d/settings", projectID),
		map[string]any{"qa_profile_id": qaProfileID}, user, tenant)
	testutil.AssertStatus(t, rec, http.StatusOK)

	file := testutil.SeedFile(t, q, projectID, "bank.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, file.ID, "Open the bank", 1)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	target := "Öffnen Sie die Bank"
	if _, err := q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: tr.ID, HumanText: &target}); err != nil {
		t.Fatal(err)
	}

	runQA := func() []string {
		t.Helper()
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/translations/%d/qa", tr.ID), nil, user, tenant)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []qaRow `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		var out []string
		for _, r := range resp.Data {
			out = append(out, r.CheckType)
		}
		return out
	}
	lookupPath := fmt.Sprintf("/api/terminology/lookup?project_id=%d&source_language=en&target_language=de&source_text=%s",
		projectID, url.QueryEscape("Open the bank"))
	lookup := func() []domainLookupRow {
		t.Helper()
		rec := testutil.DoRequest(t, router, "GET", lookupPath, nil, user, tenant)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []domainLookupRow `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data
	}
	summarize := func(rows []domainLookupRow) string {
		var parts []string
		for _, r := range rows {
			flag := ""
			if r.Preferred {
				flag = " preferred"
			}
			if r.OffDomain {
				flag = " off"
			}
			parts = append(parts, r.Domain+":"+r.TargetTerm+"/"+r.Status+flag)
		}
		return strings.Join(parts, ", ")
	}

	t.Run("on: QA and the editor both leave the other domain out", func(t *testing.T) {
		setRules(true)
		if got := runQA(); len(got) != 0 {
			t.Errorf("QA findings = %v, want none", got)
		}
		want := "Finance:Bank/approved preferred, Geography:Ufer/approved off, Geography:Bank/forbidden off"
		if got := summarize(lookup()); got != want {
			t.Errorf("lookup = %s\nwant     %s", got, want)
		}
	})

	t.Run("off: QA and the editor both keep every concept", func(t *testing.T) {
		setRules(false)
		got := strings.Join(runQA(), ",")
		if !strings.Contains(got, "terminology") || !strings.Contains(got, "forbidden_terms") {
			t.Errorf("QA findings = %s, want terminology and forbidden_terms", got)
		}
		// Off, the Finance concept still sorts first by domain.
		want := "Finance:Bank/approved, Geography:Ufer/approved, Geography:Bank/forbidden"
		if got := summarize(lookup()); got != want {
			t.Errorf("lookup = %s\nwant     %s", got, want)
		}
	})

	t.Run("a project with no Domain label: nothing is narrowed", func(t *testing.T) {
		setRules(true)
		if _, err := pool.Exec(ctx, `DELETE FROM project_labels WHERE project_id = $1`, projectID); err != nil {
			t.Fatal(err)
		}
		// No label: nothing matches, so both concepts stay in scope and the
		// Finance one still wants "Bank".
		ufer := "Öffnen Sie das Ufer"
		if _, err := q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: tr.ID, HumanText: &ufer}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(runQA(), ","); !strings.Contains(got, "terminology") {
			t.Errorf("QA findings = %s, want terminology (the Finance concept is still in scope)", got)
		}
		for _, r := range lookup() {
			if r.Preferred || r.OffDomain {
				t.Errorf("row %+v marked with no project domain", r)
			}
		}
	})

	t.Run("another tenant cannot look up the project's terms", func(t *testing.T) {
		userB, tenantB := testutil.RegisterUser(t, db.New(pool), "termdomainb")
		rec := testutil.DoRequest(t, router, "GET", lookupPath, nil, userB, tenantB)
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	})
}
