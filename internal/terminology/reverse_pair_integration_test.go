package terminology_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// reverseFixture: an English-source term base whose Italian terms are stored
// as it-IT, used by an it→en project through an (it, en) assignment row, the
// way the settings page saves a base it offers for the reverse direction.
type reverseFixture struct {
	pool    *pgxpool.Pool
	q       db.Querier
	router  http.Handler
	tenant  int64
	pm      db.User
	project db.Project
	job     db.Job
	base    db.TermBasis
	concept int64
}

func newReverseFixture(t *testing.T) (*reverseFixture, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	ctx := context.Background()
	f := &reverseFixture{pool: pool, q: q, router: apptest.NewTestRouter(pool)}
	f.tenant = testutil.SeedTenant(t, q, "TermCorp").ID
	f.pm = testutil.SeedUserWithRole(t, q, f.tenant, "pm@test.com", "pass", "project_manager")

	f.base = testutil.SeedTermBase(t, q, f.tenant, "English glossary", "en", "")
	seeded, err := terminology.NewService(q, pool).QuickAddTerm(ctx, f.base, terminology.QuickAddInput{
		SourceTerm: "password", TargetTerm: "parola d'ordine", TargetLanguage: "it-IT",
	}, f.pm.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.concept = seeded.ConceptID
	if f.base, err = q.GetTermBase(ctx, db.GetTermBaseParams{ID: f.base.ID, TenantID: f.tenant}); err != nil {
		t.Fatal(err)
	}

	f.project = testutil.SeedProject(t, q, f.tenant, "Reverse", "it", []string{"en"})
	file := testutil.SeedFile(t, q, f.project.ID, "doc.txt", db.FileFormatTxt)
	testutil.SeedSegment(t, q, file.ID, "Reimposta la parola d'ordine", 0)
	f.job = testutil.SeedJob(t, q, file.ID, "en")
	if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TermBaseID: f.base.ID,
		SourceLanguage: "it", TargetLanguage: "en", Mode: "read_write", Priority: 0,
	}); err != nil {
		t.Fatal(err)
	}
	return f, cleanup
}

func (f *reverseFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, f.pm.ID, f.tenant, "project_manager")
}

// conceptTerms is every live term of a concept as language → text.
func (f *reverseFixture) conceptTerms(t *testing.T, conceptID int64) map[string][]string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT language, text FROM term WHERE concept_id = $1 AND deleted_at IS NULL ORDER BY id`, conceptID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var lang, text string
		if err := rows.Scan(&lang, &text); err != nil {
			t.Fatal(err)
		}
		out[lang] = append(out[lang], text)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIntegrationReverseTermBaseLookup(t *testing.T) {
	f, cleanup := newReverseFixture(t)
	defer cleanup()

	// The editor's terminology panel.
	path := fmt.Sprintf("/api/terminology/lookup?project_id=%d&source_language=it&target_language=en&source_text=%s",
		f.project.ID, url.QueryEscape("Reimposta la parola d'ordine"))
	rec := f.do(t, http.MethodGet, path, nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data []struct {
			SourceTerm string `json:"source_term"`
			TargetTerm string `json:"target_term"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if len(resp.Data) != 1 || resp.Data[0].SourceTerm != "parola d'ordine" || resp.Data[0].TargetTerm != "password" {
		t.Fatalf("panel lookup = %+v, want the Italian term as source and the English one as target", resp.Data)
	}

	// The substring lookup terminology QA runs.
	qa, err := f.q.LookupSettingsTerms(context.Background(), db.LookupSettingsTermsParams{
		SettingsProfileID: f.project.SettingsProfileID, SourceLanguage: "it", TargetLanguage: "en",
		SourceText: "Reimposta la parola d'ordine",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(qa) != 1 || qa[0].SourceTerm != "parola d'ordine" || qa[0].TargetTerm != "password" {
		t.Fatalf("QA lookup = %+v, want parola d'ordine → password", qa)
	}
}

func TestIntegrationReverseTermBaseQuickAdd(t *testing.T) {
	f, cleanup := newReverseFixture(t)
	defer cleanup()

	rec := f.do(t, http.MethodGet, fmt.Sprintf("/api/jobs/%d/term-bases", f.job.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var bases struct {
		Data terminology.JobTermBases `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &bases)
	if b := bases.Data.TermBases; len(b) != 1 || b[0].ID != f.base.ID {
		t.Fatalf("job term bases = %+v, want the reversed base", bases.Data)
	}

	add := func(src, tgt string) terminology.QuickAddResult {
		t.Helper()
		rec := f.do(t, http.MethodPost, fmt.Sprintf("/api/jobs/%d/terms", f.job.ID), map[string]any{
			"term_base_id": f.base.ID, "source_term": src, "target_term": tgt, "status": "approved",
		})
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var got quickAddResp
		testutil.DecodeJSON(t, rec, &got)
		return got.Data
	}

	// A synonym for a known Italian term joins that concept: the base stores
	// Italian as it-IT, the job's source is plain it.
	joined := add("parola d'ordine", "passcode")
	if joined.CreatedConcept || joined.ConceptID != f.concept {
		t.Fatalf("result = %+v, want the existing concept %d", joined, f.concept)
	}
	want := map[string][]string{"en": {"password", "passcode"}, "it-it": {"parola d'ordine"}}
	if got := f.conceptTerms(t, f.concept); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("concept terms = %v, want %v", got, want)
	}

	// A new Italian term starts a concept holding both languages.
	created := add("chiave", "key")
	if !created.CreatedConcept {
		t.Fatalf("result = %+v, want a new concept", created)
	}
	want = map[string][]string{"en": {"key"}, "it-it": {"chiave"}}
	if got := f.conceptTerms(t, created.ConceptID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("new concept terms = %v, want %v", got, want)
	}
	base, err := f.q.GetTermBase(context.Background(), db.GetTermBaseParams{ID: f.base.ID, TenantID: f.tenant})
	if err != nil {
		t.Fatal(err)
	}
	if base.SourceLanguage != "en" || fmt.Sprint(base.TargetLanguages) != "[it-it]" {
		t.Errorf("base languages = %s → %v, want en → [it-it] unchanged", base.SourceLanguage, base.TargetLanguages)
	}
}

// TestIntegrationReverseQuickAddUsesTheBaseCodes: on a base used the other way
// round, both terms go under the code the base already uses for their
// language, so they join the concepts that hold them and add no variant code
// to the base. A language the base lacks is stored as the job names it.
func TestIntegrationReverseQuickAddUsesTheBaseCodes(t *testing.T) {
	f, cleanup := newReverseFixture(t)
	defer cleanup()
	ctx := context.Background()
	svc := terminology.NewService(f.q, f.pool)
	base := func(name, src string, seed ...terminology.QuickAddInput) (db.TermBasis, []int64) {
		t.Helper()
		b := testutil.SeedTermBase(t, f.q, f.tenant, name, src, "")
		var concepts []int64
		for _, in := range seed {
			res, err := svc.QuickAddTerm(ctx, b, in, f.pm.ID)
			if err != nil {
				t.Fatal(err)
			}
			concepts = append(concepts, res.ConceptID)
		}
		b, err := f.q.GetTermBase(ctx, db.GetTermBaseParams{ID: b.ID, TenantID: f.tenant})
		if err != nil {
			t.Fatal(err)
		}
		return b, concepts
	}
	add := func(b db.TermBasis, srcLang, tgtLang, src, tgt string) terminology.QuickAddResult {
		t.Helper()
		res, err := svc.QuickAddTerm(ctx, b, terminology.QuickAddInput{
			SourceTerm: src, TargetTerm: tgt, SourceLanguage: srcLang, TargetLanguage: tgtLang,
		}, f.pm.ID)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	targets := func(id int64) string {
		t.Helper()
		b, err := f.q.GetTermBase(ctx, db.GetTermBaseParams{ID: id, TenantID: f.tenant})
		if err != nil {
			t.Fatal(err)
		}
		return b.SourceLanguage + " → " + fmt.Sprint(b.TargetLanguages)
	}

	t.Run("exact variant before another of the same language", func(t *testing.T) {
		b, c := base("Portuguese", "en",
			terminology.QuickAddInput{SourceTerm: "password", TargetTerm: "senha", TargetLanguage: "pt-BR"},
			terminology.QuickAddInput{SourceTerm: "key", TargetTerm: "chave", TargetLanguage: "pt-PT"})
		res := add(b, "pt-PT", "en", "chave", "passkey")
		if res.CreatedConcept || res.ConceptID != c[1] {
			t.Fatalf("result = %+v, want the pt-pt concept %d", res, c[1])
		}
		if got := targets(b.ID); got != "en → [pt-br pt-pt]" {
			t.Errorf("base languages = %s, want en → [pt-br pt-pt]", got)
		}
	})

	t.Run("target in the base's source language takes the base's code", func(t *testing.T) {
		b, c := base("US English", "en-us",
			terminology.QuickAddInput{SourceTerm: "password", TargetTerm: "parola d'ordine", TargetLanguage: "it"})
		res := add(b, "it", "en", "parola d'ordine", "passcode")
		want := map[string][]string{"en-us": {"password", "passcode"}, "it": {"parola d'ordine"}}
		if res.ConceptID != c[0] || fmt.Sprint(f.conceptTerms(t, c[0])) != fmt.Sprint(want) {
			t.Fatalf("concept %d terms = %v, want %v in concept %d", res.ConceptID, f.conceptTerms(t, res.ConceptID), want, c[0])
		}
		if got := targets(b.ID); got != "en-us → [it]" {
			t.Errorf("base languages = %s, want en-us → [it]", got)
		}
		// The base's own direction finds the English term the reverse add made.
		again := add(b, "en-us", "de", "passcode", "Kennwort")
		if again.CreatedConcept || again.ConceptID != c[0] {
			t.Errorf("forward add = %+v, want the concept %d", again, c[0])
		}
	})

	t.Run("exact code before the base's source variant", func(t *testing.T) {
		b, c := base("English variants", "en-us",
			terminology.QuickAddInput{SourceTerm: "colour", TargetTerm: "colore", TargetLanguage: "it"},
			terminology.QuickAddInput{SourceTerm: "lift", TargetTerm: "lift", TargetLanguage: "en-gb"})
		res := add(b, "it", "en-gb", "colore", "colour")
		want := map[string][]string{"en-gb": {"colour"}, "en-us": {"colour"}, "it": {"colore"}}
		if res.ConceptID != c[0] || fmt.Sprint(f.conceptTerms(t, c[0])) != fmt.Sprint(want) {
			t.Fatalf("concept %d terms = %v, want %v in concept %d", res.ConceptID, f.conceptTerms(t, res.ConceptID), want, c[0])
		}
	})

	t.Run("two variants of one language the base holds once", func(t *testing.T) {
		b, _ := base("German to Portuguese", "de",
			terminology.QuickAddInput{SourceTerm: "Schlüssel", TargetTerm: "chave", TargetLanguage: "pt"})
		res := add(b, "pt-br", "pt-pt", "ônibus", "autocarro")
		want := map[string][]string{"pt": {"ônibus"}, "pt-pt": {"autocarro"}}
		if !res.CreatedConcept || fmt.Sprint(f.conceptTerms(t, res.ConceptID)) != fmt.Sprint(want) {
			t.Fatalf("result = %+v with terms %v, want a new concept with %v", res, f.conceptTerms(t, res.ConceptID), want)
		}
	})

	t.Run("on a collision the code the base holds exactly stays", func(t *testing.T) {
		b, _ := base("German to European Portuguese", "de",
			terminology.QuickAddInput{SourceTerm: "Schlüssel", TargetTerm: "chave", TargetLanguage: "pt-PT"})
		res := add(b, "pt-br", "pt-pt", "ônibus", "autocarro")
		want := map[string][]string{"pt-br": {"ônibus"}, "pt-pt": {"autocarro"}}
		if !res.CreatedConcept || fmt.Sprint(f.conceptTerms(t, res.ConceptID)) != fmt.Sprint(want) {
			t.Fatalf("result = %+v with terms %v, want a new concept with %v", res, f.conceptTerms(t, res.ConceptID), want)
		}
	})

	t.Run("a language the base lacks is stored as the job names it", func(t *testing.T) {
		b, _ := base("German", "de",
			terminology.QuickAddInput{SourceTerm: "Haus", TargetTerm: "house", TargetLanguage: "en"})
		res := add(b, "it", "en", "casa", "house")
		want := map[string][]string{"en": {"house"}, "it": {"casa"}}
		if !res.CreatedConcept || fmt.Sprint(f.conceptTerms(t, res.ConceptID)) != fmt.Sprint(want) {
			t.Fatalf("result = %+v with terms %v, want a new concept with %v", res, f.conceptTerms(t, res.ConceptID), want)
		}
		if got := targets(b.ID); got != "de → [en it]" {
			t.Errorf("base languages = %s, want de → [en it]", got)
		}
	})
}
