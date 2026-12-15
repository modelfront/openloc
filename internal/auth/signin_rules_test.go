package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestSignInShortfall(t *testing.T) {
	cases := []struct {
		name   string
		reqs   []string
		method string
		want   string
	}{
		{"no rule", nil, SignInPassword, ""},
		{"no rule, unknown method", nil, "", ""},
		{"2fa met by two-step", []string{RequireTwoStep}, SignInTwoStep, ""},
		{"2fa met by google", []string{RequireTwoStep}, SignInGoogle, ""},
		{"2fa met by microsoft", []string{RequireTwoStep}, SignInMicrosoft, ""},
		{"2fa not met by password", []string{RequireTwoStep}, SignInPassword, RequireTwoStep},
		{"2fa not met by an old token", []string{RequireTwoStep}, "", RequireTwoStep},
		{"google met", []string{RequireGoogle}, SignInGoogle, ""},
		{"google not met by two-step", []string{RequireGoogle}, SignInTwoStep, RequireGoogle},
		{"google not met by microsoft", []string{RequireGoogle}, SignInMicrosoft, RequireGoogle},
		{"provider wins over 2fa", []string{RequireTwoStep, RequireMicrosoft}, SignInTwoStep, RequireMicrosoft},
		{"provider and 2fa met by the provider", []string{RequireTwoStep, RequireMicrosoft}, SignInMicrosoft, ""},
		{"unknown requirement never met", []string{"passkey"}, SignInTwoStep, "passkey"},
	}
	for _, c := range cases {
		if got := SignInShortfall(c.reqs, c.method); got != c.want {
			t.Errorf("%s: SignInShortfall(%v, %q) = %q, want %q", c.name, c.reqs, c.method, got, c.want)
		}
	}
}

func TestProviderConflict(t *testing.T) {
	rule := func(scope, req string) signInRuleView { return signInRuleView{Scope: scope, Requirement: req} }
	cases := []struct {
		name  string
		rules []signInRuleView
		want  bool
	}{
		{"none", nil, false},
		{"org google, team 2fa", []signInRuleView{rule("org", "google"), rule("team", "2fa")}, false},
		{"org google, team google", []signInRuleView{rule("org", "google"), rule("team", "google")}, false},
		{"org google, team microsoft", []signInRuleView{rule("org", "google"), rule("team", "microsoft")}, true},
		{"org google, vendor microsoft", []signInRuleView{rule("org", "google"), rule("vendor", "microsoft")}, true},
		{"team google, customers microsoft", []signInRuleView{rule("team", "google"), rule("customers", "microsoft")}, false},
		{"org 2fa, team microsoft", []signInRuleView{rule("org", "2fa"), rule("team", "microsoft")}, false},
	}
	for _, c := range cases {
		if got := providerConflict(c.rules); got != c.want {
			t.Errorf("%s: providerConflict = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMatchTOTPStep(t *testing.T) {
	key, err := newTOTPKey("person@example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_015, 0) // mid-step
	codeAt := func(at time.Time) string {
		c, err := totp.GenerateCode(key.Secret(), at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	nowStep := now.Unix() / totpPeriod
	for _, c := range []struct {
		name string
		at   time.Time
		ok   bool
		step int64
	}{
		{"now", now, true, nowStep},
		{"one step early", now.Add(-30 * time.Second), true, nowStep - 1},
		{"one step late", now.Add(30 * time.Second), true, nowStep + 1},
		{"two steps early", now.Add(-60 * time.Second), false, 0},
		{"two steps late", now.Add(60 * time.Second), false, 0},
	} {
		step, ok := matchTOTPStep(key.Secret(), codeAt(c.at), now)
		if ok != c.ok || (ok && step != c.step) {
			t.Errorf("%s: matchTOTPStep = (%d, %v), want (%d, %v)", c.name, step, ok, c.step, c.ok)
		}
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := matchTOTPStep(key.Secret(), bad, now); ok {
			t.Errorf("matchTOTPStep(%q) accepted", bad)
		}
	}
}

func TestBackupCodes(t *testing.T) {
	shown, hashes, err := newBackupCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != backupCodeCount || len(hashes) != backupCodeCount {
		t.Fatalf("got %d codes, %d hashes, want %d", len(shown), len(hashes), backupCodeCount)
	}
	seen := map[string]bool{}
	for i, c := range shown {
		if len(c) != backupCodeLength+1 || c[5] != '-' {
			t.Errorf("code %q is not xxxxx-xxxxx", c)
		}
		if seen[c] {
			t.Errorf("code %q repeats", c)
		}
		seen[c] = true
		// Case, spaces and the dash do not matter when typed.
		for _, typed := range []string{c, c[:5] + c[6:], " " + c + " ", strings.ToUpper(c)} {
			if hashBackupCode(typed) != hashes[i] {
				t.Errorf("hash of %q differs from the stored one", typed)
			}
		}
	}
}

// The challenge of the code page is no session, and a session is no
// challenge.
func TestTwoStepChallengeIsNotASession(t *testing.T) {
	h := &Handler{jwtSecret: "secret-for-test"}
	challenge, err := h.newTwoStepChallenge(42)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := h.readTwoStepChallenge(challenge); err != nil || id != 42 {
		t.Fatalf("readTwoStepChallenge = (%d, %v), want 42", id, err)
	}
	if _, err := ValidateToken(challenge, h.jwtSecret); err == nil {
		t.Error("ValidateToken accepted a two-step challenge as a session")
	}
	session, err := GenerateIdentityToken(42, h.jwtSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.readTwoStepChallenge(session); err == nil {
		t.Error("readTwoStepChallenge accepted a session token")
	}
}

// A token minted from a session keeps how the person signed in, so moving to
// another org never makes a password sign-in look stronger, or a strong one
// weaker.
func TestSessionKeepsSignInMethod(t *testing.T) {
	const secret = "secret-for-test"
	signedIn := time.Now().Add(-time.Hour).Truncate(time.Second)
	tok, err := GenerateTokenSince(Session{At: signedIn, Method: SignInGoogle}, 1, 2, RoleAdmin, secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ValidateToken(tok, secret)
	if err != nil {
		t.Fatal(err)
	}
	if claims.SignIn != SignInGoogle {
		t.Fatalf("SignIn = %q, want google", claims.SignIn)
	}
	s := SessionOf(WithClaims(context.Background(), claims))
	if s.Method != SignInGoogle || !s.At.Equal(signedIn) {
		t.Fatalf("SessionOf = %+v, want google at %v", s, signedIn)
	}
	next, err := GenerateIdentityTokenSince(s, 1, secret)
	if err != nil {
		t.Fatal(err)
	}
	nc, err := ValidateToken(next, secret)
	if err != nil {
		t.Fatal(err)
	}
	if nc.SignIn != SignInGoogle || !nc.IssuedAt.Time.Equal(signedIn) {
		t.Errorf("re-minted token: SignIn %q at %v, want google at %v", nc.SignIn, nc.IssuedAt.Time, signedIn)
	}
}
