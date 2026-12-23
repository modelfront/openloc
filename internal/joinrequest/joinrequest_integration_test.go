package joinrequest_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/joinrequest"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const operator = "ops@platform.test"

// platformAndOrgAdmin is listed before operator: askNotified waits for the
// operator's email, the last send, so a second email to this address would
// already be in the outbox.
const platformAndOrgAdmin = "both@acme.test"

// fixture is an approved org on acme.test with an owner, an admin and a
// project manager, and another org whose admin must never see its requests.
type fixture struct {
	q                db.Querier
	org, other       db.Tenant
	owner, admin, pm db.User
	otherAdmin       db.User
}

func seed(t *testing.T, q db.Querier) fixture {
	t.Helper()
	f := fixture{q: q}
	f.org = testutil.SeedDomainTenant(t, q, "Acme", "acme.test", "approved")
	f.owner = testutil.SeedUser(t, q, f.org.ID, "owner@acme.test", "pass123")
	f.admin = testutil.SeedUserWithRole(t, q, f.org.ID, "admin@acme.test", "pass123", auth.RoleAdmin)
	f.pm = testutil.SeedUserWithRole(t, q, f.org.ID, "pm@acme.test", "pass123", auth.RoleProjectManager)
	f.other = testutil.SeedTenant(t, q, "Other")
	f.otherAdmin = testutil.SeedUserWithRole(t, q, f.other.ID, "admin@other.test", "pass123", auth.RoleAdmin)
	return f
}

func (f fixture) bells(t *testing.T, tenantID, userID int64) []db.Notification {
	t.Helper()
	rows, err := f.q.ListNotifications(context.Background(), db.ListNotificationsParams{UserID: userID, TenantID: tenantID, PageLimit: 50})
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	return rows
}

// waitBells waits for the notices, which go out after the answer.
func (f fixture) waitBells(t *testing.T, tenantID, userID int64, n int) []db.Notification {
	t.Helper()
	var rows []db.Notification
	testutil.WaitFor(t, func() bool { rows = f.bells(t, tenantID, userID); return len(rows) >= n }, fmt.Sprintf("%d bells for user %d", n, userID))
	return rows
}

func waitEmails(t *testing.T, outbox *notification.Outbox, to string, n int) []notification.OutboxEmail {
	t.Helper()
	var got []notification.OutboxEmail
	testutil.WaitFor(t, func() bool { got = outbox.For(to); return len(got) >= n }, fmt.Sprintf("%d emails to %s", n, to))
	return got
}

func ask(t *testing.T, r http.Handler, user db.User) {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, r, http.MethodPost, "/api/auth/join-request", nil, testutil.IdentityJWT(user.ID))
	testutil.AssertStatus(t, rec, http.StatusNoContent)
}

// askNotified asks and waits until the notices of the request are done: the
// platform admin's email is the last thing they send, so the test never ends
// while they still write.
func askNotified(t *testing.T, r http.Handler, outbox *notification.Outbox, user db.User) {
	t.Helper()
	before := len(outbox.For(operator))
	ask(t, r, user)
	waitEmails(t, outbox, operator, before+1)
}

func list(t *testing.T, r http.Handler, as db.User, tenantID int64, role string) []joinrequest.JoinRequest {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, r, http.MethodGet, "/api/join-requests", nil, as.ID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	return testutil.DecodeData[[]joinrequest.JoinRequest](t, rec)
}

func me(t *testing.T, r http.Handler, user db.User) map[string]any {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, r, http.MethodGet, "/api/auth/me", nil, testutil.IdentityJWT(user.ID))
	testutil.AssertStatus(t, rec, http.StatusOK)
	return testutil.DecodeData[map[string]any](t, rec)
}

// TestIntegrationJoinRequest: a person whose domain has an org asks to join;
// its owners and admins get a bell and an email naming the person, the
// platform admins an email, and the Team list shows the request. Asking again
// within 24 hours tells nobody again.
func TestIntegrationJoinRequest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	person := testutil.SeedIdentity(t, q, "new@acme.test")

	askNotified(t, r, outbox, person)

	for _, u := range []db.User{f.owner, f.admin} {
		n := f.waitBells(t, f.org.ID, u.ID, 1)
		if len(n) != 1 || n[0].EventType != "join_requested" || n[0].ReferenceType != "join_request" ||
			n[0].LinkPath == nil || *n[0].LinkPath != joinrequest.TeamRequestsPath ||
			!strings.Contains(n[0].Subject, person.Email) {
			t.Fatalf("%s: want one join_requested bell naming %s, to the Team list; got %+v", u.Email, person.Email, n)
		}
		mail := waitEmails(t, outbox, u.Email, 1)
		// The link names the org: an admin of several orgs may be in another one.
		orgLink := fmt.Sprintf("/org/people?status=requests&amp;org=%d", f.org.ID)
		if len(mail) != 1 || !strings.Contains(mail[0].Subject, person.Email) || !strings.Contains(mail[0].Body, orgLink) {
			t.Errorf("%s: want one email naming %s that links to the org's Team list (%s), got %+v", u.Email, person.Email, orgLink, mail)
		}
	}
	if mail := waitEmails(t, outbox, operator, 1); len(mail) != 1 || !strings.Contains(mail[0].Subject, person.Email) || !strings.Contains(mail[0].Subject, "Acme") {
		t.Errorf("the platform admin's email = %+v, want one naming the person and the org", mail)
	}
	if n := f.bells(t, f.org.ID, f.pm.ID); len(n) != 0 {
		t.Errorf("a project manager got a bell: %+v", n)
	}
	if got := len(outbox.For(f.pm.Email)); got != 0 {
		t.Errorf("a project manager got %d emails", got)
	}
	if got := len(outbox.For(person.Email)); got != 0 {
		t.Errorf("the person got %d emails: the admins' addresses stay hidden", got)
	}

	if m := me(t, r, person); m["signup_blocked"] != "domain_taken" || m["join_requested_at"] == nil {
		t.Errorf("/me = %v, want domain_taken with join_requested_at", m)
	}

	// Asking again the same day files nothing and tells nobody.
	var asked, askedAgain time.Time
	if err := pool.QueryRow(context.Background(), `SELECT requested_at FROM org_join_requests WHERE user_id = $1`, person.ID).Scan(&asked); err != nil {
		t.Fatal(err)
	}
	ask(t, r, person)
	if err := pool.QueryRow(context.Background(), `SELECT requested_at FROM org_join_requests WHERE user_id = $1`, person.ID).Scan(&askedAgain); err != nil {
		t.Fatal(err)
	}
	if !askedAgain.Equal(asked) {
		t.Errorf("a second ask the same day renewed the request: %v → %v", asked, askedAgain)
	}
	if n := f.bells(t, f.org.ID, f.owner.ID); len(n) != 1 {
		t.Errorf("the owner has %d bells after a second ask, want 1", len(n))
	}
	if got := len(outbox.For(operator)); got != 1 {
		t.Errorf("the platform admin got %d emails after a second ask, want 1", got)
	}

	// Pins that another org's admin and a project manager see nothing.
	got := list(t, r, f.admin, f.org.ID, auth.RoleAdmin)
	if len(got) != 1 || got[0].Email != person.Email || got[0].UserID != person.ID {
		t.Fatalf("admin's list = %+v", got)
	}
	if other := list(t, r, f.otherAdmin, f.other.ID, auth.RoleAdmin); len(other) != 0 {
		t.Errorf("another org's admin sees %+v", other)
	}
	rec := testutil.DoRequestWithRole(t, r, http.MethodGet, "/api/join-requests", nil, f.pm.ID, f.org.ID, auth.RoleProjectManager)
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	// After a day, asking again tells them again.
	if _, err := pool.Exec(context.Background(), `UPDATE org_join_requests SET requested_at = now() - interval '25 hours'`); err != nil {
		t.Fatalf("age request: %v", err)
	}
	askNotified(t, r, outbox, person)
	if n := f.bells(t, f.org.ID, f.owner.ID); len(n) != 2 {
		t.Errorf("the owner has %d bells after asking again a day later, want 2", len(n))
	}
	if got := len(outbox.For(operator)); got != 2 {
		t.Errorf("the platform admin got %d emails after asking again a day later, want 2", got)
	}
}

// TestIntegrationJoinRequestOneEmailEach: a platform admin who is also an
// admin of the org gets one email, the admins' one with the invite link.
func TestIntegrationJoinRequestOneEmailEach(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{platformAndOrgAdmin, operator})
	f := seed(t, q)
	both := testutil.SeedUserWithRole(t, q, f.org.ID, platformAndOrgAdmin, "pass123", auth.RoleAdmin)
	askNotified(t, r, outbox, testutil.SeedIdentity(t, q, "new@acme.test"))
	waitEmails(t, outbox, f.owner.Email, 1)
	mail := outbox.For(both.Email)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, "Open join requests") {
		t.Fatalf("an org admin who is also a platform admin got %+v, want the one admin email", mail)
	}
}

// TestIntegrationJoinRequestPaged: the Team list pages the requests and
// searches them by email or name.
func TestIntegrationJoinRequestPaged(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	for i := range 3 {
		askNotified(t, r, outbox, testutil.SeedIdentity(t, q, fmt.Sprintf("p%d@acme.test", i)))
	}
	page := func(path string) map[string]any {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, r, http.MethodGet, path, nil, f.owner.ID, f.org.ID, auth.RoleOwner)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body map[string]any
		testutil.DecodeJSON(t, rec, &body)
		return body
	}
	first := page("/api/join-requests?limit=2")
	if data := first["data"].([]any); len(data) != 2 || first["has_more"] != true || first["total"] != float64(3) {
		t.Fatalf("first page = %v, want 2 of 3 with more", first)
	}
	second := page("/api/join-requests?limit=2&cursor=2")
	if data := second["data"].([]any); len(data) != 1 || second["has_more"] != false {
		t.Fatalf("second page = %v, want the last one", second)
	}
	found := page("/api/join-requests?q=P1%40")
	if data := found["data"].([]any); len(data) != 1 || data[0].(map[string]any)["email"] != "p1@acme.test" {
		t.Fatalf("search = %v, want p1@acme.test only", found)
	}
}

// TestIntegrationJoinRequestAnswered: inviting the person or dismissing the
// request takes it off the list; a dismissed person who asks again after a
// day is back. Only the org's own owners and admins may dismiss.
func TestIntegrationJoinRequestAnswered(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	invited := testutil.SeedIdentity(t, q, "invited@acme.test")
	dismissed := testutil.SeedIdentity(t, q, "dismissed@acme.test")
	askNotified(t, r, outbox, invited)
	askNotified(t, r, outbox, dismissed)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 2 {
		t.Fatalf("list = %+v, want 2", got)
	}

	rec := testutil.DoRequestWithRole(t, r, http.MethodPost, "/api/invites", map[string]string{"email": invited.Email, "role": auth.RoleLinguist}, f.owner.ID, f.org.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	got := list(t, r, f.owner, f.org.ID, auth.RoleOwner)
	if len(got) != 1 || got[0].Email != dismissed.Email {
		t.Fatalf("after the invite, list = %+v, want only %s", got, dismissed.Email)
	}

	path := fmt.Sprintf("/api/join-requests/%d", got[0].ID)
	rec = testutil.DoRequestWithRole(t, r, http.MethodDelete, path, nil, f.otherAdmin.ID, f.other.ID, auth.RoleAdmin)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	rec = testutil.DoRequestWithRole(t, r, http.MethodDelete, path, nil, f.pm.ID, f.org.ID, auth.RoleProjectManager)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	rec = testutil.DoRequestWithRole(t, r, http.MethodDelete, path, nil, f.admin.ID, f.org.ID, auth.RoleAdmin)
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 0 {
		t.Fatalf("after dismiss, list = %+v", got)
	}
	rec = testutil.DoRequestWithRole(t, r, http.MethodDelete, path, nil, f.admin.ID, f.org.ID, auth.RoleAdmin)
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	// A dismiss is not told: the person still reads that they asked.
	if m := me(t, r, dismissed); m["join_requested_at"] == nil {
		t.Errorf("/me after dismiss = %v, want join_requested_at", m)
	}
	// Asked again after a day, the dismissed request is open again.
	if _, err := pool.Exec(context.Background(), `UPDATE org_join_requests SET requested_at = now() - interval '25 hours' WHERE user_id = $1`, dismissed.ID); err != nil {
		t.Fatalf("age request: %v", err)
	}
	askNotified(t, r, outbox, dismissed)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 || got[0].Email != dismissed.Email {
		t.Fatalf("after asking again, list = %+v, want %s", got, dismissed.Email)
	}
}

// TestIntegrationJoinRequestClosedByJoining: joining the org deletes the
// request, so a member removed later has no old request in the list and may
// ask again.
func TestIntegrationJoinRequestClosedByJoining(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	person := testutil.SeedIdentity(t, q, "joiner@acme.test")
	askNotified(t, r, outbox, person)
	f.waitBells(t, f.org.ID, f.owner.ID, 1)

	testutil.SeedMembership(t, q, person.ID, f.org.ID, auth.RoleLinguist)
	rec := testutil.DoRequestWithRole(t, r, http.MethodDelete, fmt.Sprintf("/api/members/%d", person.ID), nil, f.owner.ID, f.org.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusNoContent)

	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 0 {
		t.Fatalf("a removed member's old request is back: %+v", got)
	}
	if n := f.bells(t, f.org.ID, f.owner.ID); len(n) != 0 {
		t.Errorf("the owner keeps %d notices of an answered request", len(n))
	}
	if m := me(t, r, person); m["join_requested_at"] != nil {
		t.Errorf("/me = %v, want no join_requested_at after joining", m)
	}
	askNotified(t, r, outbox, person)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 {
		t.Fatalf("asking again after removal, list = %+v, want 1", got)
	}
}

// TestIntegrationJoinRequestRefused: a request needs an active org on the
// person's own domain that they are not in yet.
func TestIntegrationJoinRequestRefused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	r, _ := apptest.NewTestRouterWithNotifications(pool, nil, nil)
	f := seed(t, q)

	testutil.SeedDomainTenant(t, q, "Off", "off.test", "suspended")

	for _, c := range []struct {
		email  string
		member bool
		status int
		code   string
	}{
		{"someone@gmail.com", false, http.StatusNotFound, "no_org"},
		{"someone@nobody.test", false, http.StatusNotFound, "no_org"},
		{"someone@off.test", false, http.StatusConflict, "org_inactive"},
		{"member@acme.test", true, http.StatusConflict, "already_member"},
	} {
		t.Run(c.email, func(t *testing.T) {
			u := testutil.SeedIdentity(t, q, c.email)
			if c.member {
				testutil.SeedMembership(t, q, u.ID, f.org.ID, auth.RoleLinguist)
			}
			rec := testutil.DoRequestWithRawToken(t, r, http.MethodPost, "/api/auth/join-request", nil, testutil.IdentityJWT(u.ID))
			testutil.AssertStatus(t, rec, c.status)
			if body := rec.Body.String(); !strings.Contains(body, `"`+c.code+`"`) {
				t.Errorf("body %s lacks code %s", body, c.code)
			}
		})
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM org_join_requests`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("%d requests filed by refused calls", n)
	}
}

// TestIntegrationJoinRequestPendingOrg: an org whose creator has not started
// its trial yet takes requests too. Its owner's email says to invite once the
// org is active, with no link to a Team list it cannot open yet, and the
// request is in the list once the org is approved.
func TestIntegrationJoinRequestPendingOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	if _, err := q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: f.org.ID, Status: "pending"}); err != nil {
		t.Fatalf("set status: %v", err)
	}
	person := testutil.SeedIdentity(t, q, "new@acme.test")
	askNotified(t, r, outbox, person)
	mail := waitEmails(t, outbox, f.owner.Email, 1)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, "is not active yet") || strings.Contains(mail[0].Body, joinrequest.TeamRequestsPath) {
		t.Errorf("the pending org's owner email = %+v, want 'not active yet' and no Team list link", mail)
	}

	if _, err := q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: f.org.ID, Status: "approved"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 || got[0].Email != person.Email {
		t.Fatalf("after approval, list = %+v, want %s", got, person.Email)
	}
}

// TestIntegrationJoinRequestReadOnlyOrg: an org whose trial ended takes the
// request like any other and its admins read it; answering it is a write, so
// it waits until the org buys managed hosting.
func TestIntegrationJoinRequestReadOnlyOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	if _, err := pool.Exec(context.Background(), `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'expired')`, f.org.ID); err != nil {
		t.Fatal(err)
	}
	person := testutil.SeedIdentity(t, q, "new@acme.test")
	askNotified(t, r, outbox, person)
	waitEmails(t, outbox, f.owner.Email, 1)
	got := list(t, r, f.owner, f.org.ID, auth.RoleOwner)
	if len(got) != 1 {
		t.Fatalf("list = %+v, want the request", got)
	}
	rec := testutil.DoRequestWithRole(t, r, http.MethodDelete, fmt.Sprintf("/api/join-requests/%d", got[0].ID), nil, f.owner.ID, f.org.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), "org_read_only") {
		t.Errorf("dismiss in a read-only org = %s, want org_read_only", rec.Body.String())
	}
}

// TestIntegrationJoinRequestErase: erasing the person removes their request
// and the admins' notices, which name them.
func TestIntegrationJoinRequestErase(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	person := testutil.SeedIdentity(t, q, "gone@acme.test")
	askNotified(t, r, outbox, person)
	f.waitBells(t, f.org.ID, f.owner.ID, 1)
	if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, person.ID); err != nil {
		t.Fatalf("erase: %v", err)
	}
	if n := f.bells(t, f.org.ID, f.owner.ID); len(n) != 0 {
		t.Errorf("the owner keeps %d notices naming an erased person", len(n))
	}
}

// TestIntegrationPortalRequest: a person asks for the portal: the owners and
// admins hear of it in the portal's words, the platform admins do not, and the
// Team list says what is asked. Each kind tells the admins once a day, however
// often the person goes from one to the other.
func TestIntegrationPortalRequest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r, outbox := apptest.NewTestRouterWithNotifications(pool, nil, []string{operator})
	f := seed(t, q)
	person := testutil.SeedIdentity(t, q, "new@acme.test")
	askPortal := func() {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, r, http.MethodPost, "/api/auth/portal/request", nil, testutil.IdentityJWT(person.ID))
		testutil.AssertStatus(t, rec, http.StatusNoContent)
	}

	askPortal()
	// f.admin's email is the last notice of a portal request.
	mail := waitEmails(t, outbox, f.admin.Email, 1)
	if !strings.Contains(mail[0].Subject, "translation portal of Acme") || !strings.Contains(mail[0].Subject, person.Email) {
		t.Errorf("subject = %q, want the person and the portal", mail[0].Subject)
	}
	if n := f.waitBells(t, f.org.ID, f.owner.ID, 1); !strings.Contains(n[0].Subject, "translation portal") {
		t.Errorf("bell = %q, want the portal named", n[0].Subject)
	}
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 || got[0].Kind != auth.JoinKindPortal {
		t.Fatalf("list = %+v, want one portal request", got)
	}
	if m := me(t, r, person); m["portal_requested_at"] == nil || m["join_requested_at"] != nil {
		t.Errorf("/me = %v, want only portal_requested_at", m)
	}

	// Asking for the team the same day is news.
	askNotified(t, r, outbox, person)
	waitEmails(t, outbox, f.admin.Email, 2)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 || got[0].Kind != auth.JoinKindTeam {
		t.Fatalf("list = %+v, want the one request, now for the team", got)
	}
	if m := me(t, r, person); m["portal_requested_at"] == nil || m["join_requested_at"] == nil {
		t.Errorf("/me = %v, want both times", m)
	}
	if got := len(outbox.For(operator)); got != 1 {
		t.Errorf("the platform admin got %d emails, want 1: the team request's", got)
	}

	// Going back and forth is not: the row stays as it is.
	row := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(context.Background(), "SELECT concat_ws(' ', kind, requested_at, other_kind_requested_at) FROM org_join_requests WHERE user_id = $1", person.ID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := row()
	askPortal()
	if after := row(); after != before {
		t.Errorf("asking for the portal again the same day changed the request from %q to %q", before, after)
	}
	ask(t, r, person)
	if after := row(); after != before {
		t.Errorf("asking for the team again the same day changed the request from %q to %q", before, after)
	}
	if got := len(outbox.For(f.admin.Email)); got != 2 {
		t.Errorf("the admin got %d emails, want 2", got)
	}

	// A day later the portal request is news again.
	if _, err := pool.Exec(context.Background(), `UPDATE org_join_requests SET requested_at = now() - interval '26 hours', other_kind_requested_at = now() - interval '27 hours'`); err != nil {
		t.Fatal(err)
	}
	askPortal()
	waitEmails(t, outbox, f.admin.Email, 3)
	if got := list(t, r, f.owner, f.org.ID, auth.RoleOwner); len(got) != 1 || got[0].Kind != auth.JoinKindPortal {
		t.Errorf("list = %+v, want the portal request", got)
	}
}
