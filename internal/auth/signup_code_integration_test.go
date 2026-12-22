package auth_test

import (
	"context"
	"net/http"
	"regexp"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/pkg/storeapi"
)

// sharedTrials makes the handler a server we host and share: it asks for
// sign-up papers.
type sharedTrials struct{}

func (sharedTrials) SignupPapers(context.Context) ([]storeapi.Paper, error) {
	return []storeapi.Paper{{ID: "hosted_terms", Name: "Hosted Terms", URL: "https://example.com/terms", Version: "1", Accept: true}}, nil
}

func (sharedTrials) AcceptPapers(context.Context, db.Querier, int64, int64, []storeapi.Paper, []storeapi.AcceptedPaper) error {
	return nil
}

func (sharedTrials) StartSignupTrial(context.Context, int64) (auth.TrialOutcome, error) {
	return auth.TrialOutcome{}, auth.ErrNoTrialWaits
}

type signupEnv struct {
	pool   *pgxpool.Pool
	q      db.Querier
	mail   *fakeSender
	router chi.Router
}

// newSignupCodeEnv is the sign-up routes on a shared server when shared, else
// on a server of its own; with no sender when mail is nil.
func newSignupCodeEnv(t *testing.T, shared bool, mail *fakeSender) (signupEnv, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	// An organization: the server is set up.
	testutil.SeedTenant(t, q, "Signup Code Org")
	var sender auth.EmailSender
	if mail != nil {
		sender = mail
	}
	h := auth.NewHandler(q, pool, testutil.TestJWTSecret, appBase, false, sender, nil)
	if shared {
		h.SetTrialSignup(sharedTrials{})
	}
	r := chi.NewRouter()
	r.Get("/api/auth/config", h.HandleAuthConfig())
	r.Post("/api/auth/signup", h.HandleRequestSignupCode)
	r.Post("/api/auth/signup/verify", h.HandleVerifySignupCode)
	r.Post("/api/auth/login", h.HandlePasswordLogin)
	return signupEnv{pool: pool, q: q, mail: mail, router: r}, cleanup
}

var signupCodeRe = regexp.MustCompile(`^Your OpenLoc code: (\d{6})$`)

// lastCode is the code in the newest email to email; "" when that email has
// no code.
func (e signupEnv) lastCode(t *testing.T, email string) string {
	t.Helper()
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	for i := len(e.mail.sent) - 1; i >= 0; i-- {
		if e.mail.sent[i].To != email {
			continue
		}
		if m := signupCodeRe.FindStringSubmatch(e.mail.sent[i].Subject); m != nil {
			return m[1]
		}
		return ""
	}
	t.Fatalf("no email to %s", email)
	return ""
}

func (e signupEnv) request(t *testing.T, email, password string) (int, map[string]any) {
	t.Helper()
	return do(t, e.router, "POST", "/api/auth/signup", "", map[string]string{"email": email, "password": password, "name": "Pat Doe"})
}

// start asks for a code and returns the browser's signup token.
func (e signupEnv) start(t *testing.T, email, password string) string {
	t.Helper()
	status, body := e.request(t, email, password)
	if status != http.StatusOK {
		t.Fatalf("request for %s: %d %v", email, status, body)
	}
	token, _ := body["signup_token"].(string)
	if token == "" {
		t.Fatalf("request for %s answered no signup_token: %v", email, body)
	}
	return token
}

func (e signupEnv) verify(t *testing.T, email, code, token string) (int, map[string]any) {
	t.Helper()
	return do(t, e.router, "POST", "/api/auth/signup/verify", "", map[string]string{"email": email, "code": code, "signup_token": token})
}

func (e signupEnv) waiting(t *testing.T, email string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM signup_codes WHERE email = $1`, email).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// exec runs a statement that sets up a test case.
func (e signupEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// ageRequest lets the next code be asked for at once.
func (e signupEnv) ageRequest(t *testing.T, email string) {
	t.Helper()
	e.exec(t, `UPDATE signup_codes SET created_at = now() - interval '2 minutes' WHERE email = $1`, email)
}

// setCode makes code the waiting sign-up's code, so a test knows a right and
// a wrong one for sure.
func (e signupEnv) setCode(t *testing.T, email, code string) {
	t.Helper()
	e.exec(t, `UPDATE signup_codes SET code_hash = $2 WHERE email = $1`, email, auth.HashPAT(code))
}

// wrongCode is a 6-digit code other than code.
func wrongCode(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

// The right code from the browser that asked creates the account with the
// password typed at the start and signs the person in; the password then
// signs in again.
func TestIntegrationSignupCode_CreatesTheAccount(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()
	const email = "president@usa.test"

	token := e.start(t, "  President@USA.test ", "A-long-passw0rd")
	code := e.lastCode(t, email)
	if code == "" {
		t.Fatal("the email has no code")
	}
	if status, body := e.verify(t, email, wrongCode(code), token); status != http.StatusBadRequest || errCode(body) != "invalid_code" {
		t.Fatalf("wrong code: %d %v", status, body)
	}
	status, body := e.verify(t, email, code, token)
	if status != http.StatusOK {
		t.Fatalf("verify: %d %v", status, body)
	}
	if body["token"] == nil || body["token"] == "" {
		t.Fatalf("verify signs in: %v", body)
	}
	user, err := e.q.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("no account: %v", err)
	}
	if user.Name != "Pat Doe" {
		t.Errorf("name = %q", user.Name)
	}
	if got := e.waiting(t, email); got != 0 {
		t.Errorf("waiting sign-ups after use = %d, want 0", got)
	}
	if status, _ := do(t, e.router, "POST", "/api/auth/login", "", map[string]string{"email": email, "password": "A-long-passw0rd"}); status != http.StatusOK { // gitleaks:allow
		t.Errorf("password sign-in after sign-up: %d", status)
	}
	if status, body := e.verify(t, email, code, token); status != http.StatusBadRequest || errCode(body) != "invalid_code" {
		t.Errorf("a used code: %d %v", status, body)
	}
}

// An address with an account gets the same answer, an email with no code,
// and a row with no password; a code never sets a password on an account
// that exists by then.
func TestIntegrationSignupCode_NeverTouchesAnExistingAccount(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()

	testutil.SeedIdentity(t, e.q, "taken@acme.test")
	e.start(t, "taken@acme.test", "A-long-passw0rd")
	if code := e.lastCode(t, "taken@acme.test"); code != "" {
		t.Fatalf("an existing account got a code: %s", code)
	}
	var stored string
	if err := e.pool.QueryRow(context.Background(), `SELECT password_hash FROM signup_codes WHERE email = 'taken@acme.test'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "" {
		t.Error("the requester's password was stored for an existing account")
	}
	// Quick second requests answer the same for an account and for none.
	e.start(t, "nobody@acme.test", "A-long-passw0rd")
	for _, email := range []string{"taken@acme.test", "nobody@acme.test"} {
		if status, body := e.request(t, email, "A-long-passw0rd"); status != http.StatusTooManyRequests || errCode(body) != "too_soon" {
			t.Errorf("second request for %s: %d %v", email, status, body)
		}
	}

	// The account appears between the code and its use, by a Google sign-in.
	token := e.start(t, "racer@acme.test", "A-long-passw0rd")
	code := e.lastCode(t, "racer@acme.test")
	google := testutil.SeedIdentity(t, e.q, "racer@acme.test")
	if status, body := e.verify(t, "racer@acme.test", code, token); status != http.StatusConflict || errCode(body) != "account_exists" {
		t.Fatalf("verify for an account made meanwhile: %d %v", status, body)
	}
	after, err := e.q.GetUser(context.Background(), google.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.PasswordHash != nil {
		t.Error("the code set a password on an existing account")
	}
	if got := e.waiting(t, "racer@acme.test"); got != 0 {
		t.Errorf("waiting sign-ups = %d, want 0", got)
	}
}

// A personal address, a bad address and a password without the full mix are
// refused before any email goes out.
func TestIntegrationSignupCode_RefusesBadInput(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()

	if status, body := e.request(t, "someone@gmail.com", "A-long-passw0rd"); status != http.StatusBadRequest || errCode(body) != "free_email" {
		t.Errorf("gmail: %d %v", status, body)
	}
	if status, _ := e.request(t, "not-an-address", "A-long-passw0rd"); status != http.StatusBadRequest {
		t.Errorf("bad address: %d", status)
	}
	if status, _ := e.request(t, "short@acme.test", "short"); status != http.StatusBadRequest {
		t.Errorf("short password: %d", status)
	}
	for _, pw := range []string{"long-enough-password", "NoSpecial123", "no-upper-1", "NO-LOWER-1", "No-number-here"} {
		if status, _ := e.request(t, "weak@acme.test", pw); status != http.StatusBadRequest {
			t.Errorf("password %q: %d, want 400", pw, status)
		}
	}
	if got := e.waiting(t, "weak@acme.test"); got != 0 {
		t.Errorf("waiting sign-ups after weak passwords = %d, want 0", got)
	}
	if got := len(e.mail.toList()); got != 0 {
		t.Errorf("emails sent = %d, want 0", got)
	}
}

// A new code waits a minute; it replaces the old one, which stops working.
func TestIntegrationSignupCode_NewCodeReplacesTheOld(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()
	const email = "again@acme.test"

	e.start(t, email, "A-long-passw0rd")
	e.setCode(t, email, "111111")
	if status, body := e.request(t, email, "A-long-passw0rd"); status != http.StatusTooManyRequests || errCode(body) != "too_soon" {
		t.Fatalf("second request at once: %d %v", status, body)
	}
	if got := len(e.mail.toList()); got != 1 {
		t.Fatalf("emails after a refused request = %d, want 1", got)
	}
	e.ageRequest(t, email)
	token := e.start(t, email, "Another-passw0rd")
	if status, body := e.verify(t, email, "111111", token); status != http.StatusBadRequest || errCode(body) != "invalid_code" {
		t.Errorf("the old code: %d %v, want 400 invalid_code", status, body)
	}
	if status, _ := e.verify(t, email, e.lastCode(t, email), token); status != http.StatusOK {
		t.Fatalf("the emailed new code: %d", status)
	}
	if status, _ := do(t, e.router, "POST", "/api/auth/login", "", map[string]string{"email": email, "password": "Another-passw0rd"}); status != http.StatusOK {
		t.Errorf("the newest password signs in: %d", status)
	}
}

// An expired code creates nothing and ends the sign-up.
func TestIntegrationSignupCode_ExpiredCode(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()
	const email = "late@acme.test"

	token := e.start(t, email, "A-long-passw0rd")
	code := e.lastCode(t, email)
	e.exec(t, `UPDATE signup_codes SET expires_at = now() - interval '1 second' WHERE email = $1`, email)
	if status, body := e.verify(t, email, code, token); status != http.StatusBadRequest || errCode(body) != "invalid_code" {
		t.Fatalf("expired code: %d %v", status, body)
	}
	if got := e.waiting(t, email); got != 0 {
		t.Errorf("waiting sign-ups = %d, want 0", got)
	}
	if _, err := e.q.GetUserByEmail(context.Background(), email); err == nil {
		t.Fatal("an account was created")
	}
}

// Only a server we host and share, with an email sender, takes password
// sign-ups; its sign-in options say so.
func TestIntegrationSignupCode_OnlyOnASharedServer(t *testing.T) {
	cases := []struct {
		name   string
		shared bool
		mail   *fakeSender
		open   bool
	}{
		{"shared", true, &fakeSender{}, true},
		{"own server", false, &fakeSender{}, false},
		{"no email sender", true, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, cleanup := newSignupCodeEnv(t, c.shared, c.mail)
			defer cleanup()
			_, cfg := do(t, e.router, "GET", "/api/auth/config", "", nil)
			if got := cfg["password_signup_enabled"]; got != c.open {
				t.Errorf("password_signup_enabled = %v, want %v", got, c.open)
			}
			if c.open {
				return
			}
			if status, _ := e.request(t, "closed@acme.test", "A-long-passw0rd"); status != http.StatusNotFound {
				t.Errorf("request: %d, want 404", status)
			}
			if status, _ := e.verify(t, "closed@acme.test", "123456", "token"); status != http.StatusNotFound {
				t.Errorf("verify: %d, want 404", status)
			}
			if got := e.waiting(t, "closed@acme.test"); got != 0 {
				t.Errorf("waiting sign-ups = %d, want 0", got)
			}
		})
	}
}
