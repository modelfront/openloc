package auth

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"openloc/internal/envfile"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// setupCookie carries a Google or Microsoft setup from the setup page through
// the provider's sign-in to the callback, which creates the organization.
const (
	setupCookie    = "openloc_setup"
	setupCookieAge = 30 * time.Minute
)

// setupState is what the setup cookie holds. It is signed with a key of its
// own, not secret.
type setupState struct {
	jwt.RegisteredClaims
	OrgName  string `json:"org"`
	Provider string `json:"provider"`
}

// envKeys are the env file keys of each provider's client ID and secret.
var envKeys = map[string][2]string{
	SignInGoogle:    {"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"},
	SignInMicrosoft: {"MICROSOFT_CLIENT_ID", "MICROSOFT_CLIENT_SECRET"},
}

// SetSetupEnvFile names the env file the setup page writes provider keys to;
// "" means it cannot save them. Keys the file holds for a provider the
// environment left off are used at once, so keys saved by an earlier setup
// work even where the file is not loaded into the environment (development).
func (h *Handler) SetSetupEnvFile(path string) error {
	h.setupEnvFile = path
	if path == "" || h.oauth == nil {
		return nil
	}
	content, err := os.ReadFile(path)
	// A file the app may not read is normal on Linux (mode 600, owned by the
	// host user); the setup page then says it cannot save keys.
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	saved := envfile.Parse(content)
	for provider, keys := range envKeys {
		id, secret := saved[keys[0]], saved[keys[1]]
		if id != "" && secret != "" && !h.oauth.Enabled(provider) {
			h.oauth.set(provider, id, secret)
		}
	}
	return nil
}

// setupSaveProblem says why the setup page cannot save provider keys:
// "" (it can), "no_env_file" or "not_writable".
func (h *Handler) setupSaveProblem() string {
	if h.setupEnvFile == "" {
		return "no_env_file"
	}
	f, err := os.OpenFile(h.setupEnvFile, os.O_WRONLY, 0)
	if err != nil {
		return "not_writable"
	}
	f.Close()
	return ""
}

// setupProvidersView is what the setup page needs to offer Google and
// Microsoft, on /api/auth/config until the server is set up.
func (h *Handler) setupProvidersView(r *http.Request) map[string]any {
	view := map[string]any{"save_problem": h.setupSaveProblem()}
	for _, p := range []string{SignInGoogle, SignInMicrosoft} {
		// The client ID is public (it is in every sign-in link); the secret
		// never leaves the server.
		id, _ := h.oauth.keys(p)
		view[p] = map[string]any{
			"preset":       h.oauth.FromEnv(p),
			"redirect_url": h.oauth.RedirectURL(p),
			"client_id":    id,
			"secret_saved": id != "",
		}
	}
	if st, ok := h.readSetupCookie(r); ok {
		view["pending"] = map[string]any{"org_name": st.OrgName, "provider": st.Provider}
	}
	return view
}

// HandleSetupProvider is the Google or Microsoft branch of first-run setup:
// it saves the provider's keys to the env file and to the running server,
// then sends the visitor to the provider. The callback creates the
// organization and its owner (finishSetupOAuth). Open to anyone, with no
// session, only until the server is set up; keys that came from the
// environment are kept and the fields are ignored. An empty secret keeps the
// saved one for the saved client ID, and unchanged keys are not written again.
func (h *Handler) HandleSetupProvider(w http.ResponseWriter, r *http.Request) {
	if !refuseCrossSite(w, r) {
		return
	}
	var req struct {
		OrgName      string `json:"org_name"`
		Provider     string `json:"provider"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		// AcceptStoreTerms is the owner's tick on the Store Terms, for the
		// organization. Required.
		AcceptStoreTerms bool `json:"accept_store_terms"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	orgName := strings.TrimSpace(req.OrgName)
	keys, known := envKeys[req.Provider]
	switch {
	case orgName == "":
		httputil.BadRequest(w, "organization name is required")
		return
	case !known:
		httputil.BadRequest(w, "provider must be google or microsoft")
		return
	case !req.AcceptStoreTerms:
		refuseStoreTerms(w)
		return
	}
	preset := h.oauth.FromEnv(req.Provider)
	savedID, savedSecret := h.oauth.keys(req.Provider)
	id, secret := strings.TrimSpace(req.ClientID), strings.TrimSpace(req.ClientSecret)
	if secret == "" && id == savedID {
		secret = savedSecret
	}
	write := !preset && (id != savedID || secret != savedSecret)
	if !preset {
		if id == "" || secret == "" {
			httputil.BadRequest(w, "client ID and client secret are required")
			return
		}
		if problem := h.setupSaveProblem(); write && problem != "" {
			httputil.ErrorCode(w, http.StatusConflict, problem, "this server cannot save sign-in keys")
			return
		}
	}

	err := withOpenSetup(r.Context(), h.pool, func() error {
		if !write {
			return nil
		}
		if err := envfile.Set(h.setupEnvFile, map[string]string{keys[0]: id, keys[1]: secret}); err != nil {
			return err
		}
		h.oauth.set(req.Provider, id, secret)
		return nil
	})
	switch {
	case errors.Is(err, ErrSetupDone):
		httputil.ErrorCode(w, http.StatusConflict, "setup_done", "this server is already set up — sign in instead")
		return
	case errors.Is(err, envfile.ErrValue):
		httputil.BadRequest(w, "the client ID or secret has a character this server cannot save (a quote or a line break)")
		return
	case err != nil:
		logging.Error(r.Context(), err, "saving sign-in keys failed", "auth-setup-provider-failed")
		httputil.ErrorCode(w, http.StatusInternalServerError, "not_saved", "the server could not save the keys")
		return
	}

	if err := h.setSetupCookie(w, r, orgName, req.Provider, time.Now().Add(setupCookieAge)); err != nil {
		logging.Error(r.Context(), err, "signing the setup cookie failed", "auth-setup-cookie-failed")
		httputil.ServerError(w, "start", "sign-in")
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]any{"redirect": "/api/auth/" + req.Provider})
}

// finishSetupOAuth creates the first organization for the person the provider
// verified, when the setup cookie names this provider. It reports whether it
// answered the request; false means the normal sign-in goes on (no setup
// cookie, or the server is already set up).
func (h *Handler) finishSetupOAuth(w http.ResponseWriter, r *http.Request, provider string, user *oauthUser) bool {
	st, ok := h.readSetupCookie(r)
	if !ok || st.Provider != provider {
		return false
	}
	_, owner, err := SetUpFirstOrg(r.Context(), h.pool, NewOrg{
		OrgName: st.OrgName, OwnerName: user.Name, Email: user.Email, ProviderVerified: true,
		// Only a setup with the tick gets a cookie (HandleSetupProvider).
		AcceptStoreTerms: true, StoreTermsVersion: h.storeTermsVersion(r.Context()),
	})
	if errors.Is(err, ErrSetupDone) {
		h.setCookie(w, r, setupCookie, "", -1)
		return false
	}
	if err != nil {
		logging.Error(r.Context(), err, "first-run setup with a sign-in provider failed", "auth-setup-oauth-failed")
		h.failSetup(w, r, "server_error")
		return true
	}
	h.setCookie(w, r, setupCookie, "", -1)
	token, redirect, err := h.tokenForLanding(r.Context(), owner.ID, provider)
	if err != nil {
		// The organization exists now, so the setup page is gone: the owner
		// signs in again from the sign-in page.
		logging.Error(r.Context(), err, "signing in the first owner failed", "auth-setup-oauth-token-failed")
		http.Redirect(w, r, h.here(r.Context(), "/login?error=token_failed"), http.StatusTemporaryRedirect)
		return true
	}
	h.setTokenCookie(w, r, token)
	http.Redirect(w, r, h.here(r.Context(), redirect), http.StatusTemporaryRedirect)
	return true
}

// inOpenSetup reports whether r carries a valid setup cookie and the server
// is still not set up; once it is, a failed sign-in goes to the sign-in page.
func (h *Handler) inOpenSetup(r *http.Request) bool {
	if _, ok := h.readSetupCookie(r); !ok {
		return false
	}
	done, err := h.queries.SetupDone(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "setup check failed", "auth-setup-check-failed")
		return false
	}
	return !done
}

// failSetup sends a visitor whose provider sign-in failed during setup back to
// the setup page, which keeps their choices (the setup cookie stays).
func (h *Handler) failSetup(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, h.here(r.Context(), "/setup?error="+url.QueryEscape(code)), http.StatusTemporaryRedirect)
}

func (h *Handler) setupCookieKey() []byte { return []byte(h.jwtSecret + ":first-run-setup") }

func (h *Handler) setSetupCookie(w http.ResponseWriter, r *http.Request, orgName, provider string, expires time.Time) error {
	st := setupState{
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(expires)},
		OrgName:          orgName,
		Provider:         provider,
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, st).SignedString(h.setupCookieKey())
	if err != nil {
		return err
	}
	h.setCookie(w, r, setupCookie, signed, int(setupCookieAge.Seconds()))
	return nil
}

// readSetupCookie returns the setup cookie's state when it is signed by this
// server and not expired.
func (h *Handler) readSetupCookie(r *http.Request) (setupState, bool) {
	c, err := r.Cookie(setupCookie)
	if err != nil {
		return setupState{}, false
	}
	var st setupState
	tok, err := jwt.ParseWithClaims(c.Value, &st, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return h.setupCookieKey(), nil
	}, jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return setupState{}, false
	}
	return st, true
}

// refuseCrossSite answers 403 to a setup request another site started: it
// must be JSON (a cross-site form or text/plain POST is not), and a browser's
// Sec-Fetch-Site, when sent, must say the app's own page. Without this, any
// site the installing person opens could set up their server. It reports
// whether the request may go on.
func refuseCrossSite(w http.ResponseWriter, r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	site := r.Header.Get("Sec-Fetch-Site")
	if ct != "application/json" || (site != "" && site != "same-origin" && site != "none") {
		httputil.ErrorCode(w, http.StatusForbidden, "cross_site", "setup must be done from this server's own setup page")
		return false
	}
	return true
}
