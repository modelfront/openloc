package mcp_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openloc/internal/api"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// In a test organization the tools that change its people refuse, as the
// REST routes do: its people come from its organization.
func TestIntegrationTestOrg_PeopleToolsRefuse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	srv := httptest.NewServer(api.NewRouter(api.Deps{Queries: db.New(pool), DB: pool, JWTSecret: testutil.TestJWTSecret, BaseURL: "http://localhost:5173"}))
	t.Cleanup(srv.Close)
	org := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@acme.test", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@acme.test", "pass", "project_manager")
	testID, err := auth.EnsureTestOrg(context.Background(), pool, org.ID)
	if err != nil {
		t.Fatal(err)
	}

	session := connect(t, srv.URL, testutil.SeedAPIToken(t, q, testID, owner.ID, auth.CapabilityWrite, time.Hour))
	for tool, args := range map[string]map[string]any{
		"openloc_invite_member":      {"email": "new@acme.test", "role": "linguist"},
		"openloc_change_member_role": {"user_id": pm.ID, "role": "linguist"},
		"openloc_remove_member":      {"user_id": pm.ID},
		"openloc_disable_member":     {"user_id": pm.ID},
		"openloc_enable_member":      {"user_id": pm.ID},
		"openloc_revoke_invite":      {"invite_id": 1},
	} {
		isErr, text := confirmedCall(t, session, tool, args, nil)
		if !isErr || !strings.Contains(text, auth.MsgTestOrgPeople) {
			t.Errorf("%s in a test organization: isError=%v %q", tool, isErr, text)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM invites WHERE tenant_id = $1`, testID); n != 0 {
		t.Errorf("%d invites made", n)
	}
}
