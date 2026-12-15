// The date and time format: the organization's default is owner/admin only
// and stays in its own organization; a person's own choice follows them into
// every organization and wins over the default; the server refuses values the
// app does not offer, time zone names included.
package datetimeformat_test

import (
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type format struct {
	DateFormat *string `json:"date_format"`
	TimeFormat *string `json:"time_format"`
	TimeZone   *string `json:"time_zone"`
}

type resp struct {
	Data struct {
		Org       format `json:"org"`
		User      format `json:"user"`
		Effective format `json:"effective"`
	} `json:"data"`
}

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func get(t *testing.T, router http.Handler, userID, tenantID int64, role string) resp {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/datetime-format", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var r resp
	testutil.DecodeJSON(t, rec, &r)
	return r
}

func TestIntegrationDateTimeFormat(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	orgA := testutil.SeedTenant(t, q, "Org A")
	orgB := testutil.SeedTenant(t, q, "Org B")
	owner := testutil.SeedUserWithRole(t, q, orgA.ID, "owner@test.com", "pass", "owner")
	manager := testutil.SeedUserWithRole(t, q, orgA.ID, "pm@test.com", "pass", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, orgA.ID, "ling@test.com", "pass", "linguist")
	testutil.SeedMembership(t, q, linguist.ID, orgB.ID, "linguist")
	ownerB := testutil.SeedUserWithRole(t, q, orgB.ID, "ownerb@test.com", "pass", "owner")

	// A new organization and person follow the browser.
	r := get(t, router, linguist.ID, orgA.ID, "linguist")
	if str(r.Data.Org.DateFormat) != "auto" || str(r.Data.Org.TimeFormat) != "auto" ||
		r.Data.User.DateFormat != nil || r.Data.User.TimeFormat != nil ||
		str(r.Data.Effective.DateFormat) != "auto" || str(r.Data.Effective.TimeFormat) != "auto" ||
		str(r.Data.Org.TimeZone) != "auto" || r.Data.User.TimeZone != nil || str(r.Data.Effective.TimeZone) != "auto" {
		t.Fatalf("defaults: %+v", r.Data)
	}

	// Only owner/admin set the organization's default.
	orgBody := map[string]string{"date_format": "dmy", "time_format": "24h", "time_zone": "Asia/Dubai"}
	for _, who := range []struct {
		id   int64
		role string
	}{{manager.ID, "project_manager"}, {linguist.ID, "linguist"}} {
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/org/datetime-format", orgBody, who.id, orgA.ID, who.role)
		testutil.AssertStatus(t, rec, http.StatusForbidden)
	}
	if r := get(t, router, owner.ID, orgA.ID, "owner"); str(r.Data.Org.DateFormat) != "auto" || str(r.Data.Org.TimeZone) != "auto" {
		t.Fatalf("a refused write changed the default: %+v", r.Data.Org)
	}
	rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/org/datetime-format", orgBody, owner.ID, orgA.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	// Every member of org A now gets the default; org B keeps its own.
	r = get(t, router, linguist.ID, orgA.ID, "linguist")
	if str(r.Data.Effective.DateFormat) != "dmy" || str(r.Data.Effective.TimeFormat) != "24h" || str(r.Data.Effective.TimeZone) != "Asia/Dubai" {
		t.Fatalf("org default not applied: %+v", r.Data)
	}
	if r := get(t, router, ownerB.ID, orgB.ID, "owner"); str(r.Data.Org.DateFormat) != "auto" || str(r.Data.Org.TimeFormat) != "auto" || str(r.Data.Org.TimeZone) != "auto" {
		t.Fatalf("org A's default leaked into org B: %+v", r.Data.Org)
	}

	// A person's own clock and zone win; the date still follows the organization.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": nil, "time_format": "12h", "time_zone": "America/New_York"}, linguist.ID, orgA.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &r)
	if str(r.Data.Effective.DateFormat) != "dmy" || str(r.Data.Effective.TimeFormat) != "12h" || str(r.Data.Effective.TimeZone) != "America/New_York" {
		t.Fatalf("own choice not applied: %+v", r.Data)
	}
	// It follows them into org B, and stays theirs alone.
	if r := get(t, router, linguist.ID, orgB.ID, "linguist"); str(r.Data.Effective.TimeFormat) != "12h" || str(r.Data.Effective.DateFormat) != "auto" ||
		str(r.Data.Effective.TimeZone) != "America/New_York" {
		t.Fatalf("own choice did not follow into org B: %+v", r.Data)
	}
	if r := get(t, router, manager.ID, orgA.ID, "project_manager"); str(r.Data.Effective.TimeFormat) != "24h" || r.Data.User.TimeFormat != nil ||
		str(r.Data.Effective.TimeZone) != "Asia/Dubai" || r.Data.User.TimeZone != nil {
		t.Fatalf("the linguist's choice leaked to a colleague: %+v", r.Data)
	}

	// Clearing it follows the organization again.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": nil, "time_format": nil, "time_zone": nil}, linguist.ID, orgA.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := get(t, router, linguist.ID, orgA.ID, "linguist"); str(r.Data.Effective.TimeFormat) != "24h" || r.Data.User.TimeFormat != nil ||
		str(r.Data.Effective.TimeZone) != "Asia/Dubai" || r.Data.User.TimeZone != nil {
		t.Fatalf("clearing did not follow the organization: %+v", r.Data)
	}

	// A body without time_zone keeps the stored zone, on both routes: a page
	// that knows only the date and clock never clears it.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": nil, "time_format": nil, "time_zone": "Asia/Tokyo"}, linguist.ID, orgA.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": "ymd", "time_format": nil}, linguist.ID, orgA.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := get(t, router, linguist.ID, orgA.ID, "linguist"); str(r.Data.User.TimeZone) != "Asia/Tokyo" || str(r.Data.User.DateFormat) != "ymd" {
		t.Fatalf("a body without time_zone changed the person's zone: %+v", r.Data.User)
	}
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/org/datetime-format",
		map[string]any{"date_format": "dmy", "time_format": "24h"}, owner.ID, orgA.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := get(t, router, owner.ID, orgA.ID, "owner"); str(r.Data.Org.TimeZone) != "Asia/Dubai" {
		t.Fatalf("a body without time_zone changed the organization's zone: %+v", r.Data.Org)
	}
	// An explicit null on the person's route follows the organization.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": nil, "time_format": nil, "time_zone": nil}, linguist.ID, orgA.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := get(t, router, linguist.ID, orgA.ID, "linguist"); r.Data.User.TimeZone != nil || str(r.Data.Effective.TimeZone) != "Asia/Dubai" {
		t.Fatalf("an explicit null does not follow the organization: %+v", r.Data)
	}

	// Values the app does not offer are refused, and change nothing.
	for _, b := range []map[string]any{
		{"date_format": "dd.mm.yyyy", "time_format": "24h", "time_zone": "auto"},
		{"date_format": "dmy", "time_format": "13h", "time_zone": "auto"},
		{"date_format": "", "time_format": "24h", "time_zone": "auto"},
		{"date_format": "dmy", "time_zone": "auto"},
		{"date_format": "dmy", "time_format": "24h", "time_zone": nil},
		{"date_format": "dmy", "time_format": "24h", "time_zone": ""},
		{"date_format": "dmy", "time_format": "24h", "time_zone": "Local"},
		{"date_format": "dmy", "time_format": "24h", "time_zone": "Mars/Olympus_Mons"},
		{"date_format": "dmy", "time_format": "24h", "time_zone": "GMT+4"},
	} {
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/org/datetime-format", b, owner.ID, orgA.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	for _, b := range []map[string]any{
		{"date_format": "yyyy", "time_format": nil},
		{"date_format": nil, "time_format": "am"},
		{"date_format": nil, "time_format": nil, "time_zone": "Mars/Olympus_Mons"},
		{"date_format": nil, "time_format": nil, "time_zone": ""},
		{"date_format": nil, "time_format": nil, "time_zone": "../../etc/passwd"},
	} {
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/datetime-format/me", b, linguist.ID, orgA.ID, "linguist")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	r = get(t, router, linguist.ID, orgA.ID, "linguist")
	if str(r.Data.Org.DateFormat) != "dmy" || str(r.Data.Org.TimeFormat) != "24h" || str(r.Data.Org.TimeZone) != "Asia/Dubai" ||
		r.Data.User.DateFormat != nil || r.Data.User.TimeFormat != nil || r.Data.User.TimeZone != nil {
		t.Fatalf("a refused write changed something: %+v", r.Data)
	}
}

// An operator logged in as an organization can't save their own choice: the
// session's user is the operator, not the person whose settings they see.
func TestIntegrationDateTimeFormatMeRefusedWhileImpersonating(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	home := testutil.SeedTenant(t, q, "OperatorHome")
	operator := testutil.SeedUser(t, q, home.ID, "operator@test.com", "pass123")
	customer := testutil.SeedTenant(t, q, "CustomerCorp")

	token, err := auth.GenerateImpersonationToken(auth.Session{}, operator.ID, customer.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("impersonation token: %v", err)
	}
	rec := testutil.DoRequestWithRawToken(t, router, "PUT", "/api/datetime-format/me",
		map[string]any{"date_format": "ymd", "time_format": "24h", "time_zone": "Asia/Tokyo"}, token)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if r := get(t, router, operator.ID, home.ID, "owner"); r.Data.User.DateFormat != nil || r.Data.User.TimeZone != nil {
		t.Fatalf("operator's own choice changed while impersonating: %+v", r.Data.User)
	}
}
