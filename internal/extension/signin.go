package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openloc/pkg/extsdk"
)

// TokenSource gives a call its vendor access token when the connection was
// made by signing in (extsdk.SignIn): the owner of the connection keeps the
// refresh token and renews. renew asks for a new access token, because the
// vendor refused the last one.
type TokenSource interface {
	Token(ctx context.Context, renew bool) (string, error)
	// LimitKey names the connection: its calls share one
	// requests_per_second, apart from every other connection's.
	LimitKey() string
}

// ErrSignInLost means the vendor no longer accepts the connection's refresh
// token (revoked, expired, a refreshed sandbox): only signing in again helps.
var ErrSignInLost = errors.New("the sign-in is no longer valid")

// validateSignIn checks the sign_in block: paths, and https logins whose
// hosts are in allowed_hosts.
func validateSignIn(m extsdk.Manifest) error {
	s := m.SignIn
	if s == nil {
		return nil
	}
	if !IsConnector(m) {
		return errors.New("sign_in is only for a cms_connector")
	}
	for name, p := range map[string]string{"authorize_path": s.AuthorizePath, "token_path": s.TokenPath} {
		if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "?#") {
			return fmt.Errorf("sign_in.%s must be a path starting with /", name)
		}
	}
	if len(s.Logins) == 0 {
		return errors.New("sign_in.logins must list at least one login")
	}
	for _, l := range s.Logins {
		if strings.TrimSpace(l.Label) == "" {
			return errors.New("sign_in.logins: every login needs a label")
		}
		u, err := httpsURL(l.URL)
		if err != nil || u.Path != "" && u.Path != "/" || u.User != nil || u.RawQuery != "" {
			return fmt.Errorf("sign_in.logins: %q must be an https address with no path", l.URL)
		}
		if !hostListed(m.AllowedHosts, strings.ToLower(u.Host)) {
			return fmt.Errorf("sign_in.logins: host %s must be listed in allowed_hosts", u.Host)
		}
	}
	if s.BaseURLField != "" && !hostListed(m.AllowedHosts, BaseURLHost) {
		return fmt.Errorf("sign_in.base_url_field needs %s in allowed_hosts", BaseURLHost)
	}
	return nil
}

// SignInLogin returns the manifest's login with this URL, or false.
func SignInLogin(m extsdk.Manifest, login string) (extsdk.Login, bool) {
	if m.SignIn == nil {
		return extsdk.Login{}, false
	}
	for _, l := range m.SignIn.Logins {
		if strings.TrimRight(l.URL, "/") == strings.TrimRight(login, "/") {
			return l, true
		}
	}
	return extsdk.Login{}, false
}

// IsSignInHost reports whether host is one the manifest lists for signing in.
func IsSignInHost(m extsdk.Manifest, host string) bool {
	if m.SignIn == nil {
		return false
	}
	for _, l := range m.SignIn.Logins {
		if u, err := httpsURL(l.URL); err == nil && strings.ToLower(u.Host) == host {
			return true
		}
	}
	return false
}

// AuthorizeURL is the address the admin's browser goes to to sign in.
func AuthorizeURL(m extsdk.Manifest, login, clientID, redirectURI, state, challenge string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirectURI},
		"state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	if m.SignIn.Scope != "" {
		q.Set("scope", m.SignIn.Scope)
	}
	return strings.TrimRight(login, "/") + m.SignIn.AuthorizePath + "?" + q.Encode()
}

// SignInTokens is a token server's answer to a code or refresh request.
type SignInTokens struct {
	AccessToken string
	// RefreshToken is "" when the server keeps the old one (no rotation).
	RefreshToken string
	Expires      time.Time
	// BaseURL is the account's own address from the manifest's
	// base_url_field, "" when the manifest names none.
	BaseURL string
}

// ExchangeCode trades an authorization code for tokens.
func (rt *Runtime) ExchangeCode(ctx context.Context, m extsdk.Manifest, login, clientID, redirectURI, code, verifier string) (SignInTokens, error) {
	return rt.signInToken(ctx, m, login, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {redirectURI}, "code_verifier": {verifier},
	})
}

// RefreshToken trades a refresh token for a new access token (and, on a
// server that rotates them, a new refresh token). A refused refresh token
// is ErrSignInLost.
func (rt *Runtime) RefreshToken(ctx context.Context, m extsdk.Manifest, login, clientID, refresh string) (SignInTokens, error) {
	return rt.signInToken(ctx, m, login, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID},
	})
}

func (rt *Runtime) signInToken(ctx context.Context, m extsdk.Manifest, login string, form url.Values) (SignInTokens, error) {
	if m.SignIn == nil {
		return SignInTokens{}, errors.New("the integration has no sign_in")
	}
	l, ok := SignInLogin(m, login)
	if !ok {
		return SignInTokens{}, &CallError{hostText: true, Msg: "the sign-in address is not one the integration lists"}
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	tokURL := strings.TrimRight(l.URL, "/") + m.SignIn.TokenPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokURL, strings.NewReader(form.Encode()))
	if err != nil {
		return SignInTokens{}, fmt.Errorf("token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := *rt.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return SignInTokens{}, &CallError{hostText: true, Msg: "the sign-in server did not answer", VendorUnreachable: ctx.Err() == nil}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenBody))
	if err != nil {
		return SignInTokens{}, &CallError{hostText: true, Msg: "the sign-in server's answer could not be read", VendorStatus: resp.StatusCode}
	}
	var out map[string]any
	if json.Unmarshal(body, &out) != nil {
		out = nil // not JSON: handled as an answer with no token
	}
	if resp.StatusCode != http.StatusOK {
		// Only the OAuth error code is kept: the rest of the body may echo the request.
		if code, _ := out["error"].(string); code == "invalid_grant" {
			return SignInTokens{}, ErrSignInLost
		}
		return SignInTokens{}, &CallError{hostText: true, Msg: fmt.Sprintf("the sign-in server answered %d", resp.StatusCode), VendorStatus: resp.StatusCode}
	}
	t := SignInTokens{}
	t.AccessToken, _ = out["access_token"].(string)
	t.RefreshToken, _ = out["refresh_token"].(string)
	if t.AccessToken == "" {
		return SignInTokens{}, &CallError{hostText: true, Msg: "the sign-in server sent no access token", VendorStatus: resp.StatusCode}
	}
	life := noLifetimeTokenLife
	if secs, ok := out["expires_in"].(float64); ok {
		life = max(time.Duration(secs)*time.Second-tokenEarly, minTokenLife)
	}
	t.Expires = time.Now().Add(life)
	if f := m.SignIn.BaseURLField; f != "" {
		raw, _ := out[f].(string)
		u, err := httpsURL(raw)
		if err != nil || u.User != nil || u.Path != "" && u.Path != "/" {
			return SignInTokens{}, &CallError{hostText: true, Msg: "the sign-in server sent no usable account address"}
		}
		t.BaseURL = "https://" + strings.ToLower(u.Host)
	}
	return t, nil
}

// ExchangeCode trades a sign-in's authorization code for tokens.
func (s *Service) ExchangeCode(ctx context.Context, inst Installed, login, clientID, redirectURI, code, verifier string) (SignInTokens, error) {
	return s.rt.ExchangeCode(ctx, inst.Manifest, login, clientID, redirectURI, code, verifier)
}

// RefreshToken renews a signed-in connection's access token.
func (s *Service) RefreshToken(ctx context.Context, inst Installed, login, clientID, refresh string) (SignInTokens, error) {
	return s.rt.RefreshToken(ctx, inst.Manifest, login, clientID, refresh)
}
