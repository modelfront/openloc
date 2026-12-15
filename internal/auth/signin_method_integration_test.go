package auth_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// A Google or Microsoft sign-in records its own provider in the session: a
// rule that requires one provider trusts exactly this.
func TestIntegrationSignInMethod_RecordedPerProvider(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	org := testutil.SeedTenant(t, o.q, "Method Org")
	testutil.SeedUserWithRole(t, o.q, org.ID, "person@method.test", "pw", auth.RoleOwner)

	for _, provider := range []string{auth.SignInGoogle, auth.SignInMicrosoft} {
		start := o.startSignIn(url.Values{})
		r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/"+provider+"/callback?"+url.Values{"code": {"c"}, "state": {stateCookie(start)}}.Encode(), nil)
		for _, c := range start.Result().Cookies() {
			if c.MaxAge >= 0 && c.Value != "" {
				r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
		rec := httptest.NewRecorder()
		o.h.ProviderCallbackForTest(provider, o.cfg, o.relay, "person@method.test")(rec, r)

		var session string
		for _, c := range rec.Result().Cookies() {
			if c.Name == "openloc_token" && c.Value != "" {
				session = c.Value
			}
		}
		if session == "" {
			t.Fatalf("%s: no session cookie (status %d, location %q)", provider, rec.Code, rec.Header().Get("Location"))
		}
		claims, err := auth.ValidateToken(session, testutil.TestJWTSecret)
		if err != nil {
			t.Fatalf("%s: %v", provider, err)
		}
		if claims.SignIn != provider {
			t.Errorf("%s sign-in recorded %q", provider, claims.SignIn)
		}
	}
}
