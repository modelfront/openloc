package appstore_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// On a server we host and share, creating an organization starts no trial:
// the organization is locked until its owner or admin starts it.
func TestIntegrationAppStore_SignupTrialWaitsForTheClick(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	mail := &fakeMailer{}
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"}, false, mail)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	me := func(token string) map[string]any {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/me", nil, token)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct{ Data map[string]any }
		testutil.DecodeJSON(t, rec, &out)
		return out.Data
	}

	body := createOrg(t, router, q, "owner@acme.example")
	owner := body["token"].(string)
	if body["status"] != "pending" || body["trial_waiting"] != true || len(store.signups) != 0 {
		t.Fatalf("creating the organization: %v, %d trials asked for", body, len(store.signups))
	}
	acme := tenantByDomain(t, q, "acme.example")
	if m := me(owner); m["org_pending"] != true || m["trial_waiting"] != true {
		t.Fatalf("/me before the trial: %v", m)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, router, "GET", "/api/projects", nil, owner), http.StatusForbidden)

	// A coworker reads whom to ask, not that the organization is under review.
	coworker := testutil.IdentityJWT(testutil.SeedIdentity(t, q, "new@acme.example").ID)
	if m := me(coworker); m["signup_blocked"] != "domain_trial_waiting" {
		t.Fatalf("/me of a coworker: %v", m)
	}

	// Who may not start it: a person with no organization open, a member
	// below admin, an operator viewing the organization, another
	// organization's owner.
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@acme.example", "pw", "project_manager")
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@acme.example", "pw", "admin")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.example", "pw", "owner")
	operator, err := auth.GenerateImpersonationToken(auth.Session{}, admin.ID, acme.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]struct {
		token string
		want  int
	}{
		"no organization":    {coworker, http.StatusForbidden},
		"project manager":    {testutil.TestJWTWithRole(pm.ID, acme.ID, "project_manager"), http.StatusForbidden},
		"operator":           {operator, http.StatusForbidden},
		"other organization": {testutil.TestJWTWithRole(otherOwner.ID, other.ID, "owner"), http.StatusConflict},
	} {
		if rec := startSignupTrial(t, router, c.token); rec.Code != c.want {
			t.Errorf("start by %s: %d %s, want %d", who, rec.Code, rec.Body, c.want)
		}
	}
	if len(store.signups) != 0 {
		t.Fatalf("a refused start asked the Store: %+v", store.signups)
	}

	// A platform admin cannot approve it past its trial: with no Store answer
	// it would work with no end date and no limits.
	ops := testutil.IdentityJWT(testutil.SeedIdentity(t, q, "ops@example.com").ID)
	setStatus := func(id int64, status string) *httptest.ResponseRecorder {
		t.Helper()
		return testutil.DoRequestWithRawToken(t, router, "POST", fmt.Sprintf("/api/platform/orgs/%d/status", id), map[string]string{"status": status}, ops)
	}
	if rec := setStatus(acme.ID, "approved"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "trial_not_started") {
		t.Fatalf("approve before the trial started: %d %s", rec.Code, rec.Body)
	}
	if got := tenantStatusByID(t, q, acme.ID); got != "pending" {
		t.Fatalf("status after the refused approval = %q, want pending", got)
	}

	// The Store is down: the trial still waits, and the click works later.
	store.signupFails = http.StatusServiceUnavailable
	if rec := startSignupTrial(t, router, owner); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "store_trial_not_started") {
		t.Fatalf("start with the Store down: %d %s", rec.Code, rec.Body)
	}
	if m := me(owner); m["trial_waiting"] != true {
		t.Fatalf("/me after a failed start: %v", m)
	}
	store.signupFails = 0
	asked := len(store.signups)
	testutil.AssertStatus(t, startSignupTrial(t, router, testutil.TestJWTWithRole(admin.ID, acme.ID, "admin")), http.StatusOK)
	if len(store.signups) != asked+1 {
		t.Fatalf("the click asked the Store %d times, want once", len(store.signups)-asked)
	}
	if s := store.signups[asked]; s.EmailDomain != "acme.example" || s.Company != acme.Name || s.Waiting || len(s.Papers) != len(testPapers) {
		t.Fatalf("the trial asked for = %+v", s)
	}
	if m := me(owner); m["org_pending"] == true || m["trial_waiting"] == true {
		t.Fatalf("/me after the start: %v", m)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, router, "GET", "/api/projects", nil, owner), http.StatusOK)
	testutil.AssertStatus(t, startSignupTrial(t, router, owner), http.StatusConflict)

	// A company that had its trial: after the click it waits for approval, and
	// the operators are told, also when the person leaves during the click.
	store.signupRefuse = storeapi.ErrTrialUsed
	used := createOrg(t, router, q, "owner@usedco.example")["token"].(string)
	if len(mail.sent) != 0 {
		t.Fatalf("emails with nothing to approve: %+v", mail.sent)
	}
	if m := me(used); m["shared_access"] != nil {
		t.Fatalf("a refusal before the click: %v", m)
	}
	left, leave := context.WithCancel(testutil.Ctx())
	store.onSignup = leave
	req := httptest.NewRequest("POST", "/api/auth/start-trial", nil).WithContext(left)
	req.Header.Set("Authorization", "Bearer "+used)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	store.onSignup = nil
	m := me(used)
	access, _ := m["shared_access"].(map[string]any)
	if m["org_pending"] != true || m["trial_waiting"] == true || access["state"] != auth.SharedStateTrialRefused {
		t.Fatalf("/me after a refused start: %v", m)
	}
	if len(mail.sent) != 1 || !mail.sentTo("ops@example.com", "pending approval") {
		t.Fatalf("the operators' email after a refused start: %+v", mail.sent)
	}

	// A refused trial waits for the operators, who may approve it.
	usedID := tenantByDomain(t, q, "usedco.example").ID
	testutil.AssertStatus(t, setStatus(usedID, "approved"), http.StatusOK)
	testutil.Exec(t, pool, `UPDATE tenants SET status = 'pending' WHERE id = $1`, usedID)

	// The operators' list: what needs approval comes before a newer
	// organization whose trial waits for its owner.
	createOrg(t, router, q, "owner@newest.example")
	rec = testutil.DoRequestWithRawToken(t, router, "GET", "/api/platform/orgs", nil, ops)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct {
		Data []struct {
			TenantID     int64 `json:"tenant_id"`
			TrialWaiting bool  `json:"trial_waiting"`
		}
	}
	testutil.DecodeJSON(t, rec, &list)
	newest := tenantByDomain(t, q, "newest.example").ID
	if first := list.Data[0]; first.TenantID != usedID || first.TrialWaiting {
		t.Errorf("first in the operators' list: %+v", first)
	}
	for _, o := range list.Data {
		if o.TrialWaiting != (o.TenantID == newest) {
			t.Errorf("organization %d: trial_waiting %v", o.TenantID, o.TrialWaiting)
		}
	}

	// A started trial approves the organization of a person who left, too.
	store.signupRefuse = ""
	if out, err := svc.StartSignupTrial(left, newest); err != nil || !out.Started || tenantStatusByID(t, q, newest) != "approved" {
		t.Errorf("start by a person who left: %+v, %v, status %q", out, err, tenantStatusByID(t, q, newest))
	}
}
