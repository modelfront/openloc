package translationmemory_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The scope names the side of the searched direction: a TM in the reverse
// pair stores that side in its other column. Whole word applies to the same
// side.
func TestIntegrationConcordanceScope(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "ScopeCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "scope@test.com", "pass")
	tmpl := testutil.SeedTemplate(t, q, tenant.ID, "Scope Template")

	forward := testutil.SeedTM(t, q, tenant.ID, "English to Spanish")
	for _, e := range [][2]string{
		{"A piece of furniture", "Un mueble"},
		{"Centerpiece", "Una piece"},
		{"Start now", "Que empiece"},
	} {
		testutil.SeedTMEntry(t, q, forward.ID, "en", "es", e[0], e[1])
	}
	testutil.SeedTMAssignment(t, q, tmpl.SettingsProfileID, forward.ID, "read_write", 1)

	reverse := testutil.SeedTMWithLangs(t, q, tenant.ID, "Spanish to English", "es", []string{"en"})
	for _, e := range [][2]string{
		{"Que empiece ya", "Reversed begin"},
		{"Otro mueble", "Reversed piece"},
		{"Otra piece", "Reversed one"},
	} {
		testutil.SeedTMEntry(t, q, reverse.ID, "es", "en", e[0], e[1])
	}
	testutil.SeedTMAssignment(t, q, tmpl.SettingsProfileID, reverse.ID, "read", 2)

	seedAssignedTerms(t, q, tenant.ID, tmpl.SettingsProfileID, [][2]string{
		{"piece", "pieza"}, {"centerpiece", "piece"}, {"start", "empiece"},
	})

	all := []string{"A piece of furniture", "Centerpiece", "Reversed begin", "Reversed one", "Reversed piece", "Start now"}
	allTerms := []string{"centerpiece", "piece", "start"}
	for _, c := range []struct {
		name      string
		opts      map[string]string
		tm, terms []string
	}{
		{"no scope", nil, all, allTerms},
		{"both", map[string]string{"scope": "both"}, all, allTerms},
		{"source", map[string]string{"scope": "source"},
			[]string{"A piece of furniture", "Centerpiece", "Reversed piece"}, []string{"centerpiece", "piece"}},
		{"target", map[string]string{"scope": "target"},
			[]string{"Centerpiece", "Reversed begin", "Reversed one", "Start now"}, []string{"centerpiece", "start"}},
		{"whole word, both", map[string]string{"whole_word": "true"},
			[]string{"A piece of furniture", "Centerpiece", "Reversed one", "Reversed piece"}, []string{"centerpiece", "piece"}},
		{"whole word, source", map[string]string{"scope": "source", "whole_word": "true"},
			[]string{"A piece of furniture", "Reversed piece"}, []string{"piece"}},
		{"whole word, target", map[string]string{"scope": "target", "whole_word": "true"},
			[]string{"Centerpiece", "Reversed one"}, []string{"centerpiece"}},
		// "A piece of furniture" and "piece" come first in the full list: a
		// filter applied after the limit would leave nothing.
		{"target, limit 1", map[string]string{"scope": "target", "limit": "1"}, []string{"Centerpiece"}, []string{"centerpiece"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := runConcordance(t, router, user.ID, tenant.ID, tmpl.ID, "piece", c.opts)
			assertHits(t, "TM", got.TM, c.tm)
			assertHits(t, "terms", got.Terms, c.terms)
		})
	}

	t.Run("unknown scope", func(t *testing.T) {
		path := fmt.Sprintf("/api/tms/concordance?template_id=%d&source_language=en&target_language=es&q=piece&scope=everywhere", tmpl.ID)
		rec := testutil.DoRequest(t, router, "GET", path, nil, user.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	})
}
