package metrics_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/metrics"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// A vendor's people never show to the client by name: a step the vendor
// worked, and the edits its member made, count under the vendor org, by the
// person dimension and by its filter.
func TestIntegrationMetricsShowVendorWorkAsTheVendor(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	member := testutil.SeedUserWithRole(t, f.q, vendor.ID, "member@vendor.test", "pass", "linguist")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET name = 'Vera Vendor' WHERE id = $1`, member.ID); err != nil {
		t.Fatal(err)
	}

	job := testutil.SeedJob(t, f.q, f.fileA.ID, "de")
	step := testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Vendor step", StepType: "human", Assignee: &member.ID})[0]
	now := time.Now()
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
		SET status = 'completed', vendor_tenant_id = $2, started_at = $3, completed_at = $4 WHERE id = $1`,
		step, vendor.ID, now.Add(-3*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	seg := testutil.SeedSegment(t, f.q, f.fileA.ID, "vendor segment", 50)
	setWords(t, f.pool, seg.ID, 4)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", "needs_review")
	editMs, editDist, text := int64(6000), int32(3), "Hallo"
	if _, err := f.q.InsertTranslationHistory(ctx, db.InsertTranslationHistoryParams{
		TranslationID: tr.ID, Kind: "human", Text: &text, CreatedBy: &member.ID,
		EditingTimeMs: &editMs, EditDistance: &editDist, JobStepAssignmentID: &step, Details: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}

	for _, measure := range []string{"step_turnaround", "words_per_hour", "post_edit_effort", "words_processed"} {
		people := map[string]bool{}
		for _, row := range f.run(t, f.tenantA.ID, metrics.Request{Measure: measure, Dimensions: []string{"user"}}).Rows {
			name, _ := row["user"].(string)
			people[name] = true
		}
		if people["Vera Vendor"] || !people["Vendor One"] {
			t.Errorf("%s by person: %v, want the vendor's work under Vendor One and no vendor person", measure, people)
		}
		filtered := f.run(t, f.tenantA.ID, metrics.Request{Measure: measure, Filters: map[string]string{"user": "Vera Vendor"}})
		for _, row := range filtered.Rows {
			for _, k := range []string{"words", "events", "segments", "on_time", "late", "no_deadline"} {
				if v, ok := row[k]; ok && v != nil && asInt64(t, v) != 0 {
					t.Errorf("%s filtered to the vendor's person: %s = %v, want nothing", measure, k, v)
				}
			}
		}
	}
}

// A vendor member's edit on a step the vendor does not hold is still the
// vendor's: being one of the client's vendor members, and not the client's,
// marks it.
func TestIntegrationMetricsVendorMemberOffTheVendorsStep(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	member := namedUser(t, f, vendor.ID, "member@vendor.test", "Vera Vendor")
	job := testutil.SeedJob(t, f.q, f.fileA.ID, "de")
	step := testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Client step", StepType: "human", Status: "in_progress"})[0]
	vendorEdit(t, f, ctx, 51, member.ID, step)

	words := wordsByUser(t, f)
	if _, named := words["Vera Vendor"]; named || words["Vendor One"] != 2 {
		t.Errorf("by person: %v, want the edit under Vendor One", words)
	}
	for _, row := range f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_processed", Filters: map[string]string{"user": "Vera Vendor"}}).Rows {
		if asInt64(t, row["words"]) != 0 {
			t.Errorf("filtered to the vendor's member: %+v, want nothing", row)
		}
	}
}

// Whether an edit is the vendor's is decided when it is written. A client
// person's edits stay theirs when the task goes to a vendor later; a person in
// both orgs keeps their in-house work, and their work on the vendor's task is
// the vendor's; a vendor's edits stay the vendor's after a take-back and the
// member leaving, and never name the member after the vendor org is gone.
func TestIntegrationMetricsVendorMarkIsDecidedOnWrite(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	member := namedUser(t, f, vendor.ID, "member@vendor.test", "Vera Vendor")
	client := namedUser(t, f, f.tenantA.ID, "cleo@client.test", "Cleo Client")
	both := namedUser(t, f, f.tenantA.ID, "both@client.test", "Bo Both")
	testutil.SeedMembership(t, f.q, both.ID, vendor.ID, "linguist")
	job := testutil.SeedJob(t, f.q, f.fileA.ID, "de")
	step := testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Shared step", StepType: "human", Status: "in_progress"})[0]
	setVendor := func(vendorID *int64) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, vendorID, step); err != nil {
			t.Fatal(err)
		}
	}

	// In house, then the task goes to the vendor and both its people edit.
	vendorEdit(t, f, ctx, 60, client.ID, step)
	vendorEdit(t, f, ctx, 61, both.ID, step)
	setVendor(&vendor.ID)
	vendorEdit(t, f, ctx, 62, member.ID, step)
	vendorEdit(t, f, ctx, 63, both.ID, step)

	want := map[string]int64{"Cleo Client": 2, "Bo Both": 2, "Vendor One": 4}
	check := func(when string) {
		t.Helper()
		got := wordsByUser(t, f)
		for name, n := range want {
			if got[name] != n {
				t.Errorf("%s: %s has %d words, want %d (all: %v)", when, name, got[name], n, got)
			}
		}
		if _, named := got["Vera Vendor"]; named {
			t.Errorf("%s: the vendor's member is named: %v", when, got)
		}
	}
	check("while the vendor holds the task")

	// The client takes the task back and the member leaves the vendor.
	setVendor(nil)
	if _, err := f.pool.Exec(ctx, `DELETE FROM memberships WHERE user_id = $1 AND tenant_id = $2`, member.ID, vendor.ID); err != nil {
		t.Fatal(err)
	}
	check("after the take-back and the member leaving")

	// The vendor org is deleted: its work shows with no name, never its people.
	if _, err := f.pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, vendor.ID); err != nil {
		t.Fatal(err)
	}
	got := wordsByUser(t, f)
	if _, named := got["Vera Vendor"]; named || got["Cleo Client"] != 2 {
		t.Errorf("after the vendor org is gone: %v, want no vendor person", got)
	}
}

// A completed step a vendor's member did never names them, also after the
// vendor org is deleted the way an org is deleted.
func TestIntegrationMetricsVendorStepAfterVendorDelete(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	member := namedUser(t, f, vendor.ID, "member@vendor.test", "Vera Vendor")
	job := testutil.SeedJob(t, f.q, f.fileA.ID, "de")
	step := testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Vendor step", StepType: "human", Assignee: &member.ID})[0]
	now := time.Now()
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
		SET status = 'completed', vendor_tenant_id = $2, started_at = $3, completed_at = $4 WHERE id = $1`,
		step, vendor.ID, now.Add(-3*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.MarkTenantDeleting(ctx, vendor.ID); err != nil {
		t.Fatal(err)
	}
	if err := tenantdelete.New(f.pool, nil, nil).Delete(ctx, vendor.ID); err != nil {
		t.Fatalf("delete the vendor org: %v", err)
	}
	for _, row := range f.run(t, f.tenantA.ID, metrics.Request{Measure: "step_turnaround", Dimensions: []string{"user"}}).Rows {
		if row["user"] == "Vera Vendor" {
			t.Errorf("step turnaround names the deleted vendor's member: %+v", row)
		}
	}
}

func namedUser(t *testing.T, f *metricsFixture, tenantID int64, email, name string) db.User {
	t.Helper()
	u := testutil.SeedUserWithRole(t, f.q, tenantID, email, "pass", "linguist")
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET name = $1 WHERE id = $2`, name, u.ID); err != nil {
		t.Fatal(err)
	}
	u.Name = name
	return u
}

// vendorEdit writes a timed human edit of a new 2-word segment by user on step.
func vendorEdit(t *testing.T, f *metricsFixture, ctx context.Context, pos int32, by, step int64) {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, f.fileA.ID, "edit segment", pos)
	setWords(t, f.pool, seg.ID, 2)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", "needs_review")
	ms, text, dist := int64(4000), "Hallo", int32(3)
	if _, err := f.q.InsertTranslationHistory(ctx, db.InsertTranslationHistoryParams{
		TranslationID: tr.ID, Kind: "human", Text: &text, CreatedBy: &by,
		EditingTimeMs: &ms, EditDistance: &dist, JobStepAssignmentID: &step, Details: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}
}

// wordsByUser is post-editing volume words by person.
func wordsByUser(t *testing.T, f *metricsFixture) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, row := range f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_processed", Dimensions: []string{"user"}}).Rows {
		name, _ := row["user"].(string)
		out[name] += asInt64(t, row["words"])
	}
	return out
}

// A vendor org reads its own work in its client's projects, its people by
// name: never the client's own work, never another vendor's, and none of the
// client's customers, labels or engines.
func TestIntegrationMetricsVendorScopeReadsOnlyItsOwnPeople(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	other := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor Two")
	vera := namedUser(t, f, vendor.ID, "vera@vendor.test", "Vera Vendor")
	otto := namedUser(t, f, other.ID, "otto@other.test", "Otto Other")
	cleo := namedUser(t, f, f.tenantA.ID, "cleo@client.test", "Cleo Client")
	job := testutil.SeedJob(t, f.q, f.fileA.ID, "de")
	steps := testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &vera.ID},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Assignee: &otto.ID},
		testutil.WorkflowStepSpec{Name: "Final", StepType: "human", Assignee: &cleo.ID})
	now := time.Now()
	for i, vendorID := range []*int64{&vendor.ID, &other.ID, nil} {
		if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
			SET status = 'completed', vendor_tenant_id = $2, started_at = $3, completed_at = $4 WHERE id = $1`,
			steps[i], vendorID, now.Add(-3*time.Hour), now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	vendorEdit(t, f, ctx, 70, vera.ID, steps[0])
	vendorEdit(t, f, ctx, 71, otto.ID, steps[1])
	vendorEdit(t, f, ctx, 72, cleo.ID, steps[2])

	scope := metrics.Scope{TenantID: f.tenantA.ID, VendorID: vendor.ID}
	runIn := func(req metrics.Request) (*metrics.Result, error) {
		req.From, req.To = now.AddDate(0, 0, -1), now.AddDate(0, 0, 1)
		return scope.Run(ctx, f.pool, req)
	}
	for _, measure := range []string{"words_processed", "editing_time", "words_per_hour", "post_edit_effort", "step_turnaround"} {
		res, err := runIn(metrics.Request{Measure: measure, Dimensions: []string{"user"}})
		if err != nil {
			t.Fatalf("%s: %v", measure, err)
		}
		var people []string
		for _, row := range res.Rows {
			people = append(people, row["user"].(string))
		}
		if want := []string{"Vera Vendor"}; !slices.Equal(people, want) {
			t.Errorf("%s by person: %v, want %v", measure, people, want)
		}
	}
	res, err := runIn(metrics.Request{Measure: "words_processed", Filters: map[string]string{"user": "Cleo Client"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || asInt64(t, res.Rows[0]["words"]) != 0 {
		t.Errorf("filtered to the client's person: %+v, want nothing", res.Rows)
	}

	// The same scope under another client reads nothing.
	foreign := metrics.Scope{TenantID: f.tenantB.ID, VendorID: vendor.ID}
	res, err = foreign.Run(ctx, f.pool, metrics.Request{Measure: "words_processed", From: now.AddDate(0, 0, -1), To: now.AddDate(0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || asInt64(t, res.Rows[0]["words"]) != 0 {
		t.Errorf("the vendor under another org: %+v, want nothing", res.Rows)
	}

	for name, req := range map[string]metrics.Request{
		"a client measure":       {Measure: "mt_engine_usage"},
		"source volume":          {Measure: "source_volume"},
		"AI spend":               {Measure: "ai_token_usage"},
		"the customer dimension": {Measure: "words_processed", Dimensions: []string{"customer"}},
		"the customer filter":    {Measure: "words_processed", Filters: map[string]string{"customer": "Acme"}},
		"a label dimension":      {Measure: "words_processed", Dimensions: []string{"label:1"}},
		"a label filter":         {Measure: "words_processed", Filters: map[string]string{"label:1": "x"}},
	} {
		if _, err := runIn(req); !errors.Is(err, metrics.ErrValidation) {
			t.Errorf("%s for a vendor: err %v, want a validation error", name, err)
		}
	}
}
