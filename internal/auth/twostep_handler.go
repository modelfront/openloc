package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Two-step sign-in routes. The ones a signed-in person uses are identity
// routes (RequireIdentity): they work while an organization's sign-in rule
// refuses the session, so the person can meet it in place. Each is for the
// person's own account: any signed-in member.

type twoStepCodeBody struct {
	Code string `json:"code"`
}

// twoStepUser loads the session's own user for a two-step route. An
// operator's or demo session acts for someone else: refused (403).
func (h *Handler) twoStepUser(w http.ResponseWriter, r *http.Request) (db.User, bool) {
	if c, ok := ClaimsFromContext(r.Context()); !ok || c == nil || c.Impersonated || c.Demo {
		httputil.Error(w, http.StatusForbidden, "two-step sign-in can only be changed on your own account")
		return db.User{}, false
	}
	u, err := h.queries.GetUser(r.Context(), UserIDFromContext(r.Context()))
	if err != nil {
		httputil.DBError(w, err, "user")
		return db.User{}, false
	}
	return u, true
}

// writeCodeError answers a refused code: 400 for a wrong code, 429 after too
// many, 409 when two-step sign-in is off, 503 without AI_SECRETS_KEY, 500
// otherwise.
func writeCodeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errTwoStepCode):
		httputil.ErrorCode(w, http.StatusBadRequest, "wrong_code", "That code is not right. Try again.")
	case errors.Is(err, errTwoStepLocked):
		httputil.ErrorCode(w, http.StatusTooManyRequests, "too_many_codes", "Too many wrong codes. Try again later.")
	case errors.Is(err, errTwoStepOff):
		httputil.ErrorCode(w, http.StatusConflict, "two_step_off", "Two-step sign-in is off.")
	case errors.Is(err, errNoTwoStepBox):
		httputil.Error(w, http.StatusServiceUnavailable, "two-step sign-in is not available on this server")
	default:
		logging.Error(r.Context(), err, "two-step code check failed", "two-step-check-failed")
		httputil.ServerError(w, "check", "code")
	}
}

// reissueSession gives the request's session a new sign-in method and
// returns the new token (also set as the cookie). The sign-in time stays.
func (h *Handler) reissueSession(w http.ResponseWriter, r *http.Request, method string) (string, error) {
	claims, _ := ClaimsFromContext(r.Context())
	s := Session{At: SessionOf(r.Context()).At, Method: method}
	var token string
	var err error
	if claims.Scope == ScopeTenant {
		token, err = GenerateTokenSince(s, claims.UserID, claims.TenantID, claims.Role, h.jwtSecret, tokenExpiry)
	} else {
		token, err = GenerateIdentityTokenSince(s, claims.UserID, h.jwtSecret)
	}
	if err != nil {
		return "", err
	}
	h.setTokenCookie(w, r, token)
	return token, nil
}

// HandleTwoStepStatus is GET /api/auth/two-step: whether it is on, and how
// many backup codes are left.
func (h *Handler) HandleTwoStepStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := h.twoStepUser(w, r)
	if !ok {
		return
	}
	left, err := h.queries.CountUnusedRecoveryCodes(r.Context(), u.ID)
	if err != nil {
		httputil.ServerError(w, "count", "backup codes")
		return
	}
	requiredBy, err := h.twoStepRequiredBy(r.Context(), u.ID)
	if httputil.ServiceError(w, err, "list", "organizations") {
		return
	}
	httputil.Data(w, map[string]any{
		"enabled": twoStepEnabled(u), "backup_codes_left": left, "available": h.secretBox != nil,
		// The organizations that require it of this person: it can't be
		// turned off while one does.
		"required_by": requiredBy,
	})
}

// twoStepRequiredBy names the organizations whose sign-in rules require
// two-step sign-in of userID.
func (h *Handler) twoStepRequiredBy(ctx context.Context, userID int64) ([]string, error) {
	rows, err := h.queries.ListTwoStepRequiringOrgs(ctx, userID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names, nil
}

// HandleTwoStepSetup is POST /api/auth/two-step/setup: a new authenticator
// secret, pending until HandleTwoStepEnable confirms a first code. The QR
// code and the secret are shown once.
func (h *Handler) HandleTwoStepSetup(w http.ResponseWriter, r *http.Request) {
	u, ok := h.twoStepUser(w, r)
	if !ok {
		return
	}
	if h.secretBox == nil {
		writeCodeError(w, r, errNoTwoStepBox)
		return
	}
	if twoStepEnabled(u) {
		httputil.ErrorCode(w, http.StatusConflict, "two_step_on", "Two-step sign-in is on already.")
		return
	}
	key, err := newTOTPKey(u.Email)
	if err != nil {
		httputil.ServerError(w, "generate", "secret")
		return
	}
	qr, err := totpQRCode(key)
	if err != nil {
		httputil.ServerError(w, "generate", "QR code")
		return
	}
	enc, err := h.secretBox.Encrypt(key.Secret())
	if err != nil {
		httputil.ServerError(w, "encrypt", "secret")
		return
	}
	if err := h.queries.SetTOTPPending(r.Context(), db.SetTOTPPendingParams{ID: u.ID, Secret: &enc}); err != nil {
		httputil.ServerError(w, "save", "secret")
		return
	}
	httputil.Data(w, map[string]any{"secret": key.Secret(), "otpauth_url": key.URL(), "qr_code": qr})
}

// HandleTwoStepEnable is POST /api/auth/two-step/enable {code}: the first
// code confirms the pending setup. Answers the backup codes (shown once) and
// a session that counts as a two-step sign-in.
func (h *Handler) HandleTwoStepEnable(w http.ResponseWriter, r *http.Request) {
	u, ok := h.twoStepUser(w, r)
	if !ok {
		return
	}
	var req twoStepCodeBody
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if h.secretBox == nil {
		writeCodeError(w, r, errNoTwoStepBox)
		return
	}
	if twoStepEnabled(u) {
		httputil.ErrorCode(w, http.StatusConflict, "two_step_on", "Two-step sign-in is on already.")
		return
	}
	if u.TotpPendingSecretEncrypted == nil {
		httputil.ErrorCode(w, http.StatusConflict, "no_setup", "Start the setup first.")
		return
	}
	secret, err := h.secretBox.Decrypt(*u.TotpPendingSecretEncrypted)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	var step int64
	if err := h.countCodeTry(r.Context(), u, func() (bool, error) {
		var ok bool
		step, ok = matchTOTPStep(secret, req.Code, time.Now())
		return ok, nil
	}); err != nil {
		writeCodeError(w, r, err)
		return
	}
	shown, hashes, err := newBackupCodes()
	if err != nil {
		httputil.ServerError(w, "generate", "backup codes")
		return
	}
	err = database.InTx(r.Context(), h.pool, func(_ pgx.Tx, q db.Querier) error {
		if _, err := q.EnableTOTP(r.Context(), db.EnableTOTPParams{ID: u.ID, Step: step}); err != nil {
			return err
		}
		return replaceBackupCodes(r.Context(), q, u.ID, hashes)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.ErrorCode(w, http.StatusConflict, "no_setup", "Start the setup first.")
		return
	}
	if err != nil {
		httputil.ServerError(w, "enable", "two-step sign-in")
		return
	}
	logging.Info(r.Context(), "turned two-step sign-in on", "two-step-enabled")
	token, err := h.reissueSession(w, r, SignInTwoStep)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	httputil.Data(w, map[string]any{"backup_codes": shown, "token": token})
}

// HandleTwoStepVerify is POST /api/auth/two-step/verify {code}: a person
// with two-step sign-in on, in a session that did not ask for it (an emailed
// link, a dev sign-in), enters a code to make it count as two-step.
func (h *Handler) HandleTwoStepVerify(w http.ResponseWriter, r *http.Request) {
	u, ok := h.twoStepUser(w, r)
	if !ok {
		return
	}
	var req twoStepCodeBody
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if err := h.checkTwoStepCode(r.Context(), u, req.Code); err != nil {
		writeCodeError(w, r, err)
		return
	}
	token, err := h.reissueSession(w, r, SignInTwoStep)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	httputil.Data(w, map[string]any{"token": token})
}

// HandleTwoStepDisable is POST /api/auth/two-step/disable {code}: turns it
// off, with a last code. The session then counts as a password sign-in.
// Refused (409 two_step_required) while an organization the person is in
// requires it: turning it off would lock them out of that organization.
func (h *Handler) HandleTwoStepDisable(w http.ResponseWriter, r *http.Request) {
	u, ok := h.twoStepUser(w, r)
	if !ok {
		return
	}
	var req twoStepCodeBody
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	requiredBy, err := h.twoStepRequiredBy(r.Context(), u.ID)
	if httputil.ServiceError(w, err, "list", "organizations") {
		return
	}
	if len(requiredBy) > 0 {
		httputil.ErrorCode(w, http.StatusConflict, "two_step_required",
			strings.Join(requiredBy, ", ")+" requires two-step sign-in, so it can't be turned off.")
		return
	}
	if err := h.checkTwoStepCode(r.Context(), u, req.Code); err != nil {
		writeCodeError(w, r, err)
		return
	}
	if err := database.InTx(r.Context(), h.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.DisableTOTP(r.Context(), u.ID); err != nil {
			return err
		}
		return q.DeleteRecoveryCodes(r.Context(), u.ID)
	}); err != nil {
		httputil.ServerError(w, "disable", "two-step sign-in")
		return
	}
	logging.Info(r.Context(), "turned two-step sign-in off", "two-step-disabled")
	resp := map[string]any{}
	if SessionOf(r.Context()).Method == SignInTwoStep {
		token, err := h.reissueSession(w, r, SignInPassword)
		if err != nil {
			httputil.ServerError(w, "generate", "token")
			return
		}
		resp["token"] = token
	}
	httputil.Data(w, resp)
}

// HandleTwoStepLogin is POST /api/auth/login/two-step {challenge, code}: the
// second step of a password sign-in (respondPasswordSignIn). Public and
// rate-limited; the code attempts are limited per person too.
func (h *Handler) HandleTwoStepLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	userID, err := h.readTwoStepChallenge(req.Challenge)
	if err != nil {
		httputil.ErrorCode(w, http.StatusBadRequest, "challenge_expired", "Sign in again.")
		return
	}
	u, err := h.queries.GetActiveUser(r.Context(), userID)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.ErrorCode(w, http.StatusBadRequest, "challenge_expired", "Sign in again.")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "two-step sign-in user lookup failed", "two-step-user-lookup-failed")
		httputil.ServerError(w, "load", "user")
		return
	}
	if err := h.checkTwoStepCode(r.Context(), u, req.Code); err != nil {
		if errors.Is(err, errTwoStepOff) {
			httputil.ErrorCode(w, http.StatusBadRequest, "challenge_expired", "Sign in again.")
			return
		}
		writeCodeError(w, r, err)
		return
	}
	h.respondLoggedIn(w, r, u, SignInTwoStep)
}

// replaceBackupCodes swaps a person's backup codes for a new set.
func replaceBackupCodes(ctx context.Context, q db.Querier, userID int64, hashes []string) error {
	if err := q.DeleteRecoveryCodes(ctx, userID); err != nil {
		return err
	}
	return q.InsertRecoveryCodes(ctx, db.InsertRecoveryCodesParams{UserID: userID, CodeHashes: hashes})
}
