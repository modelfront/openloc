package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
)

const emailChangeOperator = "ops@platform.test"

var confirmLinkRE = regexp.MustCompile(`/confirm-email/([A-Za-z0-9_-]+)`)

// emailChangeEnv is a router with a captured mailbox and a platform operator.
type emailChangeEnv struct {
	pool   *pgxpool.Pool
	q      db.Querier
	router chi.Router
	mail   *fakeSender
}

func newEmailChangeEnv(t *testing.T) (emailChangeEnv, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	sender := &fakeSender{}
	return emailChangeEnv{pool: pool, q: q, router: newSignupRouter(pool, []string{emailChangeOperator}, sender), mail: sender}, cleanup
}

// request asks for a link to newEmail as userID and returns the status, the
// error code, and the raw token mailed to newEmail ("" when none was sent).
func (e emailChangeEnv) request(t *testing.T, userID int64, newEmail string) (int, string, string) {
	t.Helper()
	before := len(e.mail.sent)
	code, body := do(t, e.router, http.MethodPost, "/api/auth/email-change", testutil.IdentityJWT(userID), map[string]string{"email": newEmail})
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	for _, m := range e.mail.sent[before:] {
		if strings.EqualFold(m.To, strings.TrimSpace(newEmail)) {
			if match := confirmLinkRE.FindStringSubmatch(m.Body); match != nil {
				return code, errCode(body), match[1]
			}
		}
	}
	return code, errCode(body), ""
}

// confirm redeems a link and returns the status, error code and response.
func (e emailChangeEnv) confirm(t *testing.T, token string) (int, string, *httptest.ResponseRecorder) {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, e.router, http.MethodPost, "/api/auth/email-change/confirm", map[string]string{"token": token}, "")
	return rec.Code, errCodeFromBody(t, rec), rec
}

func (e emailChangeEnv) membership(t *testing.T, userID, tenantID int64) db.Membership {
	t.Helper()
	m, err := e.q.GetMembership(context.Background(), db.GetMembershipParams{UserID: userID, TenantID: tenantID})
	if err != nil {
		t.Fatalf("GetMembership: %v", err)
	}
	return m
}

func (e emailChangeEnv) email(t *testing.T, userID int64) string {
	t.Helper()
	u, err := e.q.GetUser(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return u.Email
}

// sentTo is who got a mail whose subject contains part, sorted.
func (e emailChangeEnv) sentTo(part string) []string {
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	var to []string
	for _, m := range e.mail.sent {
		if strings.Contains(m.Subject, part) {
			to = append(to, m.To)
		}
	}
	sort.Strings(to)
	return to
}

// waitSent waits until the mails whose subject contains part went to exactly
// want (in any order): the notices go out after the answer.
func (e emailChangeEnv) waitSent(t *testing.T, part string, want []string) {
	t.Helper()
	want = append([]string(nil), want...)
	sort.Strings(want)
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := e.sentTo(part)
		if strings.Join(got, ",") == strings.Join(want, ",") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("mails %q went to %v, want %v", part, got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func errCodeFromBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]any
	testutil.DecodeJSON(t, rec, &body)
	return errCode(body)
}

// The emailed link changes the address and turns the person's access off in
// every org they are in, keeping what the org knew; the old address and the
// people who may enable them are told; earlier sessions and connected apps
// end, and the browser that confirmed gets a fresh session.
func TestIntegrationEmailChange_LinkFlow(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	ctx := context.Background()

	a := testutil.SeedTenant(t, e.q, "Alpha Org")
	aOwner := testutil.SeedUserWithRole(t, e.q, a.ID, "owner@alpha.test", "pw", auth.RoleOwner)
	aManager := testutil.SeedUserWithRole(t, e.q, a.ID, "pm@alpha.test", "pw", auth.RoleProjectManager)
	b := testutil.SeedTenant(t, e.q, "Beta Org")
	bOwner := testutil.SeedUserWithRole(t, e.q, b.ID, "owner@beta.test", "pw", auth.RoleOwner)
	bAdmin := testutil.SeedUserWithRole(t, e.q, b.ID, "admin@beta.test", "pw", auth.RoleAdmin)
	me := testutil.SeedUserWithRole(t, e.q, a.ID, "me@old.test", "pw", auth.RoleLinguist)
	testutil.SeedMembership(t, e.q, me.ID, b.ID, auth.RoleAdmin)
	// A real name stays; only a name that is the old email follows the change.
	if _, err := e.q.UpdateUserProfile(ctx, db.UpdateUserProfileParams{ID: me.ID, Name: "Mia Old"}); err != nil {
		t.Fatal(err)
	}
	testutil.SeedOAuthToken(t, e.q, a.ID, me.ID, "read")
	oldSession, err := auth.GenerateIdentityTokenSince(auth.Session{At: time.Now().Add(-time.Minute)}, me.ID, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}

	code, body := do(t, e.router, http.MethodGet, "/api/auth/email-change", testutil.IdentityJWT(me.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("check = %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if n := len(data["orgs"].([]any)); n != 2 {
		t.Errorf("check orgs = %d, want 2", n)
	}
	if n := len(data["blocked"].([]any)); n != 0 {
		t.Errorf("check blocked = %d, want 0", n)
	}
	if data["link_available"] != true {
		t.Errorf("check link_available = %v, want true with a mail sender", data["link_available"])
	}

	status, _, token := e.request(t, me.ID, " Me@New.test ")
	if status != http.StatusAccepted || token == "" {
		t.Fatalf("request = %d, token %q", status, token)
	}
	if got := e.email(t, me.ID); got != "me@old.test" {
		t.Fatalf("email before the link = %q", got)
	}

	status, codeStr, rec := e.confirm(t, token)
	if status != http.StatusOK {
		t.Fatalf("confirm = %d %s", status, codeStr)
	}
	if got := e.email(t, me.ID); got != "me@new.test" {
		t.Errorf("email = %q, want me@new.test", got)
	}
	if u, err := e.q.GetUser(ctx, me.ID); err != nil || u.Name != "Mia Old" {
		t.Errorf("name = %q (%v), want Mia Old kept", u.Name, err)
	}
	for _, tenantID := range []int64{a.ID, b.ID} {
		m := e.membership(t, me.ID, tenantID)
		if !m.DisabledAt.Valid || m.DisabledReason == nil || *m.DisabledReason != auth.DisabledEmailChanged {
			t.Errorf("tenant %d: disabled %v reason %v, want email_changed", tenantID, m.DisabledAt.Valid, m.DisabledReason)
		}
		if m.PreviousEmail == nil || *m.PreviousEmail != "me@old.test" {
			t.Errorf("tenant %d: previous email %v", tenantID, m.PreviousEmail)
		}
	}
	if got := e.membership(t, aManager.ID, a.ID); got.DisabledAt.Valid {
		t.Error("a colleague was disabled too")
	}

	e.waitSent(t, "Your OpenLoc sign-in email was changed", []string{"me@old.test"})
	// Alpha: the owner may enable a linguist; Beta: the owner and the other
	// admin may enable an admin. A project manager may enable nobody.
	e.waitSent(t, "changed their email", []string{aOwner.Email, bAdmin.Email, bOwner.Email})

	if code, _ := do(t, e.router, http.MethodGet, "/api/auth/me", oldSession, nil); code != http.StatusUnauthorized {
		t.Errorf("a session from before the change = %d, want 401", code)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1 AND revoked_at IS NULL`, me.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d connected-app tokens still live", n)
	}
	fresh := cookieValue(rec, "openloc_token")
	if code, _ := do(t, e.router, http.MethodGet, "/api/auth/me", fresh, nil); code != http.StatusOK {
		t.Errorf("the confirming browser's new session = %d, want 200", code)
	}

	if status, codeStr, _ := e.confirm(t, token); status != http.StatusBadRequest || codeStr != "invalid_token" {
		t.Errorf("second use of the link = %d %s, want 400 invalid_token", status, codeStr)
	}
}

// A change is blocked while, in some org, nobody else could enable the
// person again: the only admin, an owner with no other owner, the only admin
// of a vendor org. Disabled or deactivated colleagues do not count. A
// membership already disabled blocks nothing.
func TestIntegrationEmailChange_BlockedWhileNobodyCouldEnable(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	ctx := context.Background()

	blocked := func(t *testing.T, userID int64) map[string]string {
		t.Helper()
		code, body := do(t, e.router, http.MethodGet, "/api/auth/email-change", testutil.IdentityJWT(userID), nil)
		if code != http.StatusOK {
			t.Fatalf("check = %d %v", code, body)
		}
		out := map[string]string{}
		for _, o := range body["data"].(map[string]any)["blocked"].([]any) {
			org := o.(map[string]any)
			out[org["name"].(string)] = org["needs"].(string)
		}
		return out
	}

	t.Run("an owner needs another owner, admins are not enough", func(t *testing.T) {
		org := testutil.SeedTenant(t, e.q, "Solo Owner Org")
		owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@solo.test", "pw", auth.RoleOwner)
		testutil.SeedUserWithRole(t, e.q, org.ID, "admin@solo.test", "pw", auth.RoleAdmin)
		if got := blocked(t, owner.ID); got["Solo Owner Org"] != auth.RoleOwner {
			t.Fatalf("blocked = %v, want Solo Owner Org needing an owner", got)
		}
		status, codeStr, token := e.request(t, owner.ID, "owner@elsewhere.test")
		if status != http.StatusConflict || codeStr != "email_change_blocked" || token != "" {
			t.Errorf("request = %d %s token %q, want 409 email_change_blocked and no mail", status, codeStr, token)
		}
		second := testutil.SeedUserWithRole(t, e.q, org.ID, "owner2@solo.test", "pw", auth.RoleOwner)
		if got := blocked(t, owner.ID); len(got) != 0 {
			t.Errorf("with a second owner, blocked = %v", got)
		}
		// A disabled second owner cannot enable anyone.
		if _, err := e.pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1`, second.ID); err != nil {
			t.Fatal(err)
		}
		if got := blocked(t, owner.ID); got["Solo Owner Org"] != auth.RoleOwner {
			t.Errorf("with the second owner disabled, blocked = %v", got)
		}
	})

	t.Run("the only admin needs another admin; a deactivated one does not count", func(t *testing.T) {
		org := testutil.SeedTenant(t, e.q, "Solo Admin Org")
		admin := testutil.SeedUserWithRole(t, e.q, org.ID, "admin@soloadmin.test", "pw", auth.RoleAdmin)
		testutil.SeedUserWithRole(t, e.q, org.ID, "lin@soloadmin.test", "pw", auth.RoleLinguist)
		gone := testutil.SeedUserWithRole(t, e.q, org.ID, "gone@soloadmin.test", "pw", auth.RoleOwner)
		if err := e.q.DeactivateUser(ctx, gone.ID); err != nil {
			t.Fatal(err)
		}
		if got := blocked(t, admin.ID); got["Solo Admin Org"] != auth.RoleAdmin {
			t.Fatalf("blocked = %v, want Solo Admin Org needing an admin", got)
		}
		testutil.SeedUserWithRole(t, e.q, org.ID, "admin2@soloadmin.test", "pw", auth.RoleAdmin)
		if got := blocked(t, admin.ID); len(got) != 0 {
			t.Errorf("with a second admin, blocked = %v", got)
		}
	})

	t.Run("the only admin of a vendor org", func(t *testing.T) {
		client := testutil.SeedTenant(t, e.q, "Vendor Client Org")
		testutil.SeedUserWithRole(t, e.q, client.ID, "owner@vclient.test", "pw", auth.RoleOwner)
		vendor := testutil.SeedVendorTenant(t, e.q, client.ID, "Solo Vendor Org")
		vAdmin := testutil.SeedIdentity(t, e.q, "admin@solovendor.test")
		testutil.SeedMembership(t, e.q, vAdmin.ID, vendor.ID, auth.RoleAdmin)
		if got := blocked(t, vAdmin.ID); got["Solo Vendor Org"] != auth.RoleAdmin {
			t.Fatalf("blocked = %v, want Solo Vendor Org needing an admin", got)
		}
		other := testutil.SeedIdentity(t, e.q, "admin2@solovendor.test")
		testutil.SeedMembership(t, e.q, other.ID, vendor.ID, auth.RoleAdmin)
		if got := blocked(t, vAdmin.ID); len(got) != 0 {
			t.Errorf("with a second vendor admin, blocked = %v", got)
		}
	})

	t.Run("a membership already disabled blocks nothing and keeps its reason", func(t *testing.T) {
		org := testutil.SeedTenant(t, e.q, "Already Off Org")
		owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@alreadyoff.test", "pw", auth.RoleOwner)
		if _, err := e.pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1`, owner.ID); err != nil {
			t.Fatal(err)
		}
		if got := blocked(t, owner.ID); len(got) != 0 {
			t.Fatalf("blocked = %v, want none", got)
		}
		_, _, token := e.request(t, owner.ID, "owner@stillOff.test")
		if status, codeStr, _ := e.confirm(t, token); status != http.StatusOK {
			t.Fatalf("confirm = %d %s", status, codeStr)
		}
		m := e.membership(t, owner.ID, org.ID)
		if m.DisabledReason == nil || *m.DisabledReason != "offboarded" || m.PreviousEmail != nil {
			t.Errorf("reason %v previous %v, want offboarded and none", m.DisabledReason, m.PreviousEmail)
		}
	})

	t.Run("the confirm checks again", func(t *testing.T) {
		org := testutil.SeedTenant(t, e.q, "Late Block Org")
		admin := testutil.SeedUserWithRole(t, e.q, org.ID, "admin@lateblock.test", "pw", auth.RoleAdmin)
		owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@lateblock.test", "pw", auth.RoleOwner)
		status, _, token := e.request(t, admin.ID, "admin@lateblock-new.test")
		if status != http.StatusAccepted {
			t.Fatalf("request = %d", status)
		}
		if _, err := e.pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1`, owner.ID); err != nil {
			t.Fatal(err)
		}
		if status, codeStr, _ := e.confirm(t, token); status != http.StatusConflict || codeStr != "email_change_blocked" {
			t.Errorf("confirm = %d %s, want 409 email_change_blocked", status, codeStr)
		}
		if got := e.email(t, admin.ID); got != "admin@lateblock.test" {
			t.Errorf("email = %q, want unchanged", got)
		}
		if e.membership(t, admin.ID, org.ID).DisabledAt.Valid {
			t.Error("the admin was disabled by a refused change")
		}
	})

	t.Run("the refusal says what to do in each org", func(t *testing.T) {
		owned := testutil.SeedTenant(t, e.q, "Message Owner Org")
		me := testutil.SeedUserWithRole(t, e.q, owned.ID, "me@message.test", "pw", auth.RoleOwner)
		testutil.SeedUserWithRole(t, e.q, owned.ID, "admin@message.test", "pw", auth.RoleAdmin)
		adminned := testutil.SeedTenant(t, e.q, "Message Admin Org")
		testutil.SeedMembership(t, e.q, me.ID, adminned.ID, auth.RoleAdmin)
		code, body := do(t, e.router, http.MethodPost, "/api/auth/email-change", testutil.IdentityJWT(me.ID), map[string]string{"email": "me@message-new.test"})
		if code != http.StatusConflict {
			t.Fatalf("request = %d %v, want 409", code, body)
		}
		errBody, _ := body["error"].(map[string]any)
		msg, _ := errBody["message"].(string)
		for _, want := range []string{
			"In Message Owner Org, make another member owner (Organization settings → People).",
			"In Message Admin Org, make another member admin (Organization settings → People).",
			"Otherwise nobody can turn your access back on after the change.",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("message = %q, want it to contain %q", msg, want)
			}
		}
	})
}

// Refusals: an invalid or unchanged address, an address of another account
// (found only at the confirm, by whoever holds the mailbox), a platform
// operator's address either way, and an operator logged in as an org.
func TestIntegrationEmailChange_Refusals(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()

	org := testutil.SeedTenant(t, e.q, "Refusal Org")
	owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@refusal.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "me@refusal.test", "pw", auth.RoleLinguist)
	ops := testutil.SeedIdentity(t, e.q, emailChangeOperator)

	for _, c := range []struct {
		name, email string
		want        int
	}{
		{"not an address", "not-an-email", http.StatusBadRequest},
		{"a display name", "Me <me@x.test>", http.StatusBadRequest},
		{"the current address", "ME@refusal.test", http.StatusBadRequest},
	} {
		if status, _, token := e.request(t, me.ID, c.email); status != c.want || token != "" {
			t.Errorf("%s: request = %d token %q, want %d and no mail", c.name, status, token, c.want)
		}
	}

	// A platform operator's address gets the answer any address gets, and no
	// mail: the request must not tell which addresses run the server.
	if status, _, token := e.request(t, me.ID, emailChangeOperator); status != http.StatusAccepted || token != "" {
		t.Errorf("a platform operator's address: request = %d token %q, want 202 and no mail", status, token)
	}

	if code, body := do(t, e.router, http.MethodGet, "/api/auth/email-change", testutil.IdentityJWT(ops.ID), nil); code != http.StatusForbidden {
		t.Errorf("an operator's own change = %d %v, want 403", code, body)
	}
	imp, err := auth.GenerateImpersonationToken(auth.Session{At: time.Now()}, ops.ID, org.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, e.router, http.MethodGet, "/api/auth/email-change", imp, nil); code != http.StatusForbidden {
		t.Errorf("logged in as an org = %d, want 403", code)
	}

	_, _, token := e.request(t, me.ID, owner.Email)
	if token == "" {
		t.Fatal("no link for an address that has an account: the request must not tell")
	}
	if status, codeStr, _ := e.confirm(t, token); status != http.StatusConflict || codeStr != "email_taken" {
		t.Errorf("confirm onto another account = %d %s, want 409 email_taken", status, codeStr)
	}
	if got := e.email(t, me.ID); got != "me@refusal.test" {
		t.Errorf("email = %q, want unchanged", got)
	}

	// A new request ends the earlier link.
	_, _, first := e.request(t, me.ID, "first@refusal-new.test")
	_, _, second := e.request(t, me.ID, "second@refusal-new.test")
	if status, _, _ := e.confirm(t, first); status != http.StatusBadRequest {
		t.Errorf("an earlier link after a new request = %d, want 400", status)
	}
	if status, codeStr, _ := e.confirm(t, second); status != http.StatusOK {
		t.Errorf("the latest link = %d %s, want 200", status, codeStr)
	}
}

// A server that only logs email (no mail provider set up) offers no link: the
// check says so and a request is refused, rather than "sending" a link nobody
// gets.
func TestIntegrationEmailChange_NoMailNoLink(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := api.NewRouter(api.Deps{
		Queries: db.New(pool), DB: pool, JWTSecret: testutil.TestJWTSecret,
		BaseURL: "http://localhost:5173", EmailSender: &notification.ConsoleSender{},
	})
	org := testutil.SeedTenant(t, q, "No Mail Org")
	testutil.SeedUserWithRole(t, q, org.ID, "owner@nomail.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, q, org.ID, "me@nomail.test", "pw", auth.RoleLinguist)

	code, body := do(t, router, http.MethodGet, "/api/auth/email-change", testutil.IdentityJWT(me.ID), nil)
	if code != http.StatusOK || body["data"].(map[string]any)["link_available"] != false {
		t.Errorf("check = %d %v, want link_available false", code, body)
	}
	code, body = do(t, router, http.MethodPost, "/api/auth/email-change", testutil.IdentityJWT(me.ID), map[string]string{"email": "me@nomail-new.test"})
	if code != http.StatusServiceUnavailable || errCode(body) != "email_unavailable" {
		t.Errorf("request = %d %v, want 503 email_unavailable", code, body)
	}
}

// A password reset ends a pending email-change link, as it ends sessions: a
// link someone asked for from a stolen session stops working once the owner
// resets their password.
func TestIntegrationEmailChange_PasswordResetEndsTheLink(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, e.q, "Reset Link Org")
	testutil.SeedUserWithRole(t, e.q, org.ID, "owner@resetlink.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "me@resetlink.test", "pw", auth.RoleLinguist)

	_, _, token := e.request(t, me.ID, "thief@elsewhere.test")
	if token == "" {
		t.Fatal("no link mailed")
	}
	if code, _ := do(t, e.router, http.MethodPost, "/api/auth/forgot-password", "", map[string]string{"email": me.Email}); code != http.StatusOK {
		t.Fatalf("forgot-password = %d", code)
	}
	reset := ""
	e.mail.mu.Lock()
	for _, m := range e.mail.sent {
		if match := regexp.MustCompile(`/reset-password/([A-Za-z0-9_-]+)`).FindStringSubmatch(m.Body); m.To == me.Email && match != nil {
			reset = match[1]
		}
	}
	e.mail.mu.Unlock()
	if code, body := do(t, e.router, http.MethodPost, "/api/auth/reset-password", "", map[string]string{"token": reset, "password": "A-new-password-9"}); code != http.StatusOK {
		t.Fatalf("reset-password = %d %v", code, body)
	}

	if status, codeStr, _ := e.confirm(t, token); status != http.StatusBadRequest || codeStr != "invalid_token" {
		t.Errorf("link after a password reset = %d %s, want 400 invalid_token", status, codeStr)
	}
	if got := e.email(t, me.ID); got != "me@resetlink.test" {
		t.Errorf("email = %q, want unchanged", got)
	}
}

// A link older than an hour changes nothing.
func TestIntegrationEmailChange_ExpiredLink(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, e.q, "Expired Link Org")
	testutil.SeedUserWithRole(t, e.q, org.ID, "owner@expiredlink.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "me@expiredlink.test", "pw", auth.RoleLinguist)

	_, _, token := e.request(t, me.ID, "me@expiredlink-new.test")
	if _, err := e.pool.Exec(context.Background(), `UPDATE email_change_tokens SET expires_at = now() - interval '1 second' WHERE user_id = $1`, me.ID); err != nil {
		t.Fatal(err)
	}
	if status, codeStr, _ := e.confirm(t, token); status != http.StatusBadRequest || codeStr != "invalid_token" {
		t.Errorf("expired link = %d %s, want 400 invalid_token", status, codeStr)
	}
	if got := e.email(t, me.ID); got != "me@expiredlink.test" {
		t.Errorf("email = %q, want unchanged", got)
	}
	if e.membership(t, me.ID, org.ID).DisabledAt.Valid {
		t.Error("an expired link disabled the membership")
	}
}

// One person may trigger only a few confirmation mails before waiting: anyone
// who signs in has an identity, and each mail carries their chosen name.
func TestIntegrationEmailChange_MailBudget(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, e.q, "Budget Org")
	testutil.SeedUserWithRole(t, e.q, org.ID, "owner@budget.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "me@budget.test", "pw", auth.RoleLinguist)
	other := testutil.SeedUserWithRole(t, e.q, org.ID, "other@budget.test", "pw", auth.RoleLinguist)

	for i := 0; i < 5; i++ {
		if status, _, token := e.request(t, me.ID, fmt.Sprintf("me%d@budget-new.test", i)); status != http.StatusAccepted || token == "" {
			t.Fatalf("request %d = %d, token %q", i+1, status, token)
		}
	}
	if status, codeStr, token := e.request(t, me.ID, "me5@budget-new.test"); status != http.StatusTooManyRequests || codeStr != "too_many_requests" || token != "" {
		t.Errorf("request over the budget = %d %s token %q, want 429 and no mail", status, codeStr, token)
	}
	if status, _, token := e.request(t, other.ID, "other@budget-new.test"); status != http.StatusAccepted || token == "" {
		t.Errorf("another person's request = %d token %q, want 202: the budget is per person", status, token)
	}
}

// Two admins of one org changing their email at the same moment: each alone
// leaves the other to enable them, so the second waits for the first, then
// sees the org has no other enabled admin, and refuses.
func TestIntegrationEmailChange_RacingAdminsKeepAnEnabler(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, e.q, "Raced Email Org")
	first := testutil.SeedUserWithRole(t, e.q, org.ID, "first@racedemail.test", "pw", auth.RoleAdmin)
	second := testutil.SeedUserWithRole(t, e.q, org.ID, "second@racedemail.test", "pw", auth.RoleAdmin)
	_, _, token := e.request(t, second.ID, "second@racedemail-new.test")
	if token == "" {
		t.Fatal("no link mailed")
	}

	// The first admin's change, disabling their membership, not yet committed.
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit
	if _, err := tx.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'email_changed' WHERE tenant_id = $1 AND user_id = $2`, org.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/email-change/confirm", strings.NewReader(`{"token":"`+token+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.router.ServeHTTP(rec, req)
		done <- rec.Code
	}()
	testutil.WaitBlockedBy(t, e.pool, testutil.BackendPID(t, tx))
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if code := <-done; code != http.StatusConflict {
		t.Errorf("the racing confirm = %d, want 409", code)
	}
	if e.membership(t, second.ID, org.ID).DisabledAt.Valid {
		t.Error("both admins ended disabled")
	}
	if got := e.email(t, second.ID); got != "second@racedemail.test" {
		t.Errorf("email = %q, want unchanged", got)
	}
}

// A second change before anyone enabled the person tells the same people
// again, with the address the account now uses: the first notice names an
// address that is no longer theirs.
func TestIntegrationEmailChange_SecondChangeNotifiesAgain(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, e.q, "Twice Org")
	owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@twice.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "me@twice.test", "pw", auth.RoleLinguist)

	e.changeEmailNow(t, me.ID, "me@twice-first.test")
	e.waitSent(t, "changed their email", []string{owner.Email})
	e.changeEmailNow(t, me.ID, "me@twice-second.test")
	e.waitSent(t, "changed their email", []string{owner.Email, owner.Email})

	e.mail.mu.Lock()
	last := ""
	for _, m := range e.mail.sent {
		if m.To == owner.Email && strings.Contains(m.Subject, "changed their email") {
			last = m.Body
		}
	}
	e.mail.mu.Unlock()
	if !strings.Contains(last, "me@twice-second.test") {
		t.Error("the second notice does not name the address the account now uses")
	}
	if m := e.membership(t, me.ID, org.ID); m.PreviousEmail == nil || *m.PreviousEmail != "me@twice.test" {
		t.Errorf("previous email %v, want the address the org knew", m.PreviousEmail)
	}
}
