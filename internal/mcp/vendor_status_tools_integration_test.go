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

// A client's owner sets a vendor's status over MCP: the preview says what
// happens, the confirmed call applies it, a hold's end must be in the future,
// a disable needs no note, and neither a project manager nor another client
// reaches the vendor.
func TestIntegrationMCPSetVendorStatus(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	srv := httptest.NewServer(apptest.NewTestRouter(pool))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client Org")
	owner := testutil.SeedUserWithRole(t, q, client.ID, "owner@client.test", "pw", auth.RoleOwner)
	pm := testutil.SeedUserWithRole(t, q, client.ID, "pm@client.test", "pw", auth.RoleProjectManager)
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Vendor One")
	other := testutil.SeedTenant(t, q, "Other Client")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pw", auth.RoleOwner)
	key := func(tenantID int64, u db.User) string {
		return testutil.SeedAPIToken(t, q, tenantID, u.ID, auth.CapabilityWrite, time.Hour)
	}
	asOwner := connect(t, srv.URL, key(client.ID, owner))
	status := func() db.Tenant {
		t.Helper()
		v, err := q.GetTenant(ctx, vendor.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	hold := map[string]any{"vendor_org_id": vendor.ID, "status": "on_hold", "on_hold_until": until.Format(time.RFC3339)}
	if isErr, _ := callTool(t, connect(t, srv.URL, key(client.ID, pm)), "openloc_set_vendor_status", hold, nil); !isErr {
		t.Error("a project manager got a preview")
	}
	if isErr, _ := callTool(t, connect(t, srv.URL, key(other.ID, otherOwner)), "openloc_set_vendor_status", hold, nil); !isErr {
		t.Error("another client got a preview for the vendor")
	}

	var preview struct {
		Preview struct {
			Effects []string `json:"effects"`
		} `json:"preview"`
	}
	isErr, text := callTool(t, asOwner, "openloc_set_vendor_status", hold, &preview)
	mustCall(t, "hold preview", isErr, text)
	if !strings.Contains(strings.Join(preview.Preview.Effects, " "), "it is disabled") {
		t.Errorf("hold preview = %+v, want it to say when it is disabled", preview.Preview.Effects)
	}
	if status().VendorWorkStatus != auth.VendorStatusActive {
		t.Fatal("the preview changed the status")
	}
	isErr, text = confirmedCall(t, asOwner, "openloc_set_vendor_status", hold, nil)
	mustCall(t, "hold", isErr, text)
	if v := status(); v.VendorWorkStatus != auth.VendorStatusOnHold || !v.VendorOnHoldUntil.Time.Equal(until) {
		t.Fatalf("status %q until %v, want on_hold until %v", v.VendorWorkStatus, v.VendorOnHoldUntil.Time, until)
	}

	past := map[string]any{"vendor_org_id": vendor.ID, "status": "on_hold", "on_hold_until": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	if isErr, _ := callTool(t, asOwner, "openloc_set_vendor_status", past, nil); !isErr {
		t.Error("a hold ending in the past got a preview")
	}
	off := map[string]any{"vendor_org_id": vendor.ID, "status": "disabled"}
	isErr, text = confirmedCall(t, asOwner, "openloc_set_vendor_status", off, nil)
	mustCall(t, "disable with no note", isErr, text)
	if v := status(); !v.VendorDisabledAt.Valid || v.VendorStatusNote != nil {
		t.Errorf("after disable: disabled %v note %v", v.VendorDisabledAt.Valid, v.VendorStatusNote)
	}
}
