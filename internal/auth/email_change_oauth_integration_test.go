package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

const appBase = "http://app.test"

// oauthEnv drives the real Google login and callback handlers against a stub
// token endpoint; only the account the provider verified is supplied.
type oauthEnv struct {
	emailChangeEnv
	h     *auth.Handler
	cfg   *oauth2.Config
	relay auth.OAuthRelay
}

func newOAuthEnv(t *testing.T) (oauthEnv, func()) {
	t.Helper()
	e, cleanup := newEmailChangeEnv(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"stub","token_type":"Bearer","expires_in":3600}`))
	}))
	cfg := auth.GoogleOAuthConfig("client", "secret", appBase)
	cfg.Endpoint = oauth2.Endpoint{AuthURL: provider.URL + "/auth", TokenURL: provider.URL + "/token"}
	return oauthEnv{
		emailChangeEnv: e,
		h:              auth.NewHandler(e.q, e.pool, testutil.TestJWTSecret, appBase, false, e.mail, []string{emailChangeOperator}),
		cfg:            cfg,
		relay:          auth.NewOAuthRelay(appBase, "", ""),
	}, func() { provider.Close(); cleanup() }
}

// start opens /api/auth/google?purpose=email_change as session (0: none),
// from the app's own page when sameOrigin.
func (o oauthEnv) start(session int64, sameOrigin bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google?purpose=email_change&from=settings", nil)
	if session != 0 {
		r.Header.Set("Authorization", "Bearer "+testutil.IdentityJWT(session))
	}
	if sameOrigin {
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	rec := httptest.NewRecorder()
	o.h.HandleGoogleLogin(func() *oauth2.Config { return o.cfg }, o.relay)(rec, r)
	return rec
}

// callback returns from the provider with state as session, the provider
// having verified email.
func (o oauthEnv) callback(state string, session int64, email string) string {
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google/callback?"+url.Values{"code": {"c"}, "state": {state}}.Encode(), nil)
	r.AddCookie(&http.Cookie{Name: "__oauth_state", Value: state})
	r.Header.Set("Authorization", "Bearer "+testutil.IdentityJWT(session))
	rec := httptest.NewRecorder()
	o.h.OAuthCallbackForTest(o.cfg, o.relay, email)(rec, r)
	return rec.Header().Get("Location")
}

// cookieValue is the value of the cookie a response sets under name, or "".
func cookieValue(rec *httptest.ResponseRecorder, name string) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func stateCookie(rec *httptest.ResponseRecorder) string { return cookieValue(rec, "__oauth_state") }

// Only the app's own page starts a change through Google or Microsoft, from a
// live session, and the provider always asks which account; another site's
// link starts nothing.
func TestIntegrationEmailChangeOAuth_Start(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, o.q, "SSO Start Org")
	me := testutil.SeedUserWithRole(t, o.q, org.ID, "me@ssostart.test", "pw", auth.RoleLinguist)

	cross := o.start(me.ID, false)
	if loc := cross.Header().Get("Location"); loc != appBase+"/settings?email_change_error=email_change_refused" || stateCookie(cross) != "" {
		t.Errorf("a start another site made: redirect %q, state %q", loc, stateCookie(cross))
	}
	if loc := o.start(0, true).Header().Get("Location"); loc != appBase+"/login?error=session_ended" {
		t.Errorf("a start without a session: redirect %q", loc)
	}
	ok := o.start(me.ID, true)
	if state := stateCookie(ok); !strings.HasPrefix(state, "ec.s."+strconv.FormatInt(me.ID, 10)+".") {
		t.Errorf("state %q, want an email-change state for user %d", state, me.ID)
	}
	if loc, _ := url.Parse(ok.Header().Get("Location")); loc == nil || loc.Query().Get("prompt") != "select_account" {
		t.Errorf("provider redirect %q, want prompt=select_account", ok.Header().Get("Location"))
	}
}

// The callback changes the email to the address the provider verified, only
// while the browser's session is still the person's who started; a refusal
// goes back where the flow started; it never signs anyone in as the provider
// address instead.
func TestIntegrationEmailChangeOAuth_Callback(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, o.q, "SSO Org")
	testutil.SeedUserWithRole(t, o.q, org.ID, "owner@sso.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, o.q, org.ID, "me@sso.test", "pw", auth.RoleLinguist)
	other := testutil.SeedUserWithRole(t, o.q, org.ID, "other@sso.test", "pw", auth.RoleLinguist)
	state := stateCookie(o.start(me.ID, true))

	if loc := o.callback(state, other.ID, "me@sso-new.test"); loc != appBase+"/login?error=session_ended" {
		t.Errorf("another person's session: redirect %q", loc)
	}
	if got := o.email(t, me.ID); got != "me@sso.test" {
		t.Fatalf("email = %q after another person's callback", got)
	}
	if loc := o.callback(state, me.ID, other.Email); loc != appBase+"/settings?email_change_error=email_taken" {
		t.Errorf("an address of another account: redirect %q", loc)
	}
	if loc := o.callback(state, me.ID, emailChangeOperator); loc != appBase+"/settings?email_change_error=email_change_refused" {
		t.Errorf("a platform operator's address: redirect %q", loc)
	}

	if loc := o.callback(state, me.ID, "me@sso-new.test"); loc != appBase+"/select-org?email_changed=1" {
		t.Fatalf("redirect %q", loc)
	}
	if got := o.email(t, me.ID); got != "me@sso-new.test" {
		t.Errorf("email = %q", got)
	}
	var accounts int
	if err := o.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = 'me@sso-new.test'`).Scan(&accounts); err != nil {
		t.Fatal(err)
	}
	if accounts != 1 {
		t.Errorf("%d accounts hold the provider address, want 1 (the person's own)", accounts)
	}
	m := o.membership(t, me.ID, org.ID)
	if m.DisabledReason == nil || *m.DisabledReason != auth.DisabledEmailChanged {
		t.Errorf("membership reason %v, want email_changed", m.DisabledReason)
	}
	o.waitSent(t, "Your OpenLoc sign-in email was changed", []string{"me@sso.test"})
}
