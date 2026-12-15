package assignlimit_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// storedLimits counts the rows a person or a vendor org has, in every org.
func (f *fx) storedLimits(t *testing.T, column string, id int64) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), fmt.Sprintf(
		`SELECT (SELECT count(*) FROM assignee_step_limits WHERE %[1]s = $1) + (SELECT count(*) FROM assignee_domain_limits WHERE %[1]s = $1)`, column), id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A step definition or a Domain value of another org is refused, on a
// client member, a vendor org and a vendor admin's write alike; nothing is
// stored.
func TestIntegrationLimits_CrossTenantValuesRefused(t *testing.T) {
	f := newFx(t)
	member := fmt.Sprintf("/api/members/%d/limits", f.anna.ID)
	vendor := fmt.Sprintf("/api/vendor-orgs/%d/limits", f.vendor.ID)
	wantRefused(t, f.asOwner(t, "PUT", member, limits([]int64{f.otherDef}, nil)), "step_definition_ids")
	wantRefused(t, f.asOwner(t, "PUT", member, limits(nil, []int64{f.otherValue})), "domain_value_ids")
	wantRefused(t, f.asOwner(t, "PUT", vendor, limits([]int64{f.otherDef}, nil)), "step_definition_ids")
	wantRefused(t, f.asOwner(t, "PUT", vendor, limits(nil, []int64{f.otherValue})), "domain_value_ids")

	vMember := fmt.Sprintf("/api/members/%d/limits", f.vAnna.ID)
	wantRefused(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", vMember, limits([]int64{f.otherDef}, nil)), "step_definition_ids")
	wantRefused(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", vMember, limits(nil, []int64{f.otherValue})), "domain_value_ids")

	// A step a person cannot work, and a value of another label, are refused
	// too.
	wantRefused(t, f.asOwner(t, "PUT", member, limits([]int64{f.aiDef.ID}, nil)), "step_definition_ids")
	region := f.domainValue(t, f.labelOf(t, "Region"), "EU")
	wantRefused(t, f.asOwner(t, "PUT", member, limits(nil, []int64{region})), "domain_value_ids")

	if n := f.storedLimits(t, "user_id", f.anna.ID) + f.storedLimits(t, "user_id", f.vAnna.ID) + f.storedLimits(t, "vendor_tenant_id", f.vendor.ID); n != 0 {
		t.Fatalf("%d rows stored by refused writes", n)
	}
}

// labelOf seeds an ordinary label of the client.
func (f *fx) labelOf(t *testing.T, name string) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(),
		`INSERT INTO label_definitions (tenant_id, name) VALUES ($1, $2) RETURNING id`, f.client.ID, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// The member and the vendor org must be the caller's: another org's member
// or another client's vendor org is a 404, and nothing is stored.
func TestIntegrationLimits_TargetsMustBeOwn(t *testing.T) {
	f := newFx(t)
	otherOwner := testutil.SeedUserWithRole(t, f.q, f.other.ID, "owner@other.test", "pw", "owner")
	rec := f.do(t, otherOwner, f.other, "owner", "PUT", fmt.Sprintf("/api/members/%d/limits", f.anna.ID), limits(nil, nil))
	testutil.AssertStatus(t, rec, 404)
	rec = f.do(t, otherOwner, f.other, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/limits", f.vendor.ID), limits([]int64{f.otherDef}, nil))
	testutil.AssertStatus(t, rec, 404)
	if n := f.storedLimits(t, "vendor_tenant_id", f.vendor.ID); n != 0 {
		t.Fatalf("another client wrote %d rows on the vendor", n)
	}
}

// The vendor admin picks only from what the client allowed on the vendor
// org; while the client set none, from the client's whole library.
func TestIntegrationLimits_VendorAdminWithinVendorLimits(t *testing.T) {
	f := newFx(t)
	path := fmt.Sprintf("/api/members/%d/limits", f.vAnna.ID)
	asVAdmin := func(body any) int {
		return f.do(t, f.vAdmin, f.vendor, "admin", "PUT", path, body).Code
	}
	if code := asVAdmin(limits([]int64{f.translationDef.ID}, []int64{f.legal})); code != 200 {
		t.Fatalf("any-vendor write: %d", code)
	}

	f.setVendor(t, []int64{f.reviewDef.ID}, []int64{f.tech})
	wantRefused(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", path, limits([]int64{f.translationDef.ID}, nil)),
		"Translation is not among the steps your client allows")
	wantRefused(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", path, limits(nil, []int64{f.legal})),
		"Legal is not among the domains your client allows")
	if code := asVAdmin(limits([]int64{f.reviewDef.ID}, []int64{f.tech})); code != 200 {
		t.Fatalf("allowed write: %d", code)
	}
	if n := f.storedLimits(t, "user_id", f.vAnna.ID); n != 2 {
		t.Fatalf("vAnna has %d rows, want 2", n)
	}
	// A vendor linguist may not write limits at all.
	testutil.AssertStatus(t, f.do(t, f.vAnna, f.vendor, "linguist", "PUT", path, limits(nil, nil)), 403)
}

// The Vendors list and the client's Assign menu read the vendor org's own
// limits, never its members': a vendor member limited to Legal leaves the
// vendor org at any domain on the client's side.
func TestIntegrationLimits_ClientSeesOnlyTheVendorOrgsLimits(t *testing.T) {
	f := newFx(t)
	f.setVendor(t, []int64{f.reviewDef.ID}, nil)
	testutil.AssertStatus(t, f.do(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/limits", f.vAnna.ID),
		limits([]int64{f.reviewDef.ID}, []int64{f.legal})), 200)

	var vendors struct {
		Data []struct {
			ID     int64      `json:"id"`
			Limits limitsView `json:"limits"`
		} `json:"data"`
	}
	rec := f.asOwner(t, "GET", "/api/vendor-orgs", nil)
	testutil.AssertStatus(t, rec, 200)
	testutil.DecodeJSON(t, rec, &vendors)
	if len(vendors.Data) != 1 || len(vendors.Data[0].Limits.Steps) != 1 || vendors.Data[0].Limits.Steps[0].Name != "Review" ||
		len(vendors.Data[0].Limits.Domains) != 0 {
		t.Fatalf("vendor list limits: %+v, want Review and any domain", vendors.Data)
	}
	if strings.Contains(rec.Body.String(), "Legal") {
		t.Fatalf("the Vendors list carries a vendor member's domain: %s", rec.Body.String())
	}

	// Website is Technology: the vendor org may take its Review.
	var cands struct {
		Data struct {
			VendorOrgs []struct {
				ID        int64 `json:"id"`
				Qualified bool  `json:"qualified"`
			} `json:"vendor_orgs"`
		} `json:"data"`
	}
	rec = f.asOwner(t, "GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", f.webReview), nil)
	testutil.AssertStatus(t, rec, 200)
	testutil.DecodeJSON(t, rec, &cands)
	if len(cands.Data.VendorOrgs) != 1 || !cands.Data.VendorOrgs[0].Qualified {
		t.Fatalf("vendor candidates: %+v, want the vendor org open for a Technology Review", cands.Data.VendorOrgs)
	}
}

// limitsView is a limits object as the API returns it.
type limitsView struct {
	Steps []struct {
		ID   int64
		Name string
	} `json:"steps"`
	Domains []struct {
		ID   int64
		Name string
	} `json:"domains"`
}

// The Members banner lists linguists with no language pair, and nobody else.
func TestIntegrationLimits_LinguistsWithoutPairs(t *testing.T) {
	f := newFx(t)
	type page struct {
		Data struct {
			Total   int64 `json:"total"`
			Members []struct {
				ID int64 `json:"id"`
			} `json:"members"`
		} `json:"data"`
	}
	get := func() page {
		t.Helper()
		var got page
		rec := f.asOwner(t, "GET", "/api/members/without-pairs", nil)
		testutil.AssertStatus(t, rec, 200)
		testutil.DecodeJSON(t, rec, &got)
		return got
	}
	if got := get(); got.Data.Total != 1 || len(got.Data.Members) != 1 || got.Data.Members[0].ID != f.bob.ID {
		t.Fatalf("without pairs: %+v, want bob only", got.Data)
	}
	// Past ten, the count goes on and the names stop.
	for i := 0; i < 11; i++ {
		testutil.SeedUserWithRole(t, f.q, f.client.ID, fmt.Sprintf("nopair-%02d@client.test", i), "pw", "linguist")
	}
	if got := get(); got.Data.Total != 12 || len(got.Data.Members) != 10 {
		t.Fatalf("without pairs: total %d, %d names; want 12 and 10", got.Data.Total, len(got.Data.Members))
	}
}
