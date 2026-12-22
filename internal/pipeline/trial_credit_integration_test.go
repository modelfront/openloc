package pipeline_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

// creditEnv is an organization on the trial AI credit, with the AI translation
// setup and a project, on a model that answers each request with reply's JSON
// after the segment's id.
type creditEnv struct {
	pool    *pgxpool.Pool
	q       db.Querier
	svc     *pipeline.Service
	credit  *trialcredit.Service
	vendor  *testutil.FakeEngines
	tenant  db.Tenant
	project db.Project
	engines map[string]int64 // by purpose
	sent    int
}

func newCreditEnv(t *testing.T, reply string) *creditEnv {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	e := &creditEnv{pool: pool, q: q, vendor: &testutil.FakeEngines{}, engines: map[string]int64{}}
	e.tenant = testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, e.tenant.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, e.tenant.ID, 1000)
	idRe := regexp.MustCompile(`\\"id\\":\s*(\\"?\d+\\"?)`)
	e.credit = testutil.FakeBedrock(t, q, func(body string) string {
		e.sent++
		m := idRe.FindStringSubmatch(body)
		if m == nil {
			t.Errorf("no segment id in the request: %s", body)
			return ""
		}
		return `{"results":[{"id":` + strings.ReplaceAll(m[1], `\"`, `"`) + `,` + reply + `}]}`
	})
	if _, err := e.credit.SetOn(ctx, e.tenant.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	catalog := testutil.TestAICatalogWith(pool, e.vendor)
	e.svc = pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{})
	if _, err := e.svc.ConfigureAI(testutil.TestAISecretsKey, e.vendor, catalog, nil, e.credit); err != nil {
		t.Fatal(err)
	}
	if _, err := aisetup.NewService(q, pool, catalog, e.credit).Ensure(ctx, e.tenant.ID); err != nil {
		t.Fatal(err)
	}
	list, err := q.ListAIEngines(ctx, e.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range list {
		e.engines[en.Purpose] = en.ID
	}
	e.project = testutil.SeedProject(t, q, e.tenant.ID, "First", "en", []string{"fr"})
	return e
}

// segment adds a file with one segment and text as its translation.
func (e *creditEnv) segment(t *testing.T, name, text string) (db.File, db.Translation) {
	t.Helper()
	file := testutil.SeedFile(t, e.q, e.project.ID, name, db.FileFormatTxt)
	tr := testutil.SeedTranslation(t, e.q, testutil.SeedSegment(t, e.q, file.ID, "Hello world", 0).ID, "fr", db.TranslationStatusNeedsReview)
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET active_text = NULLIF($2, ''), origin = 'mt' WHERE id = $1`, tr.ID, text); err != nil {
		t.Fatal(err)
	}
	return file, tr
}

// row is a translation's text and the AI step's outcome on it.
func (e *creditEnv) row(t *testing.T, id int64) (text, outcome string) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(active_text, ''), COALESCE(predict_outcome::text, '') FROM translations WHERE id = $1`, id).Scan(&text, &outcome); err != nil {
		t.Fatal(err)
	}
	return text, outcome
}

// ranOnTheCredit: one request went to the credit's model and its cost was
// counted, none to an integration.
func (e *creditEnv) ranOnTheCredit(t *testing.T) {
	t.Helper()
	if n := len(e.vendor.Calls()); n != 0 || e.sent != 1 {
		t.Errorf("%d calls to an integration and %d to the credit's model, want 0 and 1", n, e.sent)
	}
	st, err := e.credit.Status(context.Background(), e.tenant.ID)
	if err != nil || st.Translation.SpentCents != 1 {
		t.Errorf("spent = %d cents (%v), want 1: 0.45 rounded up", st.Translation.SpentCents, err)
	}
}

const creditUsedUp = "The trial AI credit for translation is used up. An owner or admin can add your own AI key"

// An organization on the trial AI credit translates with the setup's engine
// and no key: the request goes to the credit's model, its cost is counted,
// and a credit that is used up stops the run before anything is sent, with a
// sentence that says what to do.
func TestIntegrationTrialCreditTranslates(t *testing.T) {
	e := newCreditEnv(t, `"target":"Bonjour le monde"`)
	ctx := context.Background()
	mtEngine := e.engines[aiengine.PurposeMT]
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &mtEngine)
	translate := func(name string) (string, error) {
		file, tr := e.segment(t, name, "")
		_, err := e.svc.TranslateFile(ctx, e.tenant.ID, file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
		text, _ := e.row(t, tr.ID)
		return text, err
	}
	if got, err := translate("one.txt"); err != nil || got != "Bonjour le monde" {
		t.Fatalf("translation = %q, %v", got, err)
	}
	e.ranOnTheCredit(t)

	e.credit.Count(ctx, e.tenant.ID, trialcredit.Translation, 4_000_000, 0)
	got, err := translate("two.txt")
	if err == nil || !strings.Contains(err.Error(), creditUsedUp) {
		t.Errorf("used up: error = %v", err)
	}
	if got != "" || e.sent != 1 {
		t.Errorf("used up: translation = %q, %d requests sent in all", got, e.sent)
	}
}

// The Hybrid step runs on the credit too: the setup's review engine checks the
// translation and its postedit replaces it. A credit that is used up fails
// the step and leaves the text alone.
func TestIntegrationTrialCreditRunsTheHybridStep(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	e := newCreditEnv(t, `"approved":false,"score":40,"postedit":"Bonjour le monde","postedit_approved":true`)
	ctx := context.Background()
	router := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, e.engines[aiengine.PurposeQEAPE])
	review := func(name string) (text, outcome string, err error) {
		file, tr := e.segment(t, name, "Bonjour monde")
		job := testutil.SeedJob(t, e.q, file.ID, "fr")
		testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, router)
		_, err = e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
		text, outcome = e.row(t, tr.ID)
		return text, outcome, err
	}
	if text, outcome, err := review("one.txt"); err != nil || text != "Bonjour le monde" || outcome != "ape_approved" {
		t.Fatalf("reviewed = %q, outcome %q, %v", text, outcome, err)
	}
	e.ranOnTheCredit(t)

	e.credit.Count(ctx, e.tenant.ID, trialcredit.Translation, 4_000_000, 0)
	text, outcome, err := review("two.txt")
	if err == nil || !strings.Contains(err.Error(), creditUsedUp) {
		t.Errorf("used up: error = %v", err)
	}
	if text != "Bonjour monde" || outcome != "" || e.sent != 1 {
		t.Errorf("used up: text %q, outcome %q, %d requests sent in all", text, outcome, e.sent)
	}
}
