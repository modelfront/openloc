package publicapi_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

func TestIntegrationV1_TMEntriesFilterByLastEditor(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "Editors")
	c := f.client

	const ana = "Ana <ana@test.com>"
	if _, err := q.InsertTM(testutil.Ctx(), db.InsertTMParams{TmID: f.ids["tmID"], SourceLanguage: "en", TargetLanguage: "de",
		SourceText: "Good evening.", TargetText: "Guten Abend.", CreatedBy: ana}); err != nil {
		t.Fatalf("seed entry: %v", err)
	}

	entries := f.path("/tms/{tmID}") + "/entries"
	rec := c.do(http.MethodGet, entries+"?updated_by="+url.QueryEscape(ana), nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusOK)
	got := testutil.DecodeData[[]publicapi.TMEntry](t, rec)
	if len(got) != 1 || got[0].SourceText != "Good evening." || got[0].UpdatedBy != ana {
		t.Fatalf("entries last edited by Ana = %+v", got)
	}

	// The filter also narrows a search.
	rec = c.do(http.MethodGet, entries+"?q=Good&updated_by="+url.QueryEscape(ana), nil, f.key(t, "admin"))
	wantStatus(t, rec, http.StatusOK)
	got = testutil.DecodeData[[]publicapi.TMEntry](t, rec)
	if len(got) != 1 || got[0].UpdatedBy != ana {
		t.Fatalf("search for Good last edited by Ana = %+v", got)
	}
}

// Each entry carries who created it and when, and who changed it last and
// when; an entry with no person recorded shows none.
func TestIntegrationV1_TMEntriesCarryTheirStamps(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "Stamps")
	c := f.client

	created := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	changed := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.SeedTMEntryStamped(t, pool, f.ids["tmID"], "en", "de", "Good morning.", "Guten Morgen.",
		testutil.TMEntryStamps{CreatedBy: "Ana <ana@test.com>", UpdatedBy: "Ben <ben@test.com>", CreatedAt: created, UpdatedAt: changed})
	testutil.SeedTMEntryStamped(t, pool, f.ids["tmID"], "en", "de", "Good night.", "Gute Nacht.",
		testutil.TMEntryStamps{CreatedAt: created, UpdatedAt: created, Origin: "editor"})

	entries := f.path("/tms/{tmID}") + "/entries"
	for _, query := range []string{"", "?q=Good"} {
		rec := c.do(http.MethodGet, entries+query, nil, f.key(t, "admin"))
		wantStatus(t, rec, http.StatusOK)
		got := map[string]publicapi.TMEntry{}
		for _, e := range testutil.DecodeData[[]publicapi.TMEntry](t, rec) {
			got[e.SourceText] = e
		}
		ana := got["Good morning."]
		if ana.CreatedBy != "Ana <ana@test.com>" || ana.UpdatedBy != "Ben <ben@test.com>" ||
			!sameInstant(t, ana.CreatedAt, created) || !sameInstant(t, ana.UpdatedAt, changed) {
			t.Errorf("%q: Ana's entry = %+v", query, ana)
		}
		if marker := got["Good night."]; marker.SourceText == "" || marker.CreatedBy != "" || marker.UpdatedBy != "" {
			t.Errorf("%q: the editor's entry = %+v, want no creator and no last editor", query, marker)
		}
	}
}

func sameInstant(t *testing.T, s string, want time.Time) bool {
	t.Helper()
	got, err := time.Parse(time.RFC3339, s)
	return err == nil && got.Equal(want)
}
