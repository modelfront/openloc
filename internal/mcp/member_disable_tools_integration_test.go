package mcp_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An admin of an ordinary org disables a linguist over MCP: the preview says
// their tasks go back to the queue, the confirmed call disables them, and
// openloc_enable_member gives the access back. The admin cannot disable
// another admin, which only an owner may do.
func TestIntegrationMCPCustomerDisablesMember(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	srv := httptest.NewServer(apptest.NewTestRouter(pool))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	org := testutil.SeedTenant(t, q, "Main Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@main.test", "pw", auth.RoleOwner)
	admin := testutil.SeedUserWithRole(t, q, org.ID, "admin@main.test", "pw", auth.RoleAdmin)
	admin2 := testutil.SeedUserWithRole(t, q, org.ID, "admin2@main.test", "pw", auth.RoleAdmin)
	ling := testutil.SeedUserWithRole(t, q, org.ID, "ling@main.test", "pw", auth.RoleLinguist)
	key := func(u db.User) string {
		return testutil.SeedAPIToken(t, q, org.ID, u.ID, auth.CapabilityWrite, time.Hour)
	}
	asAdmin, asOwner := connect(t, srv.URL, key(admin)), connect(t, srv.URL, key(owner))
	disabled := func(userID int64) bool {
		t.Helper()
		m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: org.ID})
		if err != nil {
			t.Fatal(err)
		}
		return m.DisabledAt.Valid
	}

	if isErr, _ := callTool(t, asAdmin, "openloc_disable_member", map[string]any{"user_id": admin2.ID}, nil); !isErr {
		t.Error("an admin got a disable preview for another admin")
	}

	args := map[string]any{"user_id": ling.ID}
	var preview struct {
		Preview struct {
			Effects []string `json:"effects"`
		} `json:"preview"`
	}
	isErr, text := callTool(t, asAdmin, "openloc_disable_member", args, &preview)
	mustCall(t, "disable preview", isErr, text)
	if !strings.Contains(strings.Join(preview.Preview.Effects, " "), "unassigned queue") {
		t.Errorf("disable preview = %+v, want it to say the tasks go back to the unassigned queue", preview.Preview.Effects)
	}
	var out struct {
		Disabled bool `json:"disabled"`
	}
	isErr, text = confirmedCall(t, asAdmin, "openloc_disable_member", args, &out)
	mustCall(t, "disable", isErr, text)
	if !out.Disabled || !disabled(ling.ID) {
		t.Fatalf("disable = %+v, membership disabled %v; want both", out, disabled(ling.ID))
	}
	var list struct {
		Members []struct {
			UserID   int64 `json:"user_id"`
			Disabled bool  `json:"disabled"`
		} `json:"members"`
	}
	isErr, text = callTool(t, asAdmin, "openloc_list_members", map[string]any{}, &list)
	mustCall(t, "list members", isErr, text)
	listed := map[int64]bool{}
	for _, m := range list.Members {
		listed[m.UserID] = m.Disabled
	}
	if d, ok := listed[ling.ID]; !ok || !d {
		t.Errorf("list_members: disabled linguist listed %v, disabled %v; want listed and disabled", ok, d)
	}
	if listed[admin.ID] {
		t.Error("list_members marks an enabled admin disabled")
	}

	isErr, text = confirmedCall(t, asOwner, "openloc_disable_member", map[string]any{"user_id": admin2.ID}, nil)
	mustCall(t, "owner disables an admin", isErr, text)
	if isErr, _ := callTool(t, asAdmin, "openloc_enable_member", map[string]any{"user_id": admin2.ID}, nil); !isErr {
		t.Error("an admin enabled an admin the owner disabled")
	}
	if !disabled(admin2.ID) {
		t.Fatal("the admin the owner disabled was enabled")
	}

	isErr, text = callTool(t, asAdmin, "openloc_enable_member", args, nil)
	mustCall(t, "enable", isErr, text)
	if disabled(ling.ID) {
		t.Error("enable left the membership disabled")
	}
}
