package auth_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"golang.org/x/oauth2"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

const oauthNextCookie = "__oauth_next"

// startSignIn opens /api/auth/google with the given query, as the login page's
// Google button does.
func (o oauthEnv) startSignIn(query url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google?"+query.Encode(), nil)
	rec := httptest.NewRecorder()
	o.h.HandleGoogleLogin(func() *oauth2.Config { return o.cfg }, o.relay)(rec, r)
	return rec
}

// finishSignIn returns from the provider with every cookie the start set, the
// provider having verified email, and gives the landing address.
func (o oauthEnv) finishSignIn(start *httptest.ResponseRecorder, email string) string {
	return o.finishSignInRec(start, email).Header().Get("Location")
}

// finishSignInRec is finishSignIn's whole answer, cookies included.
func (o oauthEnv) finishSignInRec(start *httptest.ResponseRecorder, email string) *httptest.ResponseRecorder {
	state := stateCookie(start)
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google/callback?"+url.Values{"code": {"c"}, "state": {state}}.Encode(), nil)
	for _, c := range start.Result().Cookies() {
		if c.MaxAge >= 0 && c.Value != "" {
			r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	rec := httptest.NewRecorder()
	o.h.OAuthCallbackForTest(o.cfg, o.relay, email)(rec, r)
	return rec
}

// A Google or Microsoft sign-in started from a link's login page lands on that
// link, for one org or several; an address on another site is never followed.
func TestIntegrationOAuthSignIn_ReturnsToTheLinkedPage(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, o.q, "Next Org")
	other := testutil.SeedTenant(t, o.q, "Next Org Two")
	testutil.SeedUserWithRole(t, o.q, org.ID, "one@next.test", "pw", auth.RoleOwner)
	two := testutil.SeedUserWithRole(t, o.q, org.ID, "two@next.test", "pw", auth.RoleOwner)
	testutil.SeedMembership(t, o.q, two.ID, other.ID, auth.RoleLinguist)

	const link = "/projects/7/jobs/9?seg=12#c3"
	// A cookie value cannot hold ";" or a double quote: the link must still arrive whole.
	const awkward = `/projects/7?q=a;b"c d`
	if got := o.finishSignIn(o.startSignIn(url.Values{"next": {awkward}}), "one@next.test"); got != appBase+awkward {
		t.Errorf("a link with ; and a quote: landed on %q, want %q", got, appBase+awkward)
	}
	if got := o.finishSignIn(o.startSignIn(url.Values{"next": {link}}), "one@next.test"); got != appBase+link {
		t.Errorf("one org: landed on %q, want %q", got, appBase+link)
	}
	// Several orgs and none entered yet: the app shows the picker, with the link.
	if got := o.finishSignIn(o.startSignIn(url.Values{"next": {link}}), "two@next.test"); got != appBase+link {
		t.Errorf("several orgs: landed on %q, want %q", got, appBase+link)
	}
	for _, bad := range []string{"//evil.example/x", "/\\evil.example", "https://evil.example", "projects/7", "/\t/evil.example"} {
		start := o.startSignIn(url.Values{"next": {bad}})
		if got := o.finishSignIn(start, "one@next.test"); got != appBase+"/" {
			t.Errorf("next %q: landed on %q, want the app's home", bad, got)
		}
	}
}

// A sign-in started without a link clears the link an abandoned earlier one
// left behind, so it does not land there.
func TestIntegrationOAuthSignIn_ForgetsAnAbandonedLink(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	start := o.startSignIn(url.Values{"next": {"/memories"}})
	if cookieValue(start, oauthNextCookie) == "" {
		t.Fatalf("a start with a link set no %s cookie", oauthNextCookie)
	}
	plain := o.startSignIn(url.Values{})
	cleared := false
	for _, c := range plain.Result().Cookies() {
		if c.Name == oauthNextCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("a start without a link must clear the %s cookie", oauthNextCookie)
	}
}

// A sign-in that fails at the callback goes back to the login page with the
// link, so trying again still lands on it.
func TestIntegrationOAuthSignIn_FailedCallbackKeepsTheLink(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	const link = "/projects/7?tab=files"
	start := o.startSignIn(url.Values{"next": {link}})
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google/callback?"+url.Values{"code": {"c"}, "state": {"not-the-cookie"}}.Encode(), nil)
	for _, c := range start.Result().Cookies() {
		r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	}
	rec := httptest.NewRecorder()
	o.h.OAuthCallbackForTest(o.cfg, o.relay, "nobody@next.test")(rec, r)
	if got, want := rec.Header().Get("Location"), appBase+"/login?error=invalid_state&next="+url.QueryEscape(link); got != want {
		t.Errorf("failed callback: redirect %q, want %q", got, want)
	}
}
