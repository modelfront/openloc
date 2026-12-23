package cms

import (
	"log/slog"
	"net/http"
	"net/url"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// SignInPage is the app page that finishes a connector sign-in: the vendor's
// callback lands there with the code and state.
const SignInPage = "/integrations/sign-in"

// HandleSignInStart is POST /api/integrations/sign-in (owner/admin): it
// returns the vendor's sign-in address for the browser.
func (h *Handler) HandleSignInStart(w http.ResponseWriter, r *http.Request) {
	var in SignInStart
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	u, err := h.svc.StartSignIn(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), in)
	if h.failed(w, r, err, "start", "sign-in") {
		return
	}
	httputil.Data(w, map[string]string{"url": u})
}

// HandleSignInFinish is POST /api/integrations/sign-in/finish (owner/admin):
// the sign-in page sends the code and state the vendor returned, and gets
// the connection.
func (h *Handler) HandleSignInFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	if err := httputil.Decode(r, &in); err != nil || in.State == "" || in.Code == "" {
		httputil.BadRequest(w, "state and code are required")
		return
	}
	ctx := r.Context()
	c, err := h.svc.FinishSignIn(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), in.State, in.Code)
	if h.failed(w, r, err, "finish", "sign-in") {
		return
	}
	h.writeConnection(w, r, c, http.StatusOK)
}

// SignInCallback is GET SignInCallbackPath, public: the address
// registered with the vendor's app. A sign-in another of our hosts started
// (its state carries that host) is forwarded there; any other goes to the
// sign-in page on this host, which finishes it as the signed-in admin. Only
// the OAuth parameters travel on.
func SignInCallback(relay auth.OAuthRelay) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		signInCallback(relay, w, r)
	}
}

func signInCallback(relay auth.OAuthRelay, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rest, elsewhere, target := relay.SplitState(q.Get("state"), SignInCallbackPath)
	params := auth.RelayedQuery(q)
	if elsewhere {
		if target == "" {
			logging.Warn(r.Context(), nil, "refused to relay a connector sign-in to an unknown host", "cms-sign-in-relay-refused")
			http.Redirect(w, r, SignInPage+"?"+url.Values{"error": {"invalid_state"}}.Encode(), http.StatusSeeOther)
			return
		}
		host := target
		if u, err := url.Parse(target); err == nil {
			host = u.Host
		}
		logging.Info(r.Context(), "relaying a connector sign-in to the host that started it", "cms-sign-in-relay",
			slog.String("oauth.relay_host", host))
		http.Redirect(w, r, target+"?"+params.Encode(), http.StatusSeeOther)
		return
	}
	if params.Has("state") {
		params.Set("state", rest)
	}
	http.Redirect(w, r, SignInPage+"?"+params.Encode(), http.StatusSeeOther)
}
