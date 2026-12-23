package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// An email change proved by Google or Microsoft starts at
// /api/auth/{google,microsoft}?purpose=email_change&from=settings from a
// signed-in browser (the app's only entry is Settings → Profile); any other
// `from` returns a refusal to /select-org. Its OAuth state is
//
//	ec.<from>.<user id>.<random>
//
// ("." is outside the base64url alphabet of the random part, and the state
// carries no invite). The state cookie binds it to this browser; the callback
// still requires the same user's live session.
const (
	emailChangeStatePrefix = "ec."
	emailChangeFromOrgs    = "o"
	emailChangeFromProfile = "s"
)

// emailChangeOAuth is a parsed email-change state.
type emailChangeOAuth struct {
	userID int64
	from   string
}

// backPath is the page the flow returns to on a refusal.
func (e emailChangeOAuth) backPath() string {
	if e.from == emailChangeFromProfile {
		return "/settings"
	}
	return "/select-org"
}

// emailChangeStateFor returns the state prefix for an email change started
// by r's browser session, or where to send the browser when it may not start
// one: no session, a demo visit, an operator in an org as an operator or as a
// member (the sign-in page), or a request another site started (back where
// the flow would return). Only the app's own pages start one: a link or a
// redirect from another site carries the session cookie on a top-level GET,
// and would change a signed-in person's email to the provider account they
// happen to be signed in to.
func (h *Handler) emailChangeStateFor(r *http.Request) (prefix, refusal string) {
	from := emailChangeFromOrgs
	if r.URL.Query().Get("from") == "settings" {
		from = emailChangeFromProfile
	}
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return "", emailChangeOAuth{from: from}.backPath() + "?email_change_error=email_change_refused"
	}
	claims, err := SessionClaims(r, h.jwtSecret, SessionUserLookup(h.queries))
	if err != nil || claims.Demo || claims.Impersonated {
		return "", signInPage(r.Context()) + "?error=session_ended"
	}
	return emailChangeStatePrefix + from + "." + strconv.FormatInt(claims.UserID, 10) + ".", ""
}

// parseEmailChangeState reads a state body emailChangeStateFor began.
func parseEmailChangeState(stateBody string) (emailChangeOAuth, bool) {
	rest, ok := strings.CutPrefix(stateBody, emailChangeStatePrefix)
	if !ok {
		return emailChangeOAuth{}, false
	}
	parts := strings.SplitN(rest, ".", 3)
	if len(parts) != 3 || (parts[0] != emailChangeFromOrgs && parts[0] != emailChangeFromProfile) {
		return emailChangeOAuth{}, false
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 {
		return emailChangeOAuth{}, false
	}
	return emailChangeOAuth{userID: id, from: parts[0]}, true
}

// finishEmailChangeOAuth makes the change to the address the provider
// verified, for the user the state names, only while the browser's session
// is still that user's. Success lands on the org picker with a fresh
// identity session; a refusal goes back where the flow started with
// ?email_change_error=<code>.
func (h *Handler) finishEmailChangeOAuth(w http.ResponseWriter, r *http.Request, ec emailChangeOAuth, newEmail string) {
	back := func(code string) {
		http.Redirect(w, r, h.here(r.Context(), ec.backPath()+"?email_change_error="+url.QueryEscape(code)), http.StatusTemporaryRedirect)
	}
	claims, err := SessionClaims(r, h.jwtSecret, SessionUserLookup(h.queries))
	if err != nil || claims.Demo || claims.Impersonated || claims.UserID != ec.userID {
		http.Redirect(w, r, h.here(r.Context(), signInPage(r.Context())+"?error=session_ended"), http.StatusTemporaryRedirect)
		return
	}
	user, err := h.queries.GetUser(r.Context(), ec.userID)
	if err != nil {
		reportEmailChangeFailure(r.Context(), fmt.Errorf("load user: %w", err))
		back("failed")
		return
	}
	if h.IsPlatformAdmin(user.Email) || h.IsPlatformAdmin(newEmail) {
		back("email_change_refused")
		return
	}
	if _, err := h.completeEmailChange(w, r, ec.userID, newEmail); err != nil {
		if _, code, _, ok := emailChangeErrorCode(err); ok {
			back(code)
			return
		}
		reportEmailChangeFailure(r.Context(), err)
		back("failed")
		return
	}
	http.Redirect(w, r, h.here(r.Context(), "/select-org?email_changed=1"), http.StatusTemporaryRedirect)
}

// reportEmailChangeFailure logs and reports a change through Google or
// Microsoft that failed for a reason the person did not cause. The browser is
// sent back with a redirect, never a 5xx, so the server-error report would
// never see it.
func reportEmailChangeFailure(ctx context.Context, err error) {
	logging.Error(ctx, err, "email change failed", "email-change-failed")
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class:     errtrack.ClassHTTPServerError,
		Message:   "email change through a sign-in provider failed",
		Subsystem: "auth",
		Event:     "email-change-oauth",
	})
}
