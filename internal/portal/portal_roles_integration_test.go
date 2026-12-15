package portal_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// portalRoutes are every portal route a member uses, without the base
// (/api/portal or /api/v1/portal).
var portalRoutes = []struct{ method, path string }{
	{"GET", "/config"},
	{"GET", "/setups"},
	{"POST", "/translate"},
	{"POST", "/requests"},
	{"GET", "/requests"},
	{"GET", "/requests/archive?ids=1"},
	{"GET", "/requests/1"},
	{"DELETE", "/requests/1"},
	{"GET", "/requests/1/download?lang=fr"},
}

// The portal is for owner, admin, project managers and customers. A
// linguist is refused on every portal route, in the app and in /api/v1, by
// session and by access key.
func TestIntegrationPortalRefusesLinguist(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	ling := testutil.SeedUserWithRole(t, f.q, f.tenant, "ling@portal.test", "pw", "linguist").ID
	key := f.key(ling)

	for _, rt := range portalRoutes {
		if rec := f.as(ling, "linguist", rt.method, "/api/portal"+rt.path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("linguist session %s /api/portal%s = %d, want 403", rt.method, rt.path, rec.Code)
		}
		if rec := f.withKey(key, rt.method, "/api/v1/portal"+rt.path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("linguist key %s /api/v1/portal%s = %d, want 403", rt.method, rt.path, rec.Code)
		}
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_by = $1`, ling); n != 0 {
		t.Errorf("the linguist made %d projects, want 0", n)
	}
}

// Owner, admin, project manager and customer keep the portal, by session
// and by access key.
func TestIntegrationPortalAllowsPortalRoles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	admin := testutil.SeedUserWithRole(t, f.q, f.tenant, "admin@portal.test", "pw", "admin").ID
	users := []struct {
		id   int64
		role string
	}{{f.owner, "owner"}, {admin, "admin"}, {f.pm, "project_manager"}, {f.req, "requester"}}

	for _, u := range users {
		key := f.key(u.id)
		for _, p := range []string{"/config", "/setups", "/requests"} {
			testutil.AssertStatus(t, f.as(u.id, u.role, "GET", "/api/portal"+p, nil), http.StatusOK)
			testutil.AssertStatus(t, f.withKey(key, "GET", "/api/v1/portal"+p, nil), http.StatusOK)
		}
		rec := f.as(u.id, u.role, "POST", "/api/portal/translate",
			map[string]any{"text": "Hello " + strings.ReplaceAll(u.role, "_", " ") + ".", "source": "en", "targets": []string{"fr"}})
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
}
