package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"openloc/internal/portalhost"
)

// An open stream ends when its reader becomes a customer, on the app's host of
// a server whose Portal has its own, and only there; an operator signed in as
// the customer keeps it.
func TestSessionStillValid_CustomerOnTheAppsHost(t *testing.T) {
	const app, portal = "app.example.com", "portal.example.com"
	userExists := func(context.Context, int64) (SessionUser, error) { return SessionUser{Email: "c@example.com"}, nil }
	for _, c := range []struct {
		name, portalHost, host, role string
		asUser                       bool
		want                         bool
	}{
		{"customer, app", portal, app, "requester", false, false},
		{"linguist, app", portal, app, RoleLinguist, false, true},
		{"customer, Portal", portal, portal, "requester", false, true},
		{"customer, one host", "", app, "requester", false, true},
		{"operator as a customer, app", portal, app, "requester", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			token, err := GenerateToken(7, 3, RoleLinguist, asUserSecret, time.Hour)
			if c.asUser {
				token, err = GenerateUserImpersonationToken(Session{}, 9, 7, 3, RoleLinguist, asUserSecret, time.Hour)
			}
			if err != nil {
				t.Fatal(err)
			}
			claims, err := ValidateToken(token, asUserSecret)
			if err != nil {
				t.Fatal(err)
			}
			tenantActive := func(context.Context, int64, int64) (TenantGate, error) {
				return TenantGate{Kind: TenantKindCustomer, MemberRole: c.role}, nil
			}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = c.host
			ran := false
			portalhost.New("https://"+app, c.portalHost).Mark(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				ran = true
				got, err := sessionStillValid(r.Context(), userExists, tenantActive, claims)
				if err != nil || got != c.want {
					t.Errorf("still valid = %v (%v), want %v", got, err, c.want)
				}
			})).ServeHTTP(httptest.NewRecorder(), req)
			if !ran {
				t.Fatal("the check did not run")
			}
		})
	}
}
