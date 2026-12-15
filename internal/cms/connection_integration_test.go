package cms_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A connection's life through the API: the connector is listed with its
// config fields; a token the content system refuses is a 400 on the token
// field; a good one is saved and never sent back; an edit with no token
// keeps the saved one; delete hides it.
func TestIntegrationCMSConnectionLifecycle(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "lifecycle")

	rec := f.do(t, http.MethodGet, "/api/integrations/connectors", nil, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	connectors := testutil.DecodeData[[]struct {
		ID     string `json:"id"`
		Config []struct {
			Key string `json:"key"`
		} `json:"config"`
	}](t, rec)
	if len(connectors) != 1 || connectors[0].ID != apptest.MockConnectorID || len(connectors[0].Config) != 2 {
		t.Fatalf("connectors = %+v, want mockcms with its 2 config fields", connectors)
	}

	bad := f.input("Site")
	bad["token"] = "wrong-token"
	rec = f.do(t, http.MethodPost, "/api/integrations/connections", bad, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"token"`) {
		t.Errorf("a refused token is not reported on the token field: %s", rec.Body.String())
	}
	var refusal struct {
		Error struct{ Message string } `json:"error"`
	}
	testutil.DecodeJSON(t, rec, &refusal)
	if m := refusal.Error.Message; !strings.HasPrefix(m, "Mock CMS: G") || !strings.HasSuffix(m, ".") || strings.Count(m, "Mock CMS") != 1 {
		t.Errorf("refusal = %q, want the connector's own message as one sentence, named once", m)
	}

	missing := f.input("Site")
	missing["config"] = map[string]string{}
	rec = f.do(t, http.MethodPost, "/api/integrations/connections", missing, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"config.space"`) {
		t.Errorf("a missing required config value is not reported on its field: %s", rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, "/api/integrations/connections", f.input("Site"), f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if strings.Contains(rec.Body.String(), goodToken) {
		t.Fatalf("the create response carries the token: %s", rec.Body.String())
	}
	c := testutil.DecodeData[connResp](t, rec)
	if !c.HasToken || c.KeyLast4 != "1234" || !c.Available || c.Config["path_prefix"] != "en/" {
		t.Errorf("created = %+v, want a token ending 1234, available, the path_prefix default filled in", c)
	}
	if f.cms.lastSpace != "site" {
		t.Errorf("check_key reached the content system with space %q, want site", f.cms.lastSpace)
	}

	rec = f.do(t, http.MethodPost, "/api/integrations/connections", f.input("site"), f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	path := fmt.Sprintf("/api/integrations/connections/%d", c.ID)
	edit := f.input("Website")
	edit["token"] = ""
	rec = f.do(t, http.MethodPatch, path, edit, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[connResp](t, rec); got.Name != "Website" || got.KeyLast4 != "1234" {
		t.Errorf("after an edit with no token: %+v, want the new name and the saved token", got)
	}

	rec = f.do(t, http.MethodGet, "/api/integrations/connections", nil, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), goodToken) {
		t.Fatalf("the list carries the token: %s", rec.Body.String())
	}

	rec = f.do(t, http.MethodDelete, path, nil, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	testutil.AssertStatus(t, f.do(t, http.MethodGet, path, nil, f.owner, "owner"), http.StatusNotFound)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND deleted_at IS NOT NULL`, c.ID); n != 1 {
		t.Errorf("delete left %d soft-deleted rows, want 1", n)
	}
}

// Managers read connections and press Sync now; only owner/admin create,
// edit and delete; linguists reach nothing.
func TestIntegrationCMSConnectionRoles(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "roles")
	c := f.create(t, "Site")
	path := fmt.Sprintf("/api/integrations/connections/%d", c.ID)

	for _, tc := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodGet, "/api/integrations/connections", nil, http.StatusOK},
		{http.MethodGet, path, nil, http.StatusOK},
		{http.MethodGet, path + "/items", nil, http.StatusOK},
		{http.MethodGet, path + "/runs", nil, http.StatusOK},
		{http.MethodPost, path + "/sync", nil, http.StatusAccepted},
		{http.MethodPost, "/api/integrations/connections", f.input("Other"), http.StatusForbidden},
		{http.MethodPatch, path, f.input("Renamed"), http.StatusForbidden},
		{http.MethodDelete, path, nil, http.StatusForbidden},
	} {
		testutil.AssertStatus(t, f.do(t, tc.method, tc.path, tc.body, f.pm, "project_manager"), tc.want)
	}
	for _, p := range []string{"/api/integrations/connectors", "/api/integrations/connections", path} {
		testutil.AssertStatus(t, f.do(t, http.MethodGet, p, nil, f.linguist, "linguist"), http.StatusForbidden)
	}
	testutil.AssertStatus(t, f.do(t, http.MethodPost, path+"/sync", nil, f.linguist, "linguist"), http.StatusForbidden)
}

// Another org's owner gets 404 on every route of a connection, and the
// connection is untouched; its own owner on the same routes is the control.
func TestIntegrationCMSConnectionOtherTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	victim := newFixture(t, pool, q, "victim")
	attacker := newFixture(t, pool, q, "attacker")
	c := victim.create(t, "Site")
	path := fmt.Sprintf("/api/integrations/connections/%d", c.ID)

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodGet, path + "/items", nil},
		{http.MethodGet, path + "/runs", nil},
		{http.MethodPost, path + "/sync", nil},
		{http.MethodPatch, path, attacker.input("Hijacked")},
		{http.MethodDelete, path, nil},
	} {
		rec := attacker.do(t, tc.method, tc.path, tc.body, attacker.owner, "owner")
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	}
	rec := victim.do(t, http.MethodGet, path, nil, victim.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[connResp](t, rec); got.Name != "Site" {
		t.Errorf("another org changed the connection: name = %q", got.Name)
	}
	// Counted in every org: a run the attacker's request made would carry
	// the attacker's tenant.
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_runs WHERE connection_id = $1`, c.ID); n != 0 {
		t.Errorf("another org's Sync now ran %d syncs", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND last_sync_at IS NULL`, c.ID); n != 1 {
		t.Error("another org's Sync now recorded a sync time")
	}

	// Another org's template is refused on create and on edit, and no
	// connection of the attacker points at it.
	foreign := attacker.input("Foreign")
	foreign["template_id"] = victim.templateID
	rec = attacker.do(t, http.MethodPost, "/api/integrations/connections", foreign, attacker.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"template_id"`) {
		t.Errorf("another org's template on create: %s, want a template_id error", rec.Body.String())
	}
	own := attacker.create(t, "Own")
	foreign["token"] = ""
	rec = attacker.do(t, http.MethodPatch, fmt.Sprintf("/api/integrations/connections/%d", own.ID), foreign, attacker.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE tenant_id = $1 AND template_id = $2`, attacker.tenantID, victim.templateID); n != 0 {
		t.Errorf("%d of the attacker's connections point at the victim's template", n)
	}
	rec = attacker.do(t, http.MethodGet, "/api/integrations/connections", nil, attacker.owner, "owner")
	if list := testutil.DecodeData[[]connResp](t, rec); len(list) != 1 || list[0].Name != "Own" {
		t.Errorf("the other org lists %+v, want only its own connection", list)
	}
}
