package auth

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleVerifySignupCode is POST /api/auth/signup/verify {email, code,
// signup_token}: the right code, from the browser that asked for it, creates
// the account with the stored password and signs the person in. It never
// touches an existing account.
//
// Guessing is bounded twice: a sign-up locks after signupCodeMaxFailures
// wrong codes and takes no new code until it expires, and all addresses at
// one domain share signupDomainFailuresPerDay wrong codes a day.
func (h *Handler) HandleVerifySignupCode(w http.ResponseWriter, r *http.Request) {
	if !h.requirePasswordSignup(w, r) {
		return
	}
	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		SignupToken string `json:"signup_token"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	email := normalizeEmail(req.Email)
	code := strings.TrimSpace(req.Code)
	if email == "" || code == "" || req.SignupToken == "" {
		httputil.BadRequest(w, "email, code and signup_token are required")
		return
	}

	ctx := r.Context()
	failed := func(err error) {
		logging.Error(ctx, err, "sign-up code check failed", "auth-signup-code-verify-failed")
		httputil.ServerError(w, "create", "account")
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		failed(err)
		return
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)

	domain := EmailDomain(email)
	if err := q.LockSignupDomain(ctx, domain); err != nil {
		failed(err)
		return
	}
	wrong, err := q.CountSignupCodeFailures(ctx, db.CountSignupCodeFailuresParams{
		Domain: domain,
		Since:  pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true},
	})
	if err != nil {
		failed(err)
		return
	}
	if wrong >= signupDomainFailuresPerDay {
		httputil.ErrorCode(w, http.StatusTooManyRequests, "too_many_codes",
			"Too many wrong codes were entered for addresses at this domain today. Try again tomorrow, or sign up with Google or Microsoft.")
		return
	}

	// No waiting sign-up and another request's token get one answer, so
	// nobody learns whether someone else started a sign-up for the address.
	const unknown = "This code is wrong or has expired. Ask for a new one."
	row, err := q.GetSignupCodeForUpdate(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		rejectSignupCode(w, unknown)
		return
	}
	if err != nil {
		failed(err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(HashPAT(req.SignupToken)), []byte(row.RequestHash)) != 1 {
		rejectSignupCode(w, unknown)
		return
	}
	// finish ends the sign-up row and commits before the refusal is written.
	finish := func() bool {
		if err := q.DeleteSignupCode(ctx, row.ID); err != nil {
			failed(err)
			return false
		}
		if err := tx.Commit(ctx); err != nil {
			failed(err)
			return false
		}
		return true
	}
	if !row.ExpiresAt.Time.After(time.Now()) {
		if finish() {
			rejectSignupCode(w, "This code has expired. Ask for a new one.")
		}
		return
	}
	if row.FailedAttempts >= signupCodeMaxFailures {
		rejectSignupCode(w, "Too many wrong codes. You can ask for a new code 15 minutes after this one was sent.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(HashPAT(code)), []byte(row.CodeHash)) != 1 {
		n, err := q.RecordSignupCodeFailure(ctx, row.ID)
		if err != nil {
			failed(err)
			return
		}
		if err := q.InsertSignupCodeFailure(ctx, domain); err != nil {
			failed(err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			failed(err)
			return
		}
		if n >= signupCodeMaxFailures {
			rejectSignupCode(w, "Too many wrong codes. You can ask for a new code 15 minutes after this one was sent.")
			return
		}
		rejectSignupCode(w, "This code is wrong. Check the email and try again.")
		return
	}

	// An empty password marks an address that had an account when the code
	// was asked for.
	if row.PasswordHash == "" {
		if finish() {
			signupAccountExists(w)
		}
		return
	}
	if _, err := q.GetUserByEmail(ctx, email); err == nil {
		if finish() {
			signupAccountExists(w)
		}
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		failed(err)
		return
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        email,
		PasswordHash: &row.PasswordHash,
		Name:         row.Name,
	})
	if httputil.IsUniqueViolation(err) {
		// A sign-in with Google or Microsoft for the same address won the
		// race on the unique index.
		signupAccountExists(w)
		return
	}
	if err != nil {
		failed(err)
		return
	}
	if !finish() {
		return
	}
	logging.Info(ctx, "account created with an email code", "auth-signup-code-account-created", logging.UserID(user.ID))
	h.signInMemberships(ctx, user.ID, user.Email, "")
	h.respondPasswordSignIn(w, r, user)
}
