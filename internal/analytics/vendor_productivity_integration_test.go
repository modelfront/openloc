package analytics_test

import (
	"context"
	"testing"
	"time"

	"openloc/internal/analytics"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The productivity reports never name a vendor's people to the client. In a
// project's reports a vendor's work is one row under the vendor org, with no
// person; the org-wide report leaves it out. The client's own people keep
// their rows.
//
// Segments on the vendor's Translation step: 1 and 2 confirmed by the vendor's
// member (1 confirmed again by a second member), 4 only saved as a draft by
// the member (no history row), 5 confirmed by a person in both orgs. Segment 3
// is the owner's, on the client's Review step.
func TestIntegrationProductivityShowsTheVendorNotItsPeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client Org")
	owner := testutil.SeedUserWithRole(t, q, client.ID, "owner@client.test", "pass", "owner")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Vendor One")
	member := testutil.SeedUserWithRole(t, q, vendor.ID, "member@vendor.test", "pass", "linguist")
	second := testutil.SeedUserWithRole(t, q, vendor.ID, "second@vendor.test", "pass", "linguist")
	both := testutil.SeedUserWithRole(t, q, client.ID, "both@client.test", "pass", "linguist")
	testutil.SeedMembership(t, q, both.ID, vendor.ID, "linguist")
	for id, name := range map[int64]string{owner.ID: "Olga Owner", member.ID: "Vera Vendor", second.ID: "Sam Second", both.ID: "Bo Both"} {
		if _, err := pool.Exec(ctx, `UPDATE users SET name = $1 WHERE id = $2`, name, id); err != nil {
			t.Fatal(err)
		}
	}
	project := testutil.SeedProject(t, q, client.ID, "Handbook", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "handbook.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	steps := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &member.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Assignee: &owner.ID},
	)
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, vendor.ID, steps[0]); err != nil {
		t.Fatal(err)
	}
	segment := func(pos int32, lastEditor int64) int64 {
		t.Helper()
		seg := testutil.SeedSegment(t, q, file.ID, "a segment", pos)
		tr := testutil.SeedTranslation(t, q, seg.ID, "de", "approved")
		if _, err := pool.Exec(ctx, `UPDATE translations SET edited_by = $1, editing_time_ms = 3000, edit_distance = 2 WHERE id = $2`, lastEditor, tr.ID); err != nil {
			t.Fatal(err)
		}
		return tr.ID
	}
	confirm := func(translationID, by, step int64) {
		t.Helper()
		ms, text := int64(3000), "Hallo"
		if _, err := q.InsertTranslationHistory(ctx, db.InsertTranslationHistoryParams{
			TranslationID: translationID, Kind: "human", Text: &text, CreatedBy: &by,
			EditingTimeMs: &ms, JobStepAssignmentID: &step, Details: []byte("{}"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	first := segment(1, member.ID)
	confirm(first, member.ID, steps[0])
	confirm(first, second.ID, steps[0])
	confirm(segment(2, member.ID), member.ID, steps[0])
	confirm(segment(3, owner.ID), owner.ID, steps[1])
	segment(4, member.ID)
	confirm(segment(5, both.ID), both.ID, steps[0])
	// A client linguist's own work, written while they were the client's; they
	// later left the client for its vendor. It stays under their name.
	former := testutil.SeedUserWithRole(t, q, client.ID, "former@client.test", "pass", "linguist")
	if _, err := pool.Exec(ctx, `UPDATE users SET name = 'Fay Former' WHERE id = $1`, former.ID); err != nil {
		t.Fatal(err)
	}
	confirm(segment(6, former.ID), former.ID, steps[1])
	if _, err := pool.Exec(ctx, `DELETE FROM memberships WHERE user_id = $1 AND tenant_id = $2`, former.ID, client.ID); err != nil {
		t.Fatal(err)
	}
	testutil.SeedMembership(t, q, former.ID, vendor.ID, "linguist")
	// The person in both orgs keeps their own client work: a confirm on the
	// client's step and a draft.
	confirm(segment(7, both.ID), both.ID, steps[1])
	segment(8, both.ID)

	type row struct {
		person   bool
		segments int32
	}
	check := func(label string, got map[string]row, vendorSegments int32) {
		t.Helper()
		for _, name := range []string{"Vera Vendor", "Sam Second"} {
			if _, named := got[name]; named {
				t.Errorf("%s names %s, who worked for the vendor: %+v", label, name, got)
			}
		}
		if v := got["Vendor One"]; v.segments != vendorSegments || v.person {
			t.Errorf("%s: vendor row %+v, want Vendor One with %d segments and no person", label, v, vendorSegments)
		}
		if o := got["Olga Owner"]; o.segments != 1 || !o.person {
			t.Errorf("%s: owner row %+v, want 1 segment with the person", label, o)
		}
	}

	last, err := analytics.ProjectProductivity(ctx, q, client.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	lastRows := map[string]row{}
	for _, e := range last {
		r := lastRows[e.UserName]
		lastRows[e.UserName] = row{e.UserID != nil, r.segments + e.SegmentsEdited}
	}
	// 1, 2, the draft-only 4 and the both-orgs person's 5.
	check("the last-editor report", lastRows, 4)
	if b := lastRows["Bo Both"]; b.segments != 2 || !b.person {
		t.Errorf("the last-editor report: the both-orgs person's client work %+v, want 2 segments under their name", b)
	}
	if f := lastRows["Fay Former"]; f.segments != 1 || !f.person {
		t.Errorf("the last-editor report: the former client linguist's own work %+v, want it under their name", f)
	}

	bySteps, err := analytics.ProjectStepProductivity(ctx, q, client.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	stepRows := map[string]row{}
	for _, e := range bySteps {
		r := stepRows[e.UserName]
		stepRows[e.UserName] = row{e.UserID != nil, r.segments + e.SegmentsEdited}
	}
	// 1 once (two of the vendor's people confirmed it), 2 and 5; a draft
	// writes no history.
	check("the per-step report", stepRows, 3)

	org, err := analytics.OrgProductivity(ctx, q, client.ID, time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	orgRows, orgSegments := map[string]bool{}, map[string]int32{}
	for _, e := range org {
		orgRows[e.UserName] = true
		orgSegments[e.UserName] += e.SegmentsEdited
	}
	if orgRows["Vera Vendor"] || !orgRows["Olga Owner"] || orgSegments["Bo Both"] != 2 {
		t.Errorf("the org report: %v, want the owner, the both-orgs person's 2 client segments, and none of the vendor's work", orgSegments)
	}
}
