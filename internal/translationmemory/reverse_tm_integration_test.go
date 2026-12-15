package translationmemory_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An English→Italian TM on an Italian→English project serves it in reverse:
// the panel matches the segment against the entries' Italian side and
// offers the English side, marked reversed, docked by the reversed TM
// penalty and never exact. A TM in neither direction stays out.
func TestIntegrationTMMatches_ReversedTM(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithTMSearch(pool, nil, apptest.SetupTMSearch(t, pool))

	tenant := testutil.SeedTenant(t, q, "Reverse-Panel")
	user := testutil.SeedUser(t, q, tenant.ID, "u@reverse.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "P", "it", []string{"en"})
	file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "en")
	enIT := testutil.SeedTMWithLangs(t, q, tenant.ID, "English to Italian", "en", []string{"it-it"})
	deFR := testutil.SeedTMWithLangs(t, q, tenant.ID, "German to French", "de", []string{"fr"})
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, enIT.ID, "read_write", 0)
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, deFR.ID, "read", 1)
	testutil.SeedTMEntry(t, q, enIT.ID, "en", "it-it", "Reset your password.", "Reimposta la password.")
	testutil.SeedTMEntry(t, q, enIT.ID, "en", "it-it",
		"Open the settings page now and check the account.", "Apri adesso la pagina delle impostazioni e controlla l'account.")
	testutil.SeedTMEntry(t, q, deFR.ID, "de", "fr", "Reimposta la password.", "not this one")

	type penalty struct {
		Kind            string `json:"kind"`
		Percent         int    `json:"percent"`
		TMLanguage      string `json:"tm_language"`
		ProjectLanguage string `json:"project_language"`
	}
	type match struct {
		SourceText string    `json:"source_text"`
		TargetText string    `json:"target_text"`
		Percent    int       `json:"percent"`
		Exact      bool      `json:"exact"`
		Reversed   bool      `json:"reversed"`
		TMName     string    `json:"tm_name"`
		Penalties  []penalty `json:"penalties"`
	}
	lookup := func(text string) []match {
		t.Helper()
		path := fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=%s", job.ID, url.QueryEscape(text))
		rec := testutil.DoRequest(t, router, "GET", path, nil, user.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Matches []match `json:"matches"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Matches
	}

	got := lookup("Reimposta la password.")
	want := []match{{
		SourceText: "Reimposta la password.", TargetText: "Reset your password.", Percent: 94, Reversed: true,
		TMName: "English to Italian",
		Penalties: []penalty{
			{Kind: "source_variant", Percent: 1, TMLanguage: "it-it", ProjectLanguage: "it"},
			{Kind: "reversed", Percent: 5},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("exact reversed lookup = %+v, want %+v", got, want)
	}

	fuzzy := lookup("Apri adesso la pagina delle impostazioni e verifica l'account.")
	if len(fuzzy) != 1 || fuzzy[0].TargetText != "Open the settings page now and check the account." || !fuzzy[0].Reversed || fuzzy[0].Exact {
		t.Fatalf("fuzzy reversed lookup = %+v, want the English side of the near entry, reversed, not exact", fuzzy)
	}
}

// The TM gate marks a TM reversed only when it serves the pair the other
// way round, and never offers it for writing: a forward TM keeps both.
func TestIntegrationLookupSettingsTMs_ReversedIsReadOnly(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "Reverse-Gate")
	project := testutil.SeedProject(t, q, tenant.ID, "P", "it", []string{"en"})
	enIT := testutil.SeedTMWithLangs(t, q, tenant.ID, "English to Italian", "en", []string{"it"})
	itEN := testutil.SeedTMWithLangs(t, q, tenant.ID, "Italian to English", "it-it", []string{"en-us"})
	any := testutil.SeedTM(t, q, tenant.ID, "No declared languages")
	for i, tm := range []db.TmCollection{enIT, itEN, any} {
		testutil.SeedTMAssignment(t, q, project.SettingsProfileID, tm.ID, "read_write", int32(i))
	}

	read, err := q.LookupSettingsTMs(ctx, db.LookupSettingsTMsParams{SettingsProfileID: project.SettingsProfileID, SourceLanguage: "it", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	gotRead := map[int64]bool{}
	for _, r := range read {
		gotRead[r.TmID] = r.Reversed
	}
	if want := map[int64]bool{enIT.ID: true, itEN.ID: false, any.ID: false}; !reflect.DeepEqual(gotRead, want) {
		t.Errorf("read TMs (id → reversed) = %v, want %v", gotRead, want)
	}

	write, err := q.LookupSettingsWriteTMs(ctx, db.LookupSettingsWriteTMsParams{SettingsProfileID: project.SettingsProfileID, SourceLanguage: "it", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{itEN.ID, any.ID}; !reflect.DeepEqual(write, want) {
		t.Errorf("write TMs = %v, want %v (never the reversed one)", write, want)
	}
}

// Concordance finds entries of a TM in the reverse pair too, shown in the
// searched direction and marked reversed.
func TestIntegrationConcordance_ReversedTM(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "Reverse-Concordance")
	user := testutil.SeedUser(t, q, tenant.ID, "u@concordance.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "P", "it", []string{"en"})
	enIT := testutil.SeedTMWithLangs(t, q, tenant.ID, "English to Italian", "en", []string{"it"})
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, enIT.ID, "read", 0)
	testutil.SeedTMEntry(t, q, enIT.ID, "en", "it", "Reset your password.", "Reimposta la password.")

	path := fmt.Sprintf("/api/tms/concordance?project_id=%d&source_language=it&target_language=en&q=%s", project.ID, url.QueryEscape("password"))
	rec := testutil.DoRequest(t, router, "GET", path, nil, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		TMMatches []struct {
			SourceText     string `json:"source_text"`
			TargetText     string `json:"target_text"`
			SourceLanguage string `json:"source_language"`
			TargetLanguage string `json:"target_language"`
			Reversed       bool   `json:"reversed"`
		} `json:"tm_matches"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	m := resp.TMMatches
	if len(m) != 1 || m[0].SourceText != "Reimposta la password." || m[0].TargetText != "Reset your password." ||
		m[0].SourceLanguage != "it" || m[0].TargetLanguage != "en" || !m[0].Reversed {
		t.Errorf("concordance = %+v, want the entry in the it→en direction, reversed", m)
	}
}
