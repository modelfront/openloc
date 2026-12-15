package mcp_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// limitRows counts the step and domain limit rows of an owner column
// (user_id or vendor_tenant_id) in every org.
func limitRows(t *testing.T, f *fixture, column string, id int64) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM assignee_step_limits WHERE `+column+` = $1) + (SELECT count(*) FROM assignee_domain_limits WHERE `+column+` = $1)`,
		id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The owner sets a member's and a vendor org's steps through MCP; a project
// manager may not; another org's member, vendor org or step is not found or
// refused, and nothing is stored for them.
func TestIntegrationMCPSetLimits(t *testing.T) {
	f := newFixture(t)
	review := testutil.SeedStepDefinition(t, f.q, f.tenantA.ID, "Review", "human", "", nil)
	foreign := testutil.SeedStepDefinition(t, f.q, f.tenantB.ID, "Review", "human", "", nil)
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "MCP Vendor")
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	if isErr, text := callTool(t, owner, "openloc_set_member_limits", map[string]any{
		"user_id": f.linguistA.ID, "step_definition_ids": []int64{review.ID}, "domain_value_ids": []int64{},
	}, nil); isErr {
		t.Fatalf("set member limits: %s", text)
	}
	if n := limitRows(t, f, "user_id", f.linguistA.ID); n != 1 {
		t.Fatalf("member limit rows = %d, want 1", n)
	}
	if isErr, text := callTool(t, owner, "openloc_set_vendor_limits", map[string]any{
		"vendor_org_id": vendor.ID, "step_definition_ids": []int64{review.ID}, "domain_value_ids": []int64{},
	}, nil); isErr {
		t.Fatalf("set vendor limits: %s", text)
	}
	if n := limitRows(t, f, "vendor_tenant_id", vendor.ID); n != 1 {
		t.Fatalf("vendor limit rows = %d, want 1", n)
	}

	// Another org's step is a refusal the caller can fix.
	if isErr, text := callTool(t, owner, "openloc_set_member_limits", map[string]any{
		"user_id": f.linguistA.ID, "step_definition_ids": []int64{foreign.ID}, "domain_value_ids": []int64{},
	}, nil); !isErr || !strings.Contains(text, "step_definition_ids") {
		t.Errorf("another org's step accepted: %v %s", isErr, text)
	}
	// Another org's member and vendor org are not found.
	if isErr, text := callTool(t, owner, "openloc_set_member_limits", map[string]any{"user_id": f.ownerB.ID, "step_definition_ids": []int64{review.ID}, "domain_value_ids": []int64{}}, nil); !isErr {
		t.Fatal("set a foreign member's limits")
	} else {
		assertOpaqueNotFound(t, text)
	}
	otherVendor := testutil.SeedVendorTenant(t, f.q, f.tenantB.ID, "MCP Vendor B")
	if isErr, text := callTool(t, owner, "openloc_set_vendor_limits", map[string]any{"vendor_org_id": otherVendor.ID, "step_definition_ids": []int64{review.ID}, "domain_value_ids": []int64{}}, nil); !isErr {
		t.Fatal("set another client's vendor limits")
	} else {
		assertOpaqueNotFound(t, text)
	}
	if n := limitRows(t, f, "user_id", f.ownerB.ID) + limitRows(t, f, "vendor_tenant_id", otherVendor.ID); n != 0 {
		t.Fatalf("%d rows stored for another org", n)
	}

	// A project manager may not.
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm-limits@test.com", "pass", "project_manager")
	pmConn := connect(t, f.url, writeToken(t, f, f.tenantA.ID, pm.ID))
	for tool, args := range map[string]map[string]any{
		"openloc_set_member_limits": {"user_id": f.linguistA.ID, "step_definition_ids": []int64{}, "domain_value_ids": []int64{}},
		"openloc_set_vendor_limits": {"vendor_org_id": vendor.ID, "step_definition_ids": []int64{}, "domain_value_ids": []int64{}},
	} {
		if isErr, text := callTool(t, pmConn, tool, args, nil); !isErr ||
			!strings.Contains(text, "only an owner or admin") {
			t.Errorf("%s as a project manager: %v %s", tool, isErr, text)
		}
	}

	// A vendor admin sets their member only within the client's list.
	vAdmin := testutil.SeedUserWithRole(t, f.q, vendor.ID, "admin@mcp-vendor.test", "pass", "admin")
	vLing := testutil.SeedUserWithRole(t, f.q, vendor.ID, "ling@mcp-vendor.test", "pass", "linguist")
	translation := testutil.SeedStepDefinition(t, f.q, f.tenantA.ID, "Translation", "human", "", nil)
	vConn := connect(t, f.url, writeToken(t, f, vendor.ID, vAdmin.ID))
	if isErr, text := callTool(t, vConn, "openloc_set_member_limits", map[string]any{
		"user_id": vLing.ID, "step_definition_ids": []int64{translation.ID}, "domain_value_ids": []int64{},
	}, nil); !isErr || !strings.Contains(text, "not among the steps your client allows") {
		t.Errorf("vendor admin set a step the client did not allow: %v %s", isErr, text)
	}
	if isErr, text := callTool(t, vConn, "openloc_set_member_limits", map[string]any{
		"user_id": vLing.ID, "step_definition_ids": []int64{review.ID}, "domain_value_ids": []int64{},
	}, nil); isErr {
		t.Fatalf("vendor admin within the client's list: %s", text)
	}
	if n := limitRows(t, f, "user_id", vLing.ID); n != 1 {
		t.Fatalf("vendor member limit rows = %d, want 1", n)
	}
}
