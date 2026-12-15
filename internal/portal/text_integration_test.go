package portal_test

import (
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/template"
	"openloc/internal/testutil"
	"openloc/internal/wordcount"
)

type textJSON struct {
	SetupID      int64 `json:"setup_id"`
	WordCount    int   `json:"word_count"`
	Translations []struct {
		Language string `json:"language"`
		Status   string `json:"status"`
		Text     string `json:"text"`
		Error    string `json:"error"`
	} `json:"translations"`
}

// A text is translated on the spot: an exact TM match covers its segment,
// the MT engine the rest, the text comes back whole in each language, and
// nothing is stored but a usage row per language — no project, no TM entry.
func TestIntegrationPortalTranslateText(t *testing.T) {
	f := newFixture(t)
	rec := f.translate("Hello.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := errorCode(t, rec); code != "portal_not_set_up" {
		t.Fatalf("before the admin sets it up: code %q, want portal_not_set_up", code)
	}

	f.enable(nil)
	tmpl, err := f.q.GetTemplate(t.Context(), db.GetTemplateParams{ID: f.template, TenantID: f.tenant})
	if err != nil {
		t.Fatal(err)
	}
	tm := testutil.SeedTM(t, f.q, f.tenant, "Portal TM")
	testutil.SeedTMAssignment(t, f.q, tmpl.SettingsProfileID, tm.ID, "read", 1)
	testutil.SeedTMEntry(t, f.q, tm.ID, "en", "fr", "Good morning.", "Bonjour.")
	tmBefore := f.count(`SELECT count(*) FROM translation_memory`)
	projectsBefore := f.count(`SELECT count(*) FROM projects`)

	text := "Good morning. Hello world.\n\nSee you."
	rec = f.translate(text, []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data textJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &body)
	got := map[string]string{}
	for _, tr := range body.Data.Translations {
		if tr.Status != "done" {
			t.Fatalf("%s = %+v, want done", tr.Language, tr)
		}
		got[tr.Language] = tr.Text
	}
	if want := "Bonjour. [FR] Hello world.\n\n[FR] See you."; got["fr"] != want {
		t.Errorf("fr = %q, want %q (TM for the first sentence, MT for the rest, layout kept)", got["fr"], want)
	}
	if want := "[DE] Good morning. [DE] Hello world.\n\n[DE] See you."; got["de"] != want {
		t.Errorf("de = %q, want %q (the TM has no German)", got["de"], want)
	}
	if body.Data.SetupID != f.template || body.Data.WordCount != 6 {
		t.Errorf("setup %d, words %d; want the default setup and 6 words", body.Data.SetupID, body.Data.WordCount)
	}

	if n := f.count(`SELECT count(*) FROM projects`); n != projectsBefore {
		t.Errorf("projects went from %d to %d; a text makes no project", projectsBefore, n)
	}
	if n := f.count(`SELECT count(*) FROM translation_memory`); n != tmBefore {
		t.Errorf("TM rows went from %d to %d; portal MT must never reach a TM", tmBefore, n)
	}
	if n := f.count(`SELECT count(*) FROM portal_text_usage WHERE tenant_id = $1 AND user_id = $2 AND words = 6 AND segments = 3`, f.tenant, f.req); n != 2 {
		t.Errorf("usage rows = %d, want one per language", n)
	}
	// Words are counted as everywhere else in the product: a CJK character is
	// a word, a lone mark is not, and a number is one unless the org says no.
	rec = f.translate("你好世界。 42 - ok", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &body)
	if want := wordcount.CountWords("你好世界。 42 - ok", wordcount.Options{}); body.Data.WordCount != want || want != 6 {
		t.Errorf("words = %d, want %d (4 CJK characters, a number and one word)", body.Data.WordCount, want)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE tenants SET count_numbers_as_words = false WHERE id = $1`, f.tenant); err != nil {
		t.Fatal(err)
	}
	rec = f.translate("你好世界。 42 - ok", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &body)
	if body.Data.WordCount != 5 {
		t.Errorf("words with numbers off = %d, want 5 (4 CJK characters and one word)", body.Data.WordCount)
	}

	// The setup is remembered as the last choice, as for a file.
	if n := f.count(`SELECT count(*) FROM portal_user_prefs WHERE user_id = $1 AND last_template_id = $2`, f.req, f.template); n != 1 {
		t.Error("the setup should be remembered")
	}
}

// A language the setup cannot translate fails on its own with a reason; the
// others come back.
func TestIntegrationPortalTranslateTextLanguageFails(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	// The router sends German to an engine that is then switched off.
	off := testutil.SeedMTEngine(t, f.q, f.tenant, "Off", "mock")
	rec := f.as(f.owner, "owner", "PUT", path("/api/mt-routers/%d", f.router2ID), map[string]any{
		"name": "Portal router", "default": map[string]any{"mt_engine_id": f.mockEngine},
		"rules": []map[string]any{{"target_lang": "de", "mt_engine_id": off.ID}},
	})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if _, err := f.pool.Exec(t.Context(), `UPDATE mt_engines SET enabled = false WHERE id = $1`, off.ID); err != nil {
		t.Fatal(err)
	}

	rec = f.translate("Hello.", []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data textJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &body)
	byLang := map[string]string{}
	for _, tr := range body.Data.Translations {
		byLang[tr.Language] = tr.Status + ":" + tr.Text + tr.Error
	}
	if byLang["fr"] != "done:[FR] Hello." {
		t.Errorf("fr = %q, want done", byLang["fr"])
	}
	if !strings.HasPrefix(byLang["de"], "failed:") || !strings.Contains(byLang["de"], "Try another portal setup") {
		t.Errorf("de = %q, want failed with a reason", byLang["de"])
	}
	if n := f.count(`SELECT count(*) FROM portal_text_usage`); n != 1 {
		t.Errorf("usage rows = %d, want only the language that was translated", n)
	}
}

// foreignSetup publishes a Raw MT setup for the other org, one that would
// qualify for this org's portal if the tenant filter were gone, and returns
// its template.
func (f *fixture) foreignSetup() db.Template {
	f.t.Helper()
	ctx := f.t.Context()
	engine := testutil.SeedMTEngine(f.t, f.q, f.other, "Theirs", "mock").ID
	router, err := f.q.CreateMTRouter(ctx, db.CreateMTRouterParams{TenantID: f.other, Name: "Theirs", DefaultMtEngineID: &engine})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := systemworkflow.EnsurePretranslate(ctx, f.q, f.other); err != nil {
		f.t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, f.q, f.other)
	if err != nil {
		f.t.Fatal(err)
	}
	theirs, _, err := template.Create(ctx, f.q, f.pool, f.other, template.CreateInput{
		Name: "Their Raw MT", Setup: settings.Setup{MTRouterID: &router.ID, WorkflowID: &wf.ID},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
		TenantID: f.other, TemplateID: theirs.ID, Label: "Theirs", IsDefault: true,
	}); err != nil {
		f.t.Fatal(err)
	}
	return theirs
}

// Another organization's published setup is not this organization's: a text
// or a file sent with its id is refused, and nothing is translated or made.
func TestIntegrationPortalForeignSetupRefused(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	theirs := f.foreignSetup()
	projectsBefore := f.count(`SELECT count(*) FROM projects`)

	testutil.AssertStatus(t, f.translate("Hello.", []string{"fr"}, theirs.ID), http.StatusBadRequest)
	testutil.AssertStatus(t, f.upload("Hello.", []string{"fr"}, theirs.ID), http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM portal_text_usage`); n != 0 {
		t.Errorf("usage rows = %d, want none", n)
	}
	if n := f.count(`SELECT count(*) FROM projects`); n != projectsBefore {
		t.Errorf("projects went from %d to %d, want no new project", projectsBefore, n)
	}
}
