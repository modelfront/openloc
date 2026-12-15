package qa_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/segmentprompt"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// PromptFindings is what an AI prompt's qa context runs: the job's
// rules on the texts it is given, nothing saved, ignored findings left out,
// and only for a job of the caller's tenant.
func TestIntegration_PromptFindings(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	user, tenant := testutil.RegisterUser(t, q, "qaprompt")
	_, otherTenant := testutil.RegisterUser(t, q, "qaprompt-other")

	rec := testutil.DoRequest(t, router, "POST", "/api/projects", map[string]any{
		"name": "QA Prompt", "source_language": "en", "target_languages": []string{"es"},
		"workflow_id": testutil.LibraryWorkflow(t, q, tenant),
	}, user, tenant)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var idResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &idResp)
	projectID := idResp.Data.ID
	rec = testutil.DoRequest(t, router, "POST", "/api/qa-profiles",
		map[string]string{"name": "QA Prompt profile"}, user, tenant)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	testutil.DecodeJSON(t, rec, &idResp)
	profileID := idResp.Data.ID
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", profileID),
		map[string]any{"check_type": "number_consistency", "enabled": true, "severity": "error"}, user, tenant), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "PATCH", fmt.Sprintf("/api/projects/%d/settings", projectID),
		map[string]any{"qa_profile_id": profileID}, user, tenant), http.StatusOK)

	file := testutil.SeedFile(t, q, projectID, "prompt.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "es")
	seg := testutil.SeedSegment(t, q, file.ID, "There are 42 items", 1)
	tr := testutil.SeedTranslation(t, q, seg.ID, "es", db.TranslationStatusNeedsReview)
	seg2 := testutil.SeedSegment(t, q, file.ID, "Call 911", 2)
	tr2 := testutil.SeedTranslation(t, q, seg2.ID, "es", db.TranslationStatusNeedsReview)

	svc := qa.NewService(q)
	check, err := svc.PromptFindings(ctx, job.ID, tenant)
	if err != nil {
		t.Fatal(err)
	}
	segs := []segmentprompt.QASegment{
		{TranslationID: tr.ID, Source: "There are 42 items", Target: "Hay cosas"},
		{TranslationID: tr2.ID, Source: "Call 911", Target: "Llama al 911"},
	}
	found, err := check(ctx, segs)
	if err != nil {
		t.Fatal(err)
	}
	got := found[tr.ID]
	if len(got) != 1 || got[0].Check != "number_consistency" || got[0].Severity != "error" || got[0].Message == "" {
		t.Fatalf("findings for the dropped number = %+v, want one number_consistency error", got)
	}
	if len(found[tr2.ID]) != 0 {
		t.Errorf("the clean row got findings: %+v", found[tr2.ID])
	}

	var stored int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM qa_results WHERE translation_id = ANY($1)",
		[]int64{tr.ID, tr2.ID}).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Errorf("%d findings saved, want none: the prompt check must not write", stored)
	}

	// A finding a linguist ignored is not sent.
	if _, err := pool.Exec(ctx, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
		VALUES ($1, $2, $3, $4, true)`, tr.ID, got[0].Check, got[0].Severity, got[0].Message); err != nil {
		t.Fatal(err)
	}
	found, err = check(ctx, segs)
	if err != nil {
		t.Fatal(err)
	}
	if len(found[tr.ID]) != 0 {
		t.Errorf("an ignored finding was sent: %+v", found[tr.ID])
	}

	if _, err := svc.PromptFindings(ctx, job.ID, otherTenant); err == nil {
		t.Error("another tenant's job must not be checked")
	}

	// The glossary reaches every call, including calls made at once, as an AI
	// step's batches make them.
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", profileID),
		map[string]any{"check_type": "terminology", "enabled": true, "severity": "warning"}, user, tenant), http.StatusOK)
	tb := testutil.SeedTermBase(t, q, tenant, "QA Prompt terms", "en", "es")
	var conceptID int64
	if err := pool.QueryRow(ctx, `INSERT INTO term_concept (term_base_id) VALUES ($1) RETURNING id`, tb.ID).Scan(&conceptID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO term (concept_id, language, text) VALUES ($1, 'en', 'Call'), ($1, 'es', 'Llamada')`, conceptID); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "PUT", fmt.Sprintf("/api/projects/%d/terminology", projectID), map[string]any{
		"assignments": []map[string]any{
			{"term_base_id": tb.ID, "source_language": "en", "target_language": "es", "mode": "read", "priority": 0},
		},
	}, user, tenant), http.StatusOK)
	shared, err := svc.PromptFindings(ctx, job.ID, tenant)
	if err != nil {
		t.Fatal(err)
	}
	fresh := []segmentprompt.QASegment{{TranslationID: tr2.ID, Source: "Call 911", Target: "Llama"}}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	results := make([]map[int64][]segmentprompt.QAFinding, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = shared(ctx, fresh)
		}()
	}
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("concurrent call %d: %v", i, errs[i])
		}
		checks := map[string]bool{}
		for _, f := range results[i][tr2.ID] {
			checks[f.Check] = true
		}
		if len(checks) != 2 || !checks["number_consistency"] || !checks["terminology"] {
			t.Errorf("concurrent call %d: findings %+v, want the dropped 911 and the missing glossary term", i, results[i][tr2.ID])
		}
	}
}
