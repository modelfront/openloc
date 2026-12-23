package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openloc/pkg/extsdk"
)

const (
	// tokenEarly renews an access token this long before it expires, so a
	// call that starts just before expiry does not fail halfway.
	tokenEarly = 5 * time.Minute
	// minTokenLife is the cache time when the token server states a
	// lifetime shorter than tokenEarly.
	minTokenLife = time.Minute
	// noLifetimeTokenLife is the cache time when the token server states no
	// lifetime at all: such a token often lives until it is revoked, so a
	// short cache would only pile up live tokens. A vendor 401 drops it
	// sooner.
	noLifetimeTokenLife = time.Hour
	maxTokenBody        = 64 << 10
)

// validateAuth checks the auth block: a known type, an https token URL on an
// allowed host, and a declared config field for the client id.
func validateAuth(m extsdk.Manifest) error {
	a := m.Auth
	if a == nil {
		return nil
	}
	if a.Type != extsdk.AuthOAuthClientCredentials {
		return fmt.Errorf("auth.type must be %q", extsdk.AuthOAuthClientCredentials)
	}
	if rest, ok := strings.CutPrefix(a.TokenURL, BaseURLHost); ok {
		if !strings.HasPrefix(rest, "/") {
			return fmt.Errorf("auth.token_url must have a path after %s", BaseURLHost)
		}
		if !hostListed(m.AllowedHosts, BaseURLHost) {
			return fmt.Errorf("auth.token_url on %s needs it in allowed_hosts", BaseURLHost)
		}
	} else {
		u, err := httpsURL(a.TokenURL)
		if err != nil {
			return fmt.Errorf("auth.token_url: %w", err)
		}
		if u.User != nil || !hostListed(m.AllowedHosts, strings.ToLower(u.Host)) {
			return fmt.Errorf("auth.token_url host %s must be listed in allowed_hosts", u.Host)
		}
	}
	for _, f := range m.Config {
		if f.Key == a.ClientIDField {
			if !f.Required {
				return fmt.Errorf("auth.client_id_field %q must be a required config field", f.Key)
			}
			return nil
		}
	}
	return fmt.Errorf("auth.client_id_field %q must name a config field", a.ClientIDField)
}

func hostListed(hosts []string, host string) bool {
	for _, h := range hosts {
		if h == host {
			return true
		}
	}
	return false
}

// tokenURL is the manifest's token URL, with a leading BaseURLHost
// replaced by the call's endpoint; "" when that endpoint is not saved.
func tokenURL(c Call) string {
	rest, ok := strings.CutPrefix(c.Manifest.Auth.TokenURL, BaseURLHost)
	if !ok {
		return c.Manifest.Auth.TokenURL
	}
	if c.BaseURL == "" {
		return ""
	}
	return strings.TrimRight(c.BaseURL, "/") + rest
}

// tokenKey keys the cache like limiterFor keys limiters: the extension and a
// hash of everything that decides the token, never the secret itself.
func tokenKey(c Call) string {
	a := c.Manifest.Auth
	sum := sha256.Sum256([]byte(c.ClientID + "\x00" + c.Token + "\x00" + tokenURL(c) + "\x00" + a.Scope))
	return c.Manifest.ID + "\x00" + hex.EncodeToString(sum[:])
}

// forgetToken drops c's cached access token.
func (rt *Runtime) forgetToken(c Call) {
	rt.tokens.Drop(tokenKey(c))
}

// accessToken returns a cached access token for c, or trades the client id
// and secret for a new one. A refusal is a CallError carrying the token
// server's status, so callers treat it like any vendor refusal; the token
// server's body is never passed on, since it may echo the secret.
func (rt *Runtime) accessToken(ctx context.Context, c Call, env *callEnv) (string, error) {
	tok, _, err := rt.accessTokenCached(ctx, c, env)
	return tok, err
}

// accessTokenCached is accessToken, and says whether the token came from the
// cache rather than from the token server just now.
func (rt *Runtime) accessTokenCached(ctx context.Context, c Call, env *callEnv) (string, bool, error) {
	key := tokenKey(c)
	if tok, ok := rt.tokens.Get(key); ok {
		return tok, true, nil
	}
	tok, err := rt.newAccessToken(ctx, c, env, key)
	return tok, false, err
}

// newAccessToken trades the client id and secret for a new access token and
// caches it under key.
func (rt *Runtime) newAccessToken(ctx context.Context, c Call, env *callEnv, key string) (string, error) {
	a := c.Manifest.Auth
	if c.ClientID == "" {
		return "", &CallError{hostText: true, Msg: "the client ID is missing"}
	}
	tokURL := tokenURL(c)
	if tokURL == "" {
		return "", &CallError{hostText: true, Msg: "no endpoint is saved, so there is no address to get an access token from"}
	}
	u, err := url.Parse(tokURL)
	if err != nil || !env.allowed(u) {
		return "", &CallError{hostText: true, Msg: "the token address is not allowed"}
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.ClientID}, "client_secret": {c.Token}}
	if a.Scope != "" {
		form.Set("scope", a.Scope)
	}
	if env.limiter != nil {
		if err := env.limiter.Wait(ctx); err != nil {
			return "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := env.httpClient().Do(req)
	if err != nil {
		return "", &CallError{hostText: true, Msg: "the token server did not answer", VendorUnreachable: ctx.Err() == nil}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenBody))
	if err != nil {
		return "", &CallError{hostText: true, Msg: "the token server answer could not be read", VendorStatus: resp.StatusCode}
	}
	onSetAddress := strings.HasPrefix(a.TokenURL, BaseURLHost)
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("the token server answered %d", resp.StatusCode)
		wrong := onSetAddress && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed ||
			resp.StatusCode >= 300 && resp.StatusCode < 400)
		if !wrong && resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			msg = "the client ID or secret was refused"
		}
		return "", &CallError{hostText: true, Msg: msg, VendorStatus: resp.StatusCode, WrongAddress: wrong}
	}
	var out struct {
		AccessToken string      `json:"access_token"`
		ExpiresIn   json.Number `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", &CallError{hostText: true, Msg: "the token server sent no access token", VendorStatus: resp.StatusCode, WrongAddress: onSetAddress}
	}
	life := noLifetimeTokenLife
	if secs, err := out.ExpiresIn.Int64(); err == nil {
		life = max(time.Duration(secs)*time.Second-tokenEarly, minTokenLife)
	}
	rt.tokens.Put(key, out.AccessToken, time.Now().Add(life))
	return out.AccessToken, nil
}
