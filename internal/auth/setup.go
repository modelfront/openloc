package auth

import (
	"errors"
	"net/http"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetup is the first-run setup of a server that is not set up yet: it
// creates the first organization and its owner, then signs the owner in.
// Open to anyone, with no session: whoever opens the setup page first becomes
// the owner, and so the server's instance admin. It refuses with 409
// setup_done once the server is set up, also after its first organization is
// deleted. Keys a visitor saved for Google or Microsoft before choosing a
// password stay on the server.
func (h *Handler) HandleSetup(w http.ResponseWriter, r *http.Request) {
	if !refuseCrossSite(w, r) {
		return
	}
	var req struct {
		OrgName  string `json:"org_name"`
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		// AcceptStoreTerms is the owner's tick on the Store Terms, for the
		// organization. Required.
		AcceptStoreTerms bool `json:"accept_store_terms"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	_, user, err := SetUpFirstOrg(r.Context(), h.pool, NewOrg{
		OrgName: req.OrgName, OwnerName: req.Name, Email: req.Email, Password: req.Password,
		AcceptStoreTerms: req.AcceptStoreTerms, StoreTermsVersion: h.storeTermsVersion(r.Context()),
	})
	var inputErr *InputError
	switch {
	case errors.As(err, &inputErr):
		httputil.BadRequest(w, inputErr.Error())
		return
	case errors.Is(err, ErrStoreTermsRequired):
		refuseStoreTerms(w)
		return
	case errors.Is(err, ErrSetupDone):
		httputil.ErrorCode(w, http.StatusConflict, "setup_done", "this server is already set up — sign in instead")
		return
	case errors.Is(err, ErrAccountExists):
		httputil.ErrorCode(w, http.StatusConflict, "account_exists", "an account for this email already exists")
		return
	case err != nil:
		logging.Error(r.Context(), err, "first-run setup failed", "auth-setup-failed")
		httputil.ServerError(w, "create", "organization")
		return
	}
	h.setCookie(w, r, setupCookie, "", -1)
	h.respondLoggedIn(w, r, user, SignInPassword)
}
