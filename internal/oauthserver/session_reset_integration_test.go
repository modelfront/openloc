package oauthserver_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/oauthserver"
)

// A browser session from before a password reset opens neither the consent
// screen nor the decision: both send the browser to sign in again, and no
// code is issued.
func TestIntegrationOAuthAuthorizeRefusesASessionFromBeforeAPasswordReset(t *testing.T) {
	f := newFixture(t)
	q := url.Values{
		"client_id": {f.clientID}, "redirect_uri": {f.redirect},
		"response_type": {"code"}, "state": {"xyz"}, "scope": {"read"},
		"code_challenge": {oauthserver.PKCEChallengeForTest(verifier)}, "code_challenge_method": {"S256"},
	}
	session := f.session()
	consent := f.do("GET", "/oauth/authorize?"+q.Encode(), nil, session)
	if consent.Code != http.StatusOK {
		t.Fatalf("consent before the reset: %d", consent.Code)
	}
	m := csrfRe.FindStringSubmatch(consent.Body.String())
	if m == nil {
		t.Fatal("no csrf field")
	}
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE users SET password_changed_at = now() + interval '2 seconds' WHERE id = $1`, f.owner.ID); err != nil {
		t.Fatal(err)
	}

	toLogin := func(label string, code int, loc string) {
		t.Helper()
		if code != http.StatusFound || !strings.HasPrefix(loc, "/login") {
			t.Errorf("%s: %d to %q, want a redirect to /login", label, code, loc)
		}
	}
	rec := f.do("GET", "/oauth/authorize?"+q.Encode(), nil, session)
	toLogin("consent screen", rec.Code, rec.Header().Get("Location"))

	form := url.Values{}
	for k, v := range q {
		form[k] = v
	}
	form.Set("csrf", m[1])
	form.Set("decision", "approve")
	form.Set("tenant_id", fmt.Sprint(f.tenantA.ID))
	rec = f.do("POST", "/oauth/authorize", strings.NewReader(form.Encode()), session)
	toLogin("decision", rec.Code, rec.Header().Get("Location"))

	// After the sign-in the browser comes back to the consent screen with the
	// app's request, without the form's own fields.
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	next, err := url.Parse(loc.Query().Get("next"))
	if err != nil {
		t.Fatal(err)
	}
	back := next.Query()
	if next.Path != "/oauth/authorize" || back.Get("client_id") != f.clientID || back.Get("state") != q.Get("state") {
		t.Errorf("after sign-in the browser goes to %q, want the consent screen with the app's request", next.String())
	}
	if back.Has("csrf") || back.Has("decision") || back.Has("tenant_id") {
		t.Errorf("the way back carries form fields: %q", next.String())
	}
}

// usersDown is a querier whose user lookup fails as a database outage does.
type usersDown struct{ db.Querier }

func (usersDown) GetActiveUser(context.Context, int64) (db.User, error) {
	return db.User{}, errors.New("connection refused")
}

// When the session's user cannot be checked (the database failed), the
// consent screen and the decision both send the browser to sign in again and
// no code is issued: the unchecked session grants nothing.
func TestIntegrationOAuthAuthorizeRefusesASessionItCannotCheck(t *testing.T) {
	f := newFixture(t)
	q := url.Values{
		"client_id": {f.clientID}, "redirect_uri": {f.redirect},
		"response_type": {"code"}, "state": {"xyz"}, "scope": {"read"},
		"code_challenge": {oauthserver.PKCEChallengeForTest(verifier)}, "code_challenge_method": {"S256"},
	}
	session := f.session()
	consent := f.do("GET", "/oauth/authorize?"+q.Encode(), nil, session)
	if consent.Code != http.StatusOK {
		t.Fatalf("consent with a working database: %d", consent.Code)
	}
	m := csrfRe.FindStringSubmatch(consent.Body.String())
	if m == nil {
		t.Fatal("no csrf field")
	}

	down := oauthserver.NewServer(usersDown{f.q}, jwtSecret, "https://app.example.com")
	r := chi.NewRouter()
	r.Get("/oauth/authorize", down.HandleAuthorize)
	r.Post("/oauth/authorize", down.HandleAuthorize)
	send := func(method, path string, body *strings.Reader) *httptest.ResponseRecorder {
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, path, body)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		for k, v := range session {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	toLogin := func(label string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || !strings.HasPrefix(loc, "/login") {
			t.Errorf("%s: %d to %q, want a redirect to /login", label, rec.Code, loc)
		}
	}
	toLogin("consent screen", send("GET", "/oauth/authorize?"+q.Encode(), nil))

	form := url.Values{}
	for k, v := range q {
		form[k] = v
	}
	form.Set("csrf", m[1])
	form.Set("decision", "approve")
	form.Set("tenant_id", fmt.Sprint(f.tenantA.ID))
	toLogin("decision", send("POST", "/oauth/authorize", strings.NewReader(form.Encode())))

	var codes int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM oauth_auth_codes`).Scan(&codes); err != nil {
		t.Fatal(err)
	}
	if codes != 0 {
		t.Errorf("%d authorization codes issued, want none", codes)
	}
}
