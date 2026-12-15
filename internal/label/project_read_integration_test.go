package label_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Another tenant's project id reads back none of its picks: GET filters the
// picks by the caller's tenant. The owner's own read is the positive control.
func TestIntegrationProjectLabelsReadIsTenantScoped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenantA := testutil.SeedTenant(t, q, "TenantA")
	tenantB := testutil.SeedTenant(t, q, "TenantB")
	ownerA := testutil.SeedUserWithRole(t, q, tenantA.ID, "ownerA@test.com", "pass", "owner")
	ownerB := testutil.SeedUserWithRole(t, q, tenantB.ID, "ownerB@test.com", "pass", "owner")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/labels", map[string]any{
		"name": "Country", "values": []string{"Germany"},
	}, ownerA.ID, tenantA.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created labelResp
	testutil.DecodeJSON(t, rec, &created)
	labelID, valueID := created.Data.ID, created.Data.Values[0].ID

	project := testutil.SeedProject(t, q, tenantA.ID, "A's project", "en", []string{"de"})
	path := fmt.Sprintf("/api/projects/%d/labels", project.ID)
	rec = testutil.DoRequestWithRole(t, router, "PUT", path, map[string]any{
		"labels": []map[string]int64{{"label_definition_id": labelID, "label_value_id": valueID}},
	}, ownerA.ID, tenantA.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	read := func(userID, tenantID int64) projectLabelsResp {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "GET", path, nil, userID, tenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out projectLabelsResp
		testutil.DecodeJSON(t, rec, &out)
		return out
	}
	if own := read(ownerA.ID, tenantA.ID); len(own.Data) != 1 || own.Data[0].LabelValueID != valueID {
		t.Fatalf("the owner's own picks = %+v, want the one pick", own.Data)
	}
	if foreign := read(ownerB.ID, tenantB.ID); len(foreign.Data) != 0 {
		t.Errorf("tenant B read tenant A's project picks: %+v", foreign.Data)
	}
}
