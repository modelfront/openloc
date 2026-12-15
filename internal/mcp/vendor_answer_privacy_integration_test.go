package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// How a vendor answered a task is between the client and that vendor: a
// second vendor on the same job reads its own step's answer with the AI
// tools, never the first vendor's.
func TestIntegrationMCPVendorAnswerStaysWithItsVendor(t *testing.T) {
	f := newVendorMCPFixture(t)
	other := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Three")
	otherAdmin := testutil.SeedUserWithRole(t, f.q, other.ID, "admin@three.test", "pw", "admin")
	f.http(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.reviewTask), map[string]any{"vendor_org_id": other.ID})
	f.http(t, otherAdmin, other, "admin", "POST", "/api/vendor-work/tasks/accept", map[string]any{"task_ids": []int64{f.reviewTask}})
	tokOther := testutil.SeedAPIToken(t, f.q, other.ID, otherAdmin.ID, auth.CapabilityRead, time.Hour)

	type answer struct {
		Name         string `json:"name"`
		VendorAnswer string `json:"vendor_answer"`
		VendorSentAt string `json:"vendor_sent_at"`
	}
	read := func(label, tok string) map[string]answer {
		t.Helper()
		var job struct {
			Steps []answer `json:"steps"`
		}
		if isErr, text := callTool(t, connect(t, f.url, tok), "openloc_get_job", map[string]any{"job_id": f.job.ID}, &job); isErr || len(job.Steps) != 2 {
			t.Fatalf("%s get_job: %s", label, text)
		}
		out := map[string]answer{}
		for _, s := range job.Steps {
			out[s.Name] = s
		}
		return out
	}

	client := read("the client", f.tokOwner)
	for _, name := range []string{"Translation", "Review"} {
		if s := client[name]; s.VendorAnswer != "accepted" || s.VendorSentAt == "" {
			t.Errorf("the client's %s step: %+v, want the vendor's answer", name, s)
		}
	}
	acting := read("the other vendor", tokOther)
	if s := acting["Translation"]; s.VendorAnswer != "" || s.VendorSentAt != "" {
		t.Errorf("another vendor reads the first vendor's answer: %+v", s)
	}
	if s := acting["Review"]; s.VendorAnswer != "accepted" || s.VendorSentAt == "" {
		t.Errorf("the vendor's own step: %+v, want its answer", s)
	}
}
