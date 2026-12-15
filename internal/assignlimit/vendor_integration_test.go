package assignlimit_test

import (
	"fmt"
	"strings"
	"testing"

	"openloc/internal/assignlimit"
	"openloc/internal/testutil"
)

// queue puts tasks in the vendor's queue, accepted, as the client's
// assignment and the vendor's Accept do.
func (f *fx) queue(t *testing.T, ids ...int64) {
	t.Helper()
	f.exec(t, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL, vendor_answer = 'accepted' WHERE id = ANY($2)`, f.vendor.ID, ids)
}

// dispatch is the vendor admin giving queued tasks to a member.
func (f *fx) dispatch(t *testing.T, to int64, ids ...int64) (int, string) {
	t.Helper()
	rec := f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": ids, "user_id": to})
	return rec.Code, rec.Body.String()
}

// A vendor member passes the vendor org's limits and their own: the vendor
// org allows Review only, so Anna takes Review only, whatever her own list
// says; her own list narrows further.
func TestIntegrationLimits_VendorMemberIntersection(t *testing.T) {
	f := newFx(t)
	f.queue(t, f.webTranslation, f.webReview)
	// Set after the tasks came: limits apply to new assignments.
	f.setVendor(t, []int64{f.reviewDef.ID}, nil)

	if code, body := f.dispatch(t, f.vAnna.ID, f.webTranslation); code != 400 || !containsAll(body, "Translation is not among the allowed steps") {
		t.Fatalf("Translation to Anna past the vendor's list: %d %s", code, body)
	}
	if code, body := f.dispatch(t, f.vAnna.ID, f.webReview); code != 200 {
		t.Fatalf("Review to Anna: %d %s", code, body)
	}
	if u, v := f.holder(t, f.webReview); u != f.vAnna.ID || v != f.vendor.ID {
		t.Fatalf("Review with %d/%d", u, v)
	}

	// Her own list narrows within the vendor's: the vendor allows both
	// domains, she has Legal only, so the Technology Review is refused.
	f.setVendor(t, []int64{f.reviewDef.ID}, []int64{f.tech, f.legal})
	testutil.AssertStatus(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", f.vAnna.ID),
		limits(nil, []int64{f.legal})), 200)
	f.exec(t, `UPDATE job_step_assignments SET assigned_to = NULL WHERE id = $1`, f.webReview)
	if code, body := f.dispatch(t, f.vAnna.ID, f.webReview); code != 400 || !containsAll(body, "Technology is not among the allowed domains") {
		t.Fatalf("Technology Review to Anna past her own list: %d %s", code, body)
	}
}

// The vendor's picker lists every enabled member with the reasons: pair,
// step and domain.
func TestIntegrationLimits_VendorCandidatesShowReasons(t *testing.T) {
	f := newFx(t)
	f.queue(t, f.webTranslation)
	f.setVendor(t, []int64{f.reviewDef.ID}, nil)
	noPair := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "nopair@vendor.test", "pw", "linguist")

	rec := f.do(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/candidates?task_ids=%d", f.webTranslation), nil)
	testutil.AssertStatus(t, rec, 200)
	var got struct {
		Data []struct {
			ID        int64                `json:"id"`
			Qualified bool                 `json:"qualified"`
			Reasons   []assignlimit.Reason `json:"reasons"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	codes := map[int64][]assignlimit.Code{}
	for _, c := range got.Data {
		if c.Qualified {
			t.Fatalf("member %d qualified for a step the vendor may not take", c.ID)
		}
		for _, r := range c.Reasons {
			codes[c.ID] = append(codes[c.ID], r.Code)
		}
	}
	if fmt.Sprint(codes[noPair.ID]) != "[pair step]" || fmt.Sprint(codes[f.vAnna.ID]) != "[step]" || fmt.Sprint(codes[f.vAdmin.ID]) != "[step]" {
		t.Fatalf("reasons: %v", codes)
	}
}

// The vendor admin's options are the client's values the client allows,
// and the warning names each allowed value no enabled member may take.
func TestIntegrationLimits_VendorOptionsAndWarning(t *testing.T) {
	f := newFx(t)
	get := func() assignlimit.Options {
		t.Helper()
		rec := f.do(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/limit-options", nil)
		testutil.AssertStatus(t, rec, 200)
		var out struct{ Data assignlimit.Options }
		testutil.DecodeJSON(t, rec, &out)
		return out.Data
	}
	open := get()
	if !open.AnyStep || len(open.Steps) != 2 || len(open.Domains) != 2 || len(open.UncoveredSteps) != 0 {
		t.Fatalf("options with no vendor list: %+v", open)
	}
	for _, s := range open.Steps {
		if s.ID == f.otherDef || s.ID == f.aiDef.ID {
			t.Fatalf("offers a step it must not: %+v", s)
		}
	}

	f.setVendor(t, []int64{f.translationDef.ID, f.reviewDef.ID}, []int64{f.tech})
	testutil.AssertStatus(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", f.vAnna.ID),
		limits([]int64{f.reviewDef.ID}, nil)), 200)
	testutil.AssertStatus(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", f.vAdmin.ID),
		limits([]int64{f.reviewDef.ID}, nil)), 200)
	got := get()
	if got.AnyStep || len(got.Steps) != 2 || len(got.Domains) != 1 {
		t.Fatalf("options: %+v", got)
	}
	if len(got.UncoveredSteps) != 1 || got.UncoveredSteps[0].Name != "Translation" || len(got.UncoveredDomains) != 0 {
		t.Fatalf("warning: %+v, want nobody for Translation only", got)
	}
	// An admin with any step covers Translation, until disabled.
	testutil.AssertStatus(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", f.vAdmin.ID),
		limits(nil, nil)), 200)
	if g := get(); len(g.UncoveredSteps) != 0 {
		t.Fatalf("an admin with any step covers Translation: %+v", g)
	}
	// Nor while on hold: someone on hold takes no task.
	f.exec(t, `UPDATE memberships SET work_status = 'on_hold' WHERE user_id = $1 AND tenant_id = $2`, f.vAdmin.ID, f.vendor.ID)
	if g := get(); len(g.UncoveredSteps) != 1 {
		t.Fatalf("an admin on hold still covers Translation: %+v", g)
	}
	f.exec(t, `UPDATE memberships SET work_status = 'active' WHERE user_id = $1 AND tenant_id = $2`, f.vAdmin.ID, f.vendor.ID)
	other := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "boss2@vendor.test", "pw", "admin")
	f.exec(t, `UPDATE memberships SET disabled_at = now() WHERE user_id = $1 AND tenant_id = $2`, f.vAdmin.ID, f.vendor.ID)
	testutil.AssertStatus(t, f.do(t, other, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", other.ID),
		limits([]int64{f.reviewDef.ID}, nil)), 200)
	rec := f.do(t, other, f.vendor, "admin", "GET", "/api/vendor-work/limit-options", nil)
	testutil.AssertStatus(t, rec, 200)
	var after struct{ Data assignlimit.Options }
	testutil.DecodeJSON(t, rec, &after)
	if len(after.Data.UncoveredSteps) != 1 {
		t.Fatalf("a disabled admin still covers Translation: %+v", after.Data)
	}

	// Only the vendor's admins read it.
	testutil.AssertStatus(t, f.do(t, f.vAnna, f.vendor, "linguist", "GET", "/api/vendor-work/limit-options", nil), 403)
}

// The client's Assign menu: who may take the tasks, a vendor org with
// nobody for the pair still qualified, and another org's task a 404.
func TestIntegrationLimits_AssignCandidates(t *testing.T) {
	f := newFx(t)
	f.exec(t, `UPDATE jobs SET target_language = 'fr' WHERE id = $1`, f.manualJob.ID)
	rec := f.asOwner(t, "GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.manualReview), nil)
	testutil.AssertStatus(t, rec, 200)
	var got struct {
		Data struct {
			Members []struct {
				ID        int64                `json:"id"`
				Qualified bool                 `json:"qualified"`
				Reasons   []assignlimit.Reason `json:"reasons"`
			} `json:"members"`
			VendorOrgs []struct {
				ID        int64                `json:"id"`
				Qualified bool                 `json:"qualified"`
				Reasons   []assignlimit.Reason `json:"reasons"`
			} `json:"vendor_orgs"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	qualified := map[int64]bool{}
	for _, m := range got.Data.Members {
		qualified[m.ID] = m.Qualified
	}
	if !qualified[f.pm.ID] || qualified[f.anna.ID] || qualified[f.bob.ID] {
		t.Fatalf("members: %+v", got.Data.Members)
	}
	if len(got.Data.VendorOrgs) != 1 || !got.Data.VendorOrgs[0].Qualified ||
		len(got.Data.VendorOrgs[0].Reasons) != 1 || got.Data.VendorOrgs[0].Reasons[0].Text != "nobody for en→fr" {
		t.Fatalf("vendor: %+v", got.Data.VendorOrgs)
	}

	// A step's default: judged on the step lists alone.
	f.setMember(t, f.anna, []int64{f.translationDef.ID}, nil)
	rec = f.asOwner(t, "GET", fmt.Sprintf("/api/assign-candidates?step_definition_id=%d", f.reviewDef.ID), nil)
	testutil.AssertStatus(t, rec, 200)
	testutil.DecodeJSON(t, rec, &got)
	for _, m := range got.Data.Members {
		if want := m.ID != f.anna.ID; m.Qualified != want {
			t.Fatalf("member %d qualified %v for a Review default", m.ID, m.Qualified)
		}
	}

	// A disabled member gets no work, so neither list offers them.
	f.exec(t, `UPDATE memberships SET disabled_at = now() WHERE user_id = $1 AND tenant_id = $2`, f.pm.ID, f.client.ID)
	for _, path := range []string{
		fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.manualReview),
		fmt.Sprintf("/api/assign-candidates?step_definition_id=%d", f.reviewDef.ID),
	} {
		rec = f.asOwner(t, "GET", path, nil)
		testutil.AssertStatus(t, rec, 200)
		got.Data.Members = nil
		testutil.DecodeJSON(t, rec, &got)
		if len(got.Data.Members) == 0 {
			t.Fatalf("%s: no members at all", path)
		}
		for _, m := range got.Data.Members {
			if m.ID == f.pm.ID {
				t.Fatalf("%s offers the disabled member", path)
			}
		}
	}

	otherOwner := testutil.SeedUserWithRole(t, f.q, f.other.ID, "owner@other.test", "pw", "owner")
	testutil.AssertStatus(t, f.do(t, otherOwner, f.other, "owner", "GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.webReview), nil), 404)
	testutil.AssertStatus(t, f.do(t, otherOwner, f.other, "owner", "GET", fmt.Sprintf("/api/assign-candidates?step_definition_id=%d", f.reviewDef.ID), nil), 404)
	testutil.AssertStatus(t, f.do(t, f.anna, f.client, "linguist", "GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.webReview), nil), 403)
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
