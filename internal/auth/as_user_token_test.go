package auth

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
)

const asUserSecret = "as-user-test-secret"

// On the wire the operator is the token's user and the member sits in asu, so
// a server that does not know asu reads the operator's own org session.
func TestUserImpersonationToken_WireNamesTheOperator(t *testing.T) {
	token, err := GenerateUserImpersonationToken(Session{}, 7, 42, 3, RoleLinguist, asUserSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	raw := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(token, raw, func(*jwt.Token) (any, error) { return []byte(asUserSecret), nil }); err != nil {
		t.Fatal(err)
	}
	if raw["user_id"] != float64(7) || raw["asu"] != float64(42) || raw["imp"] != true {
		t.Errorf("wire claims: got %v, want user_id=7 (operator), asu=42 (member), imp=true", raw)
	}
	if _, ok := raw["ruid"]; ok {
		t.Errorf("wire claims carry ruid: %v", raw)
	}

	c, err := ValidateToken(token, asUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != 42 || c.RealUserID != 7 || !c.AsUser() || !c.OwnMembership() {
		t.Errorf("validated claims: got user %d real %d asUser %v own %v, want member 42 for operator 7",
			c.UserID, c.RealUserID, c.AsUser(), c.OwnMembership())
	}
}

func TestClaims_OwnMembership(t *testing.T) {
	for _, c := range []struct {
		name   string
		claims Claims
		want   bool
	}{
		{"member session", Claims{UserID: 1}, true},
		{"operator in an org", Claims{UserID: 1, Impersonated: true}, false},
		{"operator as a member", Claims{UserID: 1, Impersonated: true, AsUserID: 2}, true},
		{"demo visit", Claims{UserID: 1, Demo: true, RealUserID: 2}, false},
	} {
		if got := c.claims.OwnMembership(); got != c.want {
			t.Errorf("%s: OwnMembership = %v, want %v", c.name, got, c.want)
		}
	}
}

// An open stream of an operator signed in as a member ends with the member's
// membership and with the operator's password change.
func TestSessionStillValid_AsUser(t *testing.T) {
	token, err := GenerateUserImpersonationToken(Session{}, 7, 42, 3, RoleLinguist, asUserSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ValidateToken(token, asUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	users := map[int64]SessionUser{7: {Email: "ops@example.com"}, 42: {Email: "member@example.com"}}
	userExists := func(_ context.Context, id int64) (SessionUser, error) {
		u, ok := users[id]
		if !ok {
			return SessionUser{}, pgx.ErrNoRows
		}
		return u, nil
	}
	role := RoleLinguist
	tenantActive := func(_ context.Context, _, userID int64) (TenantGate, error) {
		if userID != 42 {
			t.Errorf("gate read for user %d, want the member 42", userID)
		}
		return TenantGate{Kind: TenantKindCustomer, MemberRole: role}, nil
	}
	check := func() bool {
		ok, err := sessionStillValid(context.Background(), userExists, tenantActive, claims)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if !check() {
		t.Fatal("a live session was ended")
	}
	users[42] = SessionUser{Email: "member@example.com", SessionsEndedAt: time.Now().Add(time.Hour)}
	if !check() {
		t.Error("the member's password change ended the operator's session")
	}
	role = ""
	if check() {
		t.Error("the session outlived the member's membership")
	}
	role = RoleLinguist
	users[7] = SessionUser{Email: "ops@example.com", SessionsEndedAt: time.Now().Add(time.Hour)}
	if check() {
		t.Error("the session outlived the operator's password change")
	}
}

// An open stream in a vendor org ends when the member is disabled or the
// client turns the whole vendor org off.
func TestSessionStillValid_VendorTurnedOff(t *testing.T) {
	token, err := GenerateToken(7, 3, RoleLinguist, asUserSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ValidateToken(token, asUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	userExists := func(context.Context, int64) (SessionUser, error) { return SessionUser{Email: "ling@example.com"}, nil }
	g := TenantGate{Kind: TenantKindVendor, ClientActive: true, MemberRole: RoleLinguist}
	tenantActive := func(context.Context, int64, int64) (TenantGate, error) { return g, nil }
	check := func() bool {
		ok, err := sessionStillValid(context.Background(), userExists, tenantActive, claims)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !check() {
		t.Fatal("a live vendor session was ended")
	}
	g.VendorDisabled = true
	if check() {
		t.Error("the session outlived the client turning the vendor org off")
	}
	g.VendorDisabled, g.MemberDisabled = false, true
	if check() {
		t.Error("the session outlived the member's disabled access")
	}
}

// An open stream in an ordinary org ends when the org disables the member.
func TestSessionStillValid_MemberDisabledInOrdinaryOrg(t *testing.T) {
	token, err := GenerateToken(7, 3, RoleLinguist, asUserSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ValidateToken(token, asUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	userExists := func(context.Context, int64) (SessionUser, error) { return SessionUser{Email: "ling@example.com"}, nil }
	g := TenantGate{Kind: TenantKindCustomer, MemberRole: RoleLinguist}
	tenantActive := func(context.Context, int64, int64) (TenantGate, error) { return g, nil }
	check := func() bool {
		ok, err := sessionStillValid(context.Background(), userExists, tenantActive, claims)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !check() {
		t.Fatal("a live session was ended")
	}
	g.MemberDisabled = true
	if check() {
		t.Error("the session outlived the member's disabled access")
	}
}
