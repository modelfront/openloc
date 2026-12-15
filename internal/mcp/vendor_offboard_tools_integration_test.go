package mcp_test

import (
	"context"
	"strings"
	"testing"
)

// A vendor's admin offboards a linguist over MCP: the preview says what
// happens, the confirmed call disables them and sends their open task back
// to the queue, and openloc_enable_member gives the access back. A vendor
// project manager does neither.
func TestIntegrationMCPVendorDisablesMember(t *testing.T) {
	f := newVendorMCPFixture(t)
	admin := connect(t, f.url, f.tokAdmin)
	pm := connect(t, f.url, f.tokPM)
	args := map[string]any{"user_id": f.vLing.ID}

	if isErr, _ := callTool(t, pm, "openloc_disable_member", args, nil); !isErr {
		t.Error("a vendor project manager disabled a member")
	}
	if isErr, _ := callTool(t, admin, "openloc_disable_member", map[string]any{"user_id": f.vAdmin.ID}, nil); !isErr {
		t.Error("the admin disabled themselves")
	}

	var preview struct {
		Preview struct {
			Effects []string `json:"effects"`
		} `json:"preview"`
	}
	isErr, text := callTool(t, admin, "openloc_disable_member", args, &preview)
	mustCall(t, "disable preview", isErr, text)
	if !strings.Contains(strings.Join(preview.Preview.Effects, " "), "queue") {
		t.Errorf("disable preview = %+v, want it to say the tasks go back to the queue", preview.Preview.Effects)
	}

	var out struct {
		Disabled      bool  `json:"disabled"`
		ReturnedTasks int64 `json:"returned_tasks"`
	}
	isErr, text = confirmedCall(t, admin, "openloc_disable_member", args, &out)
	mustCall(t, "disable", isErr, text)
	if !out.Disabled || out.ReturnedTasks != 1 {
		t.Errorf("disable = %+v, want disabled with 1 task returned", out)
	}
	var holder *int64
	if err := f.pool.QueryRow(context.Background(), `SELECT assigned_to FROM job_step_assignments WHERE id = $1`, f.translationTask).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if holder != nil {
		t.Errorf("the disabled linguist's task is held by %d, want the queue", *holder)
	}

	if isErr, _ := callTool(t, pm, "openloc_enable_member", args, nil); !isErr {
		t.Error("a vendor project manager enabled a member")
	}
	// Another vendor's admin reaches neither tool's target: not a member there.
	other := connect(t, f.url, f.tokOtherAdmin)
	if isErr, _ := callTool(t, other, "openloc_enable_member", args, nil); !isErr {
		t.Error("another vendor's admin enabled this vendor's member")
	}
	if isErr, _ := callTool(t, other, "openloc_disable_member", map[string]any{"user_id": f.vPM.ID}, nil); !isErr {
		t.Error("another vendor's admin got a disable preview for this vendor's member")
	}
	if !memberDisabled(t, f, f.vLing.ID) || memberDisabled(t, f, f.vPM.ID) {
		t.Fatal("another vendor's admin changed this vendor's memberships")
	}
	isErr, text = callTool(t, admin, "openloc_enable_member", args, nil)
	mustCall(t, "enable", isErr, text)
	if memberDisabled(t, f, f.vLing.ID) {
		t.Error("enable left the membership disabled")
	}
	if isErr, _ := callTool(t, admin, "openloc_enable_member", args, nil); !isErr {
		t.Error("enabling a member who is not disabled succeeded")
	}
}

// memberDisabled reports whether userID's membership of the fixture's vendor is disabled.
func memberDisabled(t *testing.T, f *vendorMCPFixture, userID int64) bool {
	t.Helper()
	var disabled bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT disabled_at IS NOT NULL FROM memberships WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, userID).Scan(&disabled); err != nil {
		t.Fatal(err)
	}
	return disabled
}
