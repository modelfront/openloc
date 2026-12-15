package assignlimit_test

import (
	"fmt"
	"testing"

	"openloc/internal/testutil"
)

// A client linguist without the job's pair is refused, with the reason, and
// the task stays where it was; one with the pair takes it.
func TestIntegrationLimits_ClientPairBlocks(t *testing.T) {
	f := newFx(t)
	wantRefused(t, f.assign(t, f.website.ID, person(f.bob), f.webReview), "bob", "may not take Review on Website", "no en→de language pair")
	if u, _ := f.holder(t, f.webReview); u != 0 {
		t.Fatalf("refused task moved to %d", u)
	}
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
	if u, _ := f.holder(t, f.webReview); u != f.anna.ID {
		t.Fatalf("task with %d, want anna", u)
	}
	// The job's own route refuses the same way.
	wantRefused(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/assign", f.manualJob.ID), person(f.bob)), "no en→de language pair")
}

// A base language matches a regional one: en→de covers en→de-AT.
func TestIntegrationLimits_PairMatchesBaseLanguage(t *testing.T) {
	f := newFx(t)
	f.exec(t, `UPDATE jobs SET target_language = 'de-at' WHERE id = $1`, f.webJob.ID)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
}

// Owners, admins and project managers need no pair, but their steps and
// domains hold like anyone's.
func TestIntegrationLimits_ManagersExemptFromPairsOnly(t *testing.T) {
	f := newFx(t)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.pm), f.webReview), 200)

	f.setMember(t, f.admin, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.assign(t, f.manual.ID, person(f.admin), f.manualReview), "may not take Review on Manual", "Review is not among the allowed steps")

	f.setMember(t, f.pm, nil, []int64{f.legal})
	wantRefused(t, f.assign(t, f.website.ID, person(f.pm), f.webTranslation), "Technology is not among the allowed domains")
}

// A step list allows its steps only; an empty list (Any) allows every step.
func TestIntegrationLimits_Steps(t *testing.T) {
	f := newFx(t)
	f.setMember(t, f.anna, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), "Review is not among the allowed steps")
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webTranslation), 200)

	f.setMember(t, f.anna, nil, nil)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
}

// A domain list allows projects of its domains only; a project with no
// Domain fails every list that is not Any.
func TestIntegrationLimits_Domains(t *testing.T) {
	f := newFx(t)
	f.setMember(t, f.anna, nil, []int64{f.legal})
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), "Technology is not among the allowed domains")
	wantRefused(t, f.assign(t, f.manual.ID, person(f.anna), f.manualReview), "the project has no domain")

	f.setMember(t, f.anna, nil, []int64{f.tech})
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
	wantRefused(t, f.assign(t, f.manual.ID, person(f.anna), f.manualReview), "the project has no domain")

	f.setMember(t, f.anna, nil, nil)
	testutil.AssertStatus(t, f.assign(t, f.manual.ID, person(f.anna), f.manualReview), 200)
}

// A step with no definition in the library fails every step list that is
// not Any, and passes Any.
func TestIntegrationLimits_StepWithoutDefinition(t *testing.T) {
	f := newFx(t)
	f.exec(t, `UPDATE workflow_steps SET step_definition_id = NULL WHERE id = $1`, f.webReviewStep)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)

	f.setMember(t, f.anna, []int64{f.reviewDef.ID}, nil)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.owner), f.webReview), 200)
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), "the step is not in the step library")
}

// A soft-deleted step definition or Domain value does not count: a list left
// with only deleted entries reads as Any, in the check and in the Members
// list. A deleted definition also leaves its steps with no definition.
func TestIntegrationLimits_SoftDeletedEntries(t *testing.T) {
	f := newFx(t)
	f.setMember(t, f.anna, []int64{f.translationDef.ID}, []int64{f.legal})
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), "Review is not among the allowed steps")

	f.exec(t, `UPDATE step_definitions SET deleted_at = now() WHERE id = $1`, f.translationDef.ID)
	f.exec(t, `UPDATE label_values SET deleted_at = now() WHERE id = $1`, f.legal)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)

	var page struct {
		Data []struct {
			ID     int64 `json:"id"`
			Limits struct {
				Steps   []any `json:"steps"`
				Domains []any `json:"domains"`
			} `json:"limits"`
		} `json:"data"`
	}
	rec := f.asOwner(t, "GET", "/api/members/page", nil)
	testutil.AssertStatus(t, rec, 200)
	testutil.DecodeJSON(t, rec, &page)
	found := false
	for _, m := range page.Data {
		if m.ID == f.anna.ID {
			found = true
			if len(m.Limits.Steps) != 0 || len(m.Limits.Domains) != 0 {
				t.Fatalf("deleted entries still listed: %+v", m.Limits)
			}
		}
	}
	if !found {
		t.Fatal("anna not on the Members page")
	}

	// Another list that still holds a live step fails a step whose
	// definition is now deleted.
	f.setMember(t, f.anna, []int64{f.reviewDef.ID}, nil)
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webTranslation), "the step is not in the step library")
}

// A bulk assignment is all or nothing: one refused task refuses the request
// and no task moves.
func TestIntegrationLimits_BulkAllOrNothing(t *testing.T) {
	f := newFx(t)
	// Review is allowed, Translation is not.
	f.setMember(t, f.anna, []int64{f.reviewDef.ID}, []int64{f.tech})
	wantRefused(t, f.assign(t, f.website.ID, person(f.anna), f.webReview, f.webTranslation), "may not take Translation on Website")
	if u, _ := f.holder(t, f.webReview); u != 0 {
		t.Fatalf("the allowed task moved in a refused request: %d", u)
	}
	if u, _ := f.holder(t, f.webTranslation); u != f.owner.ID {
		t.Fatalf("the refused task moved: %d", u)
	}
}

// Limits apply to new assignments only: tasks already with someone stay when
// their limits change, and a request that changes nothing for them passes.
func TestIntegrationLimits_ExistingAssignmentsStay(t *testing.T) {
	f := newFx(t)
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
	f.setMember(t, f.anna, []int64{f.translationDef.ID}, nil)
	if u, _ := f.holder(t, f.webReview); u != f.anna.ID {
		t.Fatalf("a limit change moved the task to %d", u)
	}
	testutil.AssertStatus(t, f.assign(t, f.website.ID, person(f.anna), f.webReview), 200)
}

// A vendor org's steps and domains hold for the client's assignment; its
// pairs are no limit.
func TestIntegrationLimits_ClientToVendor(t *testing.T) {
	f := newFx(t)
	f.setVendor(t, []int64{f.reviewDef.ID}, []int64{f.tech})
	wantRefused(t, f.assign(t, f.website.ID, vendorOrg(f.vendor), f.webTranslation), "Vendor One may not take Translation on Website", "Translation is not among the allowed steps")
	wantRefused(t, f.assign(t, f.manual.ID, vendorOrg(f.vendor), f.manualReview), "the project has no domain")
	testutil.AssertStatus(t, f.assign(t, f.website.ID, vendorOrg(f.vendor), f.webReview), 200)
	if _, v := f.holder(t, f.webReview); v != f.vendor.ID {
		t.Fatalf("task with vendor %d", v)
	}

	// Nobody in the vendor has en→fr: still allowed.
	f.exec(t, `UPDATE jobs SET target_language = 'fr' WHERE id = $1`, f.manualJob.ID)
	f.setVendor(t, nil, nil)
	testutil.AssertStatus(t, f.assign(t, f.manual.ID, vendorOrg(f.vendor), f.manualReview), 200)
}

// The single-task routes refuse like the bulk one: a step to a person or a
// vendor org, a job's current step to a vendor org. Sending a task again to
// whoever holds it is no new assignment and passes.
func TestIntegrationLimits_SingleTaskRoutes(t *testing.T) {
	f := newFx(t)
	stepPath := func(jobID, taskID int64) string {
		return fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", jobID, taskID)
	}
	wantRefused(t, f.asOwner(t, "POST", stepPath(f.webJob.ID, f.webReview), person(f.bob)), "may not take Review on Website", "no en→de language pair")
	if u, _ := f.holder(t, f.webReview); u != 0 {
		t.Fatalf("refused step moved to %d", u)
	}

	f.setVendor(t, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.asOwner(t, "POST", stepPath(f.webJob.ID, f.webReview), vendorOrg(f.vendor)), "Vendor One may not take Review", "Review is not among the allowed steps")
	if _, v := f.holder(t, f.webReview); v != 0 {
		t.Fatalf("refused step moved to vendor %d", v)
	}

	f.setVendor(t, []int64{f.reviewDef.ID}, nil)
	wantRefused(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/assign", f.webJob.ID), vendorOrg(f.vendor)), "Vendor One may not take Translation", "Translation is not among the allowed steps")
	if u, v := f.holder(t, f.webTranslation); u != f.owner.ID || v != 0 {
		t.Fatalf("refused job moved to %d/%d", u, v)
	}

	// A vendor org that holds a task keeps it, and gets it again on either
	// route, after its limits stop allowing it: Manual Review by its step,
	// Manual Translation (the job's current step) by the project's domain.
	f.setVendor(t, nil, nil)
	testutil.AssertStatus(t, f.asOwner(t, "POST", stepPath(f.manualJob.ID, f.manualReview), vendorOrg(f.vendor)), 200)
	testutil.AssertStatus(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/assign", f.manualJob.ID), vendorOrg(f.vendor)), 200)
	f.setVendor(t, []int64{f.translationDef.ID}, []int64{f.legal})
	testutil.AssertStatus(t, f.asOwner(t, "POST", stepPath(f.manualJob.ID, f.manualReview), vendorOrg(f.vendor)), 200)
	testutil.AssertStatus(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/assign", f.manualJob.ID), vendorOrg(f.vendor)), 200)
	for _, task := range []int64{f.manualReview, f.manualTranslation} {
		if _, v := f.holder(t, task); v != f.vendor.ID {
			t.Fatalf("task %d with vendor %d, want the vendor org", task, v)
		}
	}

	// The owner holds Translation; limiting them leaves the task theirs, and
	// giving it to them again changes nothing.
	f.setMember(t, f.owner, []int64{f.reviewDef.ID}, nil)
	testutil.AssertStatus(t, f.asOwner(t, "POST", stepPath(f.webJob.ID, f.webTranslation), person(f.owner)), 200)
	testutil.AssertStatus(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/assign", f.webJob.ID), person(f.owner)), 200)
}
