package assignlimit_test

import (
	"fmt"
	"reflect"
	"testing"

	"openloc/internal/assignrank"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// ranked is a candidate as either picker's route returns it.
type ranked struct {
	ID        int64               `json:"id"`
	Qualified bool                `json:"qualified"`
	Signals   *assignrank.Signals `json:"signals"`
	Match     []string            `json:"match"`
}

func ids(rows []ranked) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func find(t *testing.T, rows []ranked, u db.User) ranked {
	t.Helper()
	for _, r := range rows {
		if r.ID == u.ID {
			return r
		}
	}
	t.Fatalf("%s is not listed", u.Email)
	return ranked{}
}

func (f *fx) linguist(t *testing.T, tenant db.Tenant, email string, pair ...string) db.User {
	t.Helper()
	u := testutil.SeedUserWithRole(t, f.q, tenant.ID, email, "pw", "linguist")
	if len(pair) == 2 {
		testutil.SeedLanguagePair(t, f.q, tenant.ID, u.ID, pair[0], pair[1])
	}
	return u
}

func (f *fx) giveTo(t *testing.T, u db.User, taskID int64) {
	t.Helper()
	f.exec(t, `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2`, u.ID, taskID)
}

// The client's Assign menu comes best match first. Sorted by name the people
// below read anna, cara, fay, gus: every rule of the order moves one of them.
func TestIntegrationRank_ClientCandidatesBestMatch(t *testing.T) {
	f := newFx(t)
	gus := f.linguist(t, f.client, "gus@client.test", "en", "de")
	f.setMember(t, gus, nil, []int64{f.tech})
	fay := f.linguist(t, f.client, "fay@client.test", "en", "de")
	cara := f.linguist(t, f.client, "cara@client.test", "en", "de-at")
	eve := testutil.SeedUserWithRole(t, f.q, f.client.ID, "eve@client.test", "pw", "requester")
	testutil.SeedLanguagePair(t, f.q, f.client.ID, eve.ID, "en", "de")
	// Anna works on one job now; the owner keeps the other.
	f.giveTo(t, f.anna, f.manualTranslation)
	// The project manager has the pair too, and no job.
	testutil.SeedLanguagePair(t, f.q, f.client.ID, f.pm.ID, "en", "de")
	// A job the vendor org gave Fay, as one of its own people, stays the
	// vendor's business: the client's count leaves it out.
	_, _, vendorHeld, _, _, _ := f.project(t, "Outsourced")
	f.exec(t, `UPDATE job_step_assignments SET vendor_tenant_id = $1, vendor_answer = 'accepted', assigned_to = $2 WHERE id = $3`,
		f.vendor.ID, fay.ID, vendorHeld)
	// A job Fay works on in another org is not load here.
	elsewhere := testutil.SeedProject(t, f.q, f.other.ID, "Elsewhere", "en", []string{"de"})
	file := testutil.SeedFile(t, f.q, elsewhere.ID, "elsewhere.txt", db.FileFormatTxt)
	testutil.SeedWorkflow(t, f.q, elsewhere.SettingsProfileID, testutil.SeedJob(t, f.q, file.ID, "de").ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &fay.ID, Status: "in_progress"})

	rec := f.asOwner(t, "GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.webReview), nil)
	testutil.AssertStatus(t, rec, 200)
	var got struct {
		Data struct {
			Members []ranked `json:"members"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	members := got.Data.Members

	want := []int64{
		gus.ID,     // the pair and the project's Domain
		fay.ID,     // the pair, no job
		f.anna.ID,  // the pair, one job
		f.pm.ID,    // the pair, no job, not a linguist
		cara.ID,    // the pair in another locale
		f.admin.ID, // no pairs set, no job
		f.owner.ID, // no pairs set, one job
		f.bob.ID,   // a linguist with no pair: refused
	}
	if !reflect.DeepEqual(ids(members), want) {
		t.Fatalf("order\n got %v\nwant %v\n%+v", ids(members), want, members)
	}
	if g := find(t, members, gus); !g.Qualified || g.Signals == nil || g.Signals.Pair != "exact" || g.Signals.Domain != "match" ||
		!reflect.DeepEqual(g.Match, []string{"en→de match", "Technology domain", "no active jobs"}) {
		t.Fatalf("gus: %+v %+v", g, g.Signals)
	}
	if a := find(t, members, f.anna); a.Signals.ActiveJobs != 1 || a.Signals.Domain != "unknown" {
		t.Fatalf("anna: %+v", a.Signals)
	}
	if fa := find(t, members, fay); fa.Signals.ActiveJobs != 0 {
		t.Fatalf("fay carries a vendor org's job or another org's: %+v", fa.Signals)
	}
	if c := find(t, members, cara); c.Signals.Pair != "sublanguage" {
		t.Fatalf("cara: %+v", c.Signals)
	}
	if o := find(t, members, f.owner); !o.Qualified || o.Signals.Pair != "unknown" || o.Signals.ActiveJobs != 1 || o.Match[0] != "no language pairs set" {
		t.Fatalf("owner: %+v %+v", o, o.Signals)
	}
	if b := find(t, members, f.bob); b.Qualified {
		t.Fatalf("bob has no pair and is offered: %+v", b)
	}

	// A customer takes no task: not offered, and refused on assign even with
	// the pair.
	wantRefused(t, f.assign(t, f.website.ID, person(eve), f.webReview), "customers take no tasks")
	if u, _ := f.holder(t, f.webReview); u != 0 {
		t.Fatalf("Review went to %d", u)
	}
	// Nor as a step's default, where no task is judged and nothing is ranked.
	rec = f.asOwner(t, "GET", fmt.Sprintf("/api/assign-candidates?step_definition_id=%d", f.reviewDef.ID), nil)
	testutil.AssertStatus(t, rec, 200)
	got.Data.Members = nil
	testutil.DecodeJSON(t, rec, &got)
	if len(got.Data.Members) != len(want) {
		t.Fatalf("a step's default offers %d people, want %d", len(got.Data.Members), len(want))
	}
	for _, m := range got.Data.Members {
		if m.ID == eve.ID || m.Signals != nil || m.Match != nil {
			t.Fatalf("a step's default: %+v", m)
		}
	}
}

// The vendor org's assign dialog comes in the same order, and counts only
// the jobs its people work on for the vendor.
func TestIntegrationRank_VendorCandidatesBestMatch(t *testing.T) {
	f := newFx(t)
	f.queue(t, f.webReview, f.manualTranslation)
	aaron := f.linguist(t, f.vendor, "aaron@vendor.test", "en", "de")
	ben := f.linguist(t, f.vendor, "ben@vendor.test", "en", "de-ch")
	zed := f.linguist(t, f.vendor, "zed@vendor.test")
	// Aaron works on one job for the vendor.
	f.giveTo(t, aaron, f.manualTranslation)
	// A task of the client's own in Anna's name is not the vendor's load.
	f.giveTo(t, f.vAnna, f.webTranslation)

	rec := f.do(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/candidates?task_ids=%d", f.webReview), nil)
	testutil.AssertStatus(t, rec, 200)
	var got struct {
		Data []ranked `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)

	want := []int64{
		f.vAnna.ID,  // the pair, no job
		aaron.ID,    // the pair, one job
		ben.ID,      // the pair in another locale
		f.vAdmin.ID, // no pairs set
		zed.ID,      // a linguist with no pair: refused
	}
	if !reflect.DeepEqual(ids(got.Data), want) {
		t.Fatalf("order\n got %v\nwant %v\n%+v", ids(got.Data), want, got.Data)
	}
	if a := find(t, got.Data, f.vAnna); a.Signals == nil || a.Signals.ActiveJobs != 0 || !reflect.DeepEqual(a.Match, []string{"en→de match", "no active jobs"}) {
		t.Fatalf("anna: %+v %+v", a, a.Signals)
	}
	if a := find(t, got.Data, aaron); a.Signals.ActiveJobs != 1 || a.Match[1] != "1 active job" {
		t.Fatalf("aaron: %+v %+v", a, a.Signals)
	}
	if z := find(t, got.Data, zed); z.Qualified {
		t.Fatalf("zed has no pair and is offered: %+v", z)
	}
}
