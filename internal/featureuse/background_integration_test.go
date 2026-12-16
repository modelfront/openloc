package featureuse_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The calls the web app makes on its own (on load, on a timer, to hold the
// segment open in the editor) count nothing: no feature use and no active
// person. A person's own actions next to them still count.
func TestIntegrationFeatureUse_BackgroundCallsCountNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, acme.ID, "Brochure", "en", []string{"de"})
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, f.ID, "Hello", 0)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	if _, err := pool.Exec(testutil.Ctx(), `UPDATE translations SET active_text = 'Hallo' WHERE id = $1`, tr.ID); err != nil {
		t.Fatal(err)
	}
	job := testutil.SeedJob(t, q, f.ID, "de")
	tm := testutil.SeedTM(t, q, acme.ID, "Memory")

	do := func(method, path string, body any) int {
		t.Helper()
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, acme.ID, "owner").Code
	}
	hold := fmt.Sprintf("/api/jobs/%d/holds/%d", job.ID, tr.ID)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/chat/ready", nil},
		{"GET", "/api/chat/models", nil},
		{"GET", "/api/chat/playbooks", nil},
		{"GET", fmt.Sprintf("/api/jobs/%d/leverage", job.ID), nil},
		{"GET", fmt.Sprintf("/api/jobs/%d/holds", job.ID), nil},
		{"GET", fmt.Sprintf("/api/projects/%d/editor/holds?jobs=%d", p.ID, job.ID), nil},
		{"PUT", hold, map[string]any{"tab_id": "tab-1"}},
		{"DELETE", hold + "?tab_id=tab-1", nil},
		{"GET", fmt.Sprintf("/api/jobs/%d", job.ID), nil},
		{"GET", fmt.Sprintf("/api/projects/%d/jobs", p.ID), nil},
		{"GET", fmt.Sprintf("/api/projects/%d/tasks", p.ID), nil},
		{"GET", fmt.Sprintf("/api/projects/%d/views?progress=1", p.ID), nil},
		{"GET", fmt.Sprintf("/api/projects/%d/analyses", p.ID), nil},
		{"GET", "/api/tasks?limit=50", nil},
	} {
		if code := do(c.method, c.path, c.body); code < 200 || code > 299 {
			t.Fatalf("%s %s: %d, want a success, which would count", c.method, c.path, code)
		}
	}
	flush(t, counter)
	if n := featureRows(t, pool); n != 0 {
		t.Fatalf("the web app's own calls wrote %d feature use rows (uses %v), want none", n, uses(t, pool, acme.ID))
	}

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", fmt.Sprintf("/api/jobs/%d/translations/confirm", job.ID), map[string]any{"translation_ids": []int64{tr.ID}}},
		{"GET", fmt.Sprintf("/api/tms/%d/", tm.ID), nil},
		{"GET", "/api/chat/conversations", nil},
	} {
		if code := do(c.method, c.path, c.body); code < 200 || code > 299 {
			t.Fatalf("%s %s: %d, want a success", c.method, c.path, code)
		}
	}
	flush(t, counter)
	want := map[string]int64{featureuse.Editor: 1, featureuse.TM: 1, featureuse.Assistant: 1}
	if got := uses(t, pool, acme.ID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("uses = %v, want %v", got, want)
	}
	if n := activeRows(t, pool, acme.ID); n != 1 {
		t.Fatalf("%d active people, want 1", n)
	}
}

// Every background call names a route of the router, so a renamed route
// cannot leave the list and start counting again.
func TestIntegrationFeatureUse_BackgroundCallsAreRoutes(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, _ := apptest.NewTestRouterWithFeatureUse(t, pool, hosted)
	routes := map[string]bool{}
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, call := range featureuse.Background() {
		if !routes[call] {
			t.Errorf("background call %q is no route of the router", call)
		}
	}
}
