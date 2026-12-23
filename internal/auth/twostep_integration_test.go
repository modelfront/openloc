package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type twoStepFixture struct {
	router http.Handler
	pool   *pgxpool.Pool
	org    int64
	user   int64
	email  string
}

func newTwoStepFixture(t *testing.T) *twoStepFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	org := testutil.SeedTenant(t, q, "TwoStepOrg")
	u := testutil.SeedUserWithRole(t, q, org.ID, "person@twostep.test", "correct-horse", "project_manager")
	return &twoStepFixture{router: apptest.NewTestRouter(pool), pool: pool, org: org.ID, user: u.ID, email: u.Email}
}

func (f *twoStepFixture) session(method string) string {
	return testutil.TestJWTSignedIn(f.user, f.org, "project_manager", method)
}

func decodeData(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	var env struct{ Data json.RawMessage }
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	if err := json.Unmarshal(env.Data, v); err != nil {
		t.Fatalf("decode data %s: %v", env.Data, err)
	}
}

func code(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	c, err := totp.GenerateCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func signInMethod(t *testing.T, token string) string {
	t.Helper()
	c, err := auth.ValidateToken(token, testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return c.SignIn
}

// enable turns two-step sign-in on and returns the secret and backup codes.
func (f *twoStepFixture) enable(t *testing.T) (secret string, backup []string) {
	t.Helper()
	tok := f.session(auth.SignInPassword)
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/setup", nil, tok)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var setup struct {
		Secret     string `json:"secret"`
		OtpauthURL string `json:"otpauth_url"`
		QRCode     string `json:"qr_code"`
	}
	decodeData(t, rec, &setup)
	if setup.Secret == "" || setup.QRCode == "" || setup.OtpauthURL == "" {
		t.Fatalf("setup = %+v", setup)
	}

	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/enable", map[string]any{"code": "abcdef"}, tok), http.StatusBadRequest)
	rec = testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/enable", map[string]any{"code": code(t, setup.Secret, time.Now())}, tok)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var on struct {
		BackupCodes []string `json:"backup_codes"`
		Token       string   `json:"token"`
	}
	decodeData(t, rec, &on)
	if len(on.BackupCodes) != 10 {
		t.Fatalf("backup codes = %v, want 10", on.BackupCodes)
	}
	if m := signInMethod(t, on.Token); m != auth.SignInTwoStep {
		t.Errorf("session after enable: %q, want 2fa", m)
	}
	return setup.Secret, on.BackupCodes
}

func (f *twoStepFixture) passwordLogin(t *testing.T) string {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/login", map[string]any{"email": f.email, "password": "correct-horse"}, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		NeedsTwoStep bool   `json:"needs_two_step"`
		Challenge    string `json:"challenge"`
		Token        string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.NeedsTwoStep || resp.Challenge == "" || resp.Token != "" {
		t.Fatalf("password login with two-step on = %s, want a challenge and no session", rec.Body.String())
	}
	if c := rec.Result().Cookies(); len(c) != 0 {
		t.Fatalf("password login set cookies %v before the code", c)
	}
	return resp.Challenge
}

func (f *twoStepFixture) codeLogin(t *testing.T, challenge, c string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/login/two-step", map[string]any{"challenge": challenge, "code": c}, "")
}

// A password alone no longer signs in: the code does, once.
func TestIntegrationTwoStep_SignIn(t *testing.T) {
	f := newTwoStepFixture(t)
	secret, _ := f.enable(t)

	challenge := f.passwordLogin(t)
	// The challenge is no session.
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/auth/me", nil, challenge), http.StatusUnauthorized)
	testutil.AssertStatus(t, f.codeLogin(t, challenge, "12345x"), http.StatusBadRequest)

	// The enable step used this step's code; the next step's is accepted.
	next := code(t, secret, time.Now().Add(30*time.Second))
	rec := f.codeLogin(t, challenge, next)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if m := signInMethod(t, resp.Token); m != auth.SignInTwoStep {
		t.Errorf("session method = %q, want 2fa", m)
	}
	// The same code works only once.
	rec = f.codeLogin(t, f.passwordLogin(t), next)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if c := liveErrCode(rec); c != "wrong_code" {
		t.Errorf("reused code: %q, want wrong_code", c)
	}
}

// The code that turned two-step sign-in on is spent: it does not sign in.
func TestIntegrationTwoStep_EnableCodeIsSpent(t *testing.T) {
	f := newTwoStepFixture(t)
	secret, _ := f.enable(t)
	rec := f.codeLogin(t, f.passwordLogin(t), code(t, secret, time.Now()))
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if c := liveErrCode(rec); c != "wrong_code" {
		t.Errorf("code = %q, want wrong_code", c)
	}
}

// Five wrong codes in a row lock code entry, for every server: even a right
// code is refused until the lock ends.
func TestIntegrationTwoStep_WrongCodesLock(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	challenge := f.passwordLogin(t)
	for i := range 5 {
		rec := f.codeLogin(t, challenge, "00000-0000"+string(rune('0'+i)))
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	rec := f.codeLogin(t, challenge, backup[0])
	testutil.AssertStatus(t, rec, http.StatusTooManyRequests)
	if c := liveErrCode(rec); c != "too_many_codes" {
		t.Errorf("code = %q, want too_many_codes", c)
	}
	var locked bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_locked_until > now() FROM users WHERE id = $1", f.user).Scan(&locked); err != nil || !locked {
		t.Errorf("locked = %v (%v), want a lock in the database", locked, err)
	}
	// After the lock, the backup code (not spent by the refused try) works.
	if _, err := f.pool.Exec(t.Context(), "UPDATE users SET totp_locked_until = now() - interval '1 second' WHERE id = $1", f.user); err != nil {
		t.Fatal(err)
	}
	// A fresh router: the per-address request limit is not what this tests.
	f.router = apptest.NewTestRouter(f.pool)
	testutil.AssertStatus(t, f.codeLogin(t, challenge, backup[0]), http.StatusOK)
}

// A server that cannot read the authenticator secret (AI_SECRETS_KEY lost or
// changed) still takes a backup code.
func TestIntegrationTwoStep_BackupCodeWithoutSecretsKey(t *testing.T) {
	f := newTwoStepFixture(t)
	secret, backup := f.enable(t)
	f.router = apptest.NewTestRouterWithoutSecretsKey(f.pool)
	challenge := f.passwordLogin(t)
	// Codes the server cannot check are no wrong codes: five of them lock nothing.
	for range 5 {
		testutil.AssertStatus(t, f.codeLogin(t, challenge, code(t, secret, time.Now().Add(30*time.Second))), http.StatusServiceUnavailable)
	}
	f.router = apptest.NewTestRouterWithoutSecretsKey(f.pool) // the per-address limit is not what this tests
	testutil.AssertStatus(t, f.codeLogin(t, challenge, backup[0]), http.StatusOK)
}

func TestIntegrationTwoStep_BackupCodeOnce(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	testutil.AssertStatus(t, f.codeLogin(t, f.passwordLogin(t), backup[0]), http.StatusOK)
	testutil.AssertStatus(t, f.codeLogin(t, f.passwordLogin(t), backup[0]), http.StatusBadRequest)
	testutil.AssertStatus(t, f.codeLogin(t, "not-a-challenge", backup[1]), http.StatusBadRequest)
}

// A session that did not ask for a code (an emailed link, dev sign-in) is
// made a two-step one with a code; the org's rule then lets it in.
func TestIntegrationTwoStep_VerifyMeetsRule(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'org', '2fa')", f.org); err != nil {
		t.Fatal(err)
	}
	weak := f.session(auth.SignInPassword)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, weak), http.StatusForbidden)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/verify", map[string]any{"code": "nope"}, weak), http.StatusBadRequest)

	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/verify", map[string]any{"code": backup[2]}, weak)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct{ Token string }
	decodeData(t, rec, &resp)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, resp.Token), http.StatusOK)
}

func TestIntegrationTwoStep_Disable(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	tok := f.session(auth.SignInTwoStep)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/disable", map[string]any{"code": "wrong"}, tok), http.StatusBadRequest)
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/disable", map[string]any{"code": backup[0]}, tok)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct{ Token string }
	decodeData(t, rec, &resp)
	if m := signInMethod(t, resp.Token); m != auth.SignInPassword {
		t.Errorf("session after disable = %q, want password", m)
	}
	// A password signs in again, with no code.
	rec = testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/login", map[string]any{"email": f.email, "password": "correct-horse"}, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var login struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || login.Token == "" {
		t.Fatalf("login after disable = %s", rec.Body.String())
	}
	if m := signInMethod(t, login.Token); m != auth.SignInPassword {
		t.Errorf("password sign-in recorded %q, want password", m)
	}
}

// An operator in an organization's session cannot set up two-step sign-in:
// the session is not their own.
func TestIntegrationTwoStep_NotForOperators(t *testing.T) {
	f := newTwoStepFixture(t)
	q := db.New(f.pool)
	other := testutil.SeedTenant(t, q, "OperatorHome")
	op := testutil.SeedUserWithRole(t, q, other.ID, "operator@twostep.test", "pw", "owner")
	tok, err := auth.GenerateImpersonationToken(auth.NewSession(context.Background(), auth.SignInPassword), op.ID, f.org, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/setup", nil, tok)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	var pending bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_pending_secret_encrypted IS NOT NULL FROM users WHERE id = $1", op.ID).Scan(&pending); err != nil || pending {
		t.Errorf("operator pending secret set = %v (%v), want none", pending, err)
	}
}

// A password reset proves the mailbox, not the second step: it ends at the
// code page too.
func TestIntegrationTwoStep_ResetAsksForCode(t *testing.T) {
	f := newTwoStepFixture(t)
	f.enable(t)
	q := db.New(f.pool)
	if _, err := q.CreatePasswordResetToken(t.Context(), db.CreatePasswordResetTokenParams{
		UserID: f.user, TokenHash: auth.HashPAT("reset-token-for-test"),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/reset-password", map[string]any{"token": "reset-token-for-test", "password": "A-new-password-9"}, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		NeedsTwoStep bool   `json:"needs_two_step"`
		Token        string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.NeedsTwoStep || resp.Token != "" {
		t.Fatalf("reset with two-step on = %s, want the code step and no session", rec.Body.String())
	}
}

// A right code resets the count of wrong ones, so occasional typos never
// add up to a lock.
func TestIntegrationTwoStep_RightCodeResetsCount(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	challenge := f.passwordLogin(t)
	for i := range 4 {
		testutil.AssertStatus(t, f.codeLogin(t, challenge, "00000-1111"+string(rune('0'+i))), http.StatusBadRequest)
	}
	testutil.AssertStatus(t, f.codeLogin(t, challenge, backup[0]), http.StatusOK)
	var failed int
	var locked bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_failed_attempts, totp_locked_until IS NOT NULL FROM users WHERE id = $1", f.user).Scan(&failed, &locked); err != nil {
		t.Fatal(err)
	}
	if failed != 0 || locked {
		t.Errorf("after a right code: failed = %d, locked = %v; want 0, false", failed, locked)
	}
}

// After many locks in a row, a wrong code is still counted and still locks,
// at most for a day.
func TestIntegrationTwoStep_LockIsCapped(t *testing.T) {
	f := newTwoStepFixture(t)
	f.enable(t)
	if _, err := f.pool.Exec(t.Context(), "UPDATE users SET totp_failed_attempts = 60, totp_locked_until = NULL WHERE id = $1", f.user); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.codeLogin(t, f.passwordLogin(t), "00000-22222"), http.StatusBadRequest)
	var ok bool
	if err := f.pool.QueryRow(t.Context(),
		"SELECT totp_locked_until > now() + interval '23 hours' AND totp_locked_until <= now() + interval '24 hours' FROM users WHERE id = $1", f.user).Scan(&ok); err != nil || !ok {
		t.Errorf("lock after 61 wrong codes: within a day = %v (%v)", ok, err)
	}
}

// Parallel wrong codes cannot get past the lock: at most five are checked.
func TestIntegrationTwoStep_ParallelTriesAreCounted(t *testing.T) {
	f := newTwoStepFixture(t)
	f.enable(t)
	challenge := f.passwordLogin(t)
	f.router = apptest.NewTestRouter(f.pool) // the per-address limit is not what this tests
	const tries = 9
	codes := make(chan int, tries)
	for i := range tries {
		go func() {
			r := httptest.NewRequest(http.MethodPost, "/api/auth/login/two-step",
				strings.NewReader(`{"challenge":"`+challenge+`","code":"00000-3333`+string(rune('0'+i))+`"}`))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			f.router.ServeHTTP(rec, r)
			codes <- rec.Code
		}()
	}
	got := map[int]int{}
	for range tries {
		got[<-codes]++
	}
	if got[http.StatusBadRequest] != 5 || got[http.StatusTooManyRequests] != tries-5 {
		t.Errorf("answers = %v, want 5 × 400 and %d × 429", got, tries-5)
	}
	var failed int
	var locked bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_failed_attempts, totp_locked_until > now() FROM users WHERE id = $1", f.user).Scan(&failed, &locked); err != nil || failed != 5 || !locked {
		t.Errorf("failed = %d, locked = %v (%v); want 5, true", failed, locked, err)
	}
}

// A wrong first code while turning two-step sign-in on counts too.
func TestIntegrationTwoStep_EnableCountsWrongCodes(t *testing.T) {
	f := newTwoStepFixture(t)
	tok := f.session(auth.SignInPassword)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/setup", nil, tok), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/enable", map[string]any{"code": "000000"}, tok), http.StatusBadRequest)
	var failed int
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_failed_attempts FROM users WHERE id = $1", f.user).Scan(&failed); err != nil || failed != 1 {
		t.Errorf("failed attempts = %d (%v), want 1", failed, err)
	}
}

// An operator logged in as a member cannot change the member's two-step
// sign-in either.
func TestIntegrationTwoStep_NotForOperatorAsMember(t *testing.T) {
	f := newTwoStepFixture(t)
	f.enable(t)
	q := db.New(f.pool)
	other := testutil.SeedTenant(t, q, "OperatorHome2")
	op := testutil.SeedUserWithRole(t, q, other.ID, "operator2@twostep.test", "pw", "owner")
	tok, err := auth.GenerateUserImpersonationToken(auth.NewSession(context.Background(), auth.SignInTwoStep), op.ID, f.user, f.org, "project_manager", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/auth/two-step/setup", "/api/auth/two-step/disable"} {
		testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", path, map[string]any{"code": "123456"}, tok), http.StatusForbidden)
	}
	var on, pending bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_enabled_at IS NOT NULL, totp_pending_secret_encrypted IS NOT NULL FROM users WHERE id = $1", f.user).Scan(&on, &pending); err != nil || !on || pending {
		t.Errorf("member: on = %v, pending = %v (%v); want on, no pending", on, pending, err)
	}
}

// On a server that cannot read the authenticator secret, a wrong backup code
// is still a wrong code: five of them lock code entry.
func TestIntegrationTwoStep_WrongBackupCodesCountWithoutSecretsKey(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	f.router = apptest.NewTestRouterWithoutSecretsKey(f.pool)
	challenge := f.passwordLogin(t)
	for i := range 5 {
		testutil.AssertStatus(t, f.codeLogin(t, challenge, "aaaaa-bbbb"+string(rune('2'+i))), http.StatusBadRequest)
	}
	f.router = apptest.NewTestRouterWithoutSecretsKey(f.pool) // the per-address limit is not what this tests
	testutil.AssertStatus(t, f.codeLogin(t, challenge, backup[0]), http.StatusTooManyRequests)
}

// Giving an attempt back puts the lock back as it was before the attempt,
// unless another attempt came in between: then the lock that one set stays.
func TestIntegrationTwoStep_ReleaseRestoresLock(t *testing.T) {
	f := newTwoStepFixture(t)
	q := db.New(f.pool)
	state := func() (int, bool) {
		var failed int
		var locked bool
		if err := f.pool.QueryRow(t.Context(), "SELECT totp_failed_attempts, totp_locked_until > now() FROM users WHERE id = $1", f.user).Scan(&failed, &locked); err != nil {
			t.Fatal(err)
		}
		return failed, locked
	}
	set := func(failed int) {
		if _, err := f.pool.Exec(t.Context(), "UPDATE users SET totp_failed_attempts = $2, totp_locked_until = now() - interval '1 minute' WHERE id = $1", f.user, failed); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() db.ClaimTOTPAttemptRow {
		c, err := q.ClaimTOTPAttempt(t.Context(), f.user)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	release := func(c db.ClaimTOTPAttemptRow) {
		if err := q.ReleaseTOTPAttempt(t.Context(), db.ReleaseTOTPAttemptParams{ID: f.user, Claimed: c.Claimed, PrevLockedUntil: c.PrevLockedUntil}); err != nil {
			t.Fatal(err)
		}
	}

	// Past the threshold, after a lock ran out: the attempt locks, and giving
	// it back undoes that lock.
	set(5)
	c := claim()
	if _, locked := state(); !locked {
		t.Fatal("the claim set no lock")
	}
	release(c)
	if failed, locked := state(); failed != 5 || locked {
		t.Errorf("alone: failed = %d, locked = %v; want 5, false", failed, locked)
	}

	// Another attempt in between sets the lock: it stays.
	set(3)
	a := claim() // 4
	claim()      // 5, locks
	release(a)
	if failed, locked := state(); failed != 4 || !locked {
		t.Errorf("with another attempt: failed = %d, locked = %v; want 4, true", failed, locked)
	}
}

// Two-step sign-in cannot be turned off while an organization the person is
// in requires it: the status names that organization (once, also with its
// test organization), and the turn-off is refused with no change.
func TestIntegrationTwoStep_DisableRefusedWhileRequired(t *testing.T) {
	f := newTwoStepFixture(t)
	_, backup := f.enable(t)
	if _, err := auth.EnsureTestOrg(t.Context(), f.pool, f.org); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'team', '2fa')", f.org); err != nil {
		t.Fatal(err)
	}
	tok := f.session(auth.SignInTwoStep)

	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/auth/two-step", nil, tok)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var status struct {
		RequiredBy []string `json:"required_by"`
	}
	decodeData(t, rec, &status)
	if len(status.RequiredBy) != 1 || status.RequiredBy[0] != "TwoStepOrg" {
		t.Errorf("required_by = %v, want [TwoStepOrg]", status.RequiredBy)
	}

	rec = testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/two-step/disable", map[string]any{"code": backup[0]}, tok)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if c := liveErrCode(rec); c != "two_step_required" {
		t.Errorf("code = %q, want two_step_required", c)
	}
	var on bool
	if err := f.pool.QueryRow(t.Context(), "SELECT totp_enabled_at IS NOT NULL FROM users WHERE id = $1", f.user).Scan(&on); err != nil || !on {
		t.Errorf("two-step on = %v (%v), want still on", on, err)
	}
}
