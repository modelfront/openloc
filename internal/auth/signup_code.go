package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// Sign-up with a work email, a password and a 6-digit code sent to the
// address. The code proves the person owns the address, as the invite email
// and the password-reset link do, so a password account never exists for an
// address its owner did not confirm.
const (
	signupCodeExpiry      = 15 * time.Minute
	signupCodeMaxFailures = 5
	// signupCodeWaitSeconds is the shortest time between two codes for one
	// address, so nobody can flood a mailbox. A sign-up locked by wrong codes
	// takes no new code until it expires.
	signupCodeWaitSeconds = 60
	signupCodeDigits      = 6
	// signupDomainFailuresPerDay caps the wrong codes for all addresses at
	// one email domain over 24 hours. With 6 digits it leaves about one
	// chance in 20,000 a day of guessing a code at that domain.
	signupDomainFailuresPerDay = 50
)

// passwordSignupOpen reports whether this server takes password sign-ups: a
// server we host and share (it asks for sign-up papers), with an email
// sender for the code. A shared server still waiting for its papers list
// answers that coded error.
func (h *Handler) passwordSignupOpen(ctx context.Context) (bool, error) {
	papers, err := h.signupPapers(ctx)
	if err != nil {
		return false, err
	}
	return h.passwordSignupWith(papers), nil
}

// passwordSignupWith is passwordSignupOpen for the sign-up papers already
// loaded.
func (h *Handler) passwordSignupWith(papers []storeapi.Paper) bool {
	return h.sender != nil && len(papers) > 0
}

// requirePasswordSignup writes the answer for a server with no password
// sign-up and reports whether the request may go on.
func (h *Handler) requirePasswordSignup(w http.ResponseWriter, r *http.Request) bool {
	open, err := h.passwordSignupOpen(r.Context())
	if httputil.WriteCodedError(w, err) {
		return false
	}
	if err != nil {
		logging.Error(r.Context(), err, "password sign-up check failed", "auth-signup-code-papers-failed")
		httputil.ServerError(w, "load", "sign-up options")
		return false
	}
	if !open {
		httputil.NotFound(w, "sign-up")
		return false
	}
	return true
}

// HandleRequestSignupCode is POST /api/auth/signup {email, password, name?}:
// it stores the sign-up, emails its code and answers a signup_token that
// the verify step needs, so only the browser that asked can finish it. The
// answer is the same whether or not the address has an account; one that has
// gets an email that says so instead of a code, and its row holds no
// password.
func (h *Handler) HandleRequestSignupCode(w http.ResponseWriter, r *http.Request) {
	if !h.requirePasswordSignup(w, r) {
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	email, ok := parseNewEmail(req.Email)
	if !ok {
		httputil.BadRequest(w, "Enter a valid email address.")
		return
	}
	if IsFreeEmailDomain(EmailDomain(email)) {
		httputil.ErrorCode(w, http.StatusBadRequest, "free_email",
			"Personal email addresses can't create an account. Use your work email. If you were invited, use the link in your invitation email.")
		return
	}
	if err := ValidateNewPassword(req.Password); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if nameTooLong(w, name) {
		return
	}
	if name == "" {
		name = email
	}

	ctx := r.Context()
	_, err := h.queries.GetUserByEmail(ctx, email)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		logging.Error(ctx, err, "sign-up account lookup failed", "auth-signup-code-lookup-failed")
		httputil.ServerError(w, "store", "code")
		return
	}
	code, err := newSignupCode()
	if err != nil {
		httputil.ServerError(w, "generate", "code")
		return
	}
	token, err := newAuthToken()
	if err != nil {
		httputil.ServerError(w, "generate", "code")
		return
	}
	// Hashed for every address, so the time taken says nothing about
	// whether an account exists.
	hash, err := HashPassword(req.Password)
	if err != nil {
		httputil.ServerError(w, "hash", "password")
		return
	}
	if exists {
		hash = ""
	}
	n, err := h.queries.UpsertSignupCode(ctx, db.UpsertSignupCodeParams{
		Email:        email,
		CodeHash:     HashPAT(code),
		RequestHash:  HashPAT(token),
		PasswordHash: hash,
		Name:         name,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(signupCodeExpiry), Valid: true},
		WaitSeconds:  signupCodeWaitSeconds,
		MaxFailures:  signupCodeMaxFailures,
	})
	if err != nil {
		logging.Error(ctx, err, "sign-up code not stored", "auth-signup-code-store-failed")
		httputil.ServerError(w, "store", "code")
		return
	}
	if n == 0 {
		httputil.ErrorCode(w, http.StatusTooManyRequests, "too_soon",
			"A code was sent to this address a short time ago. Wait a few minutes before you ask for a new one.")
		return
	}
	if exists {
		h.sendSignupAccountExistsEmail(ctx, email)
	} else {
		h.sendSignupCodeEmail(ctx, email, code)
	}
	httputil.JSON(w, http.StatusOK, map[string]any{"ok": true, "signup_token": token})
}

func rejectSignupCode(w http.ResponseWriter, msg string) {
	httputil.ErrorCode(w, http.StatusBadRequest, "invalid_code", msg)
}

func signupAccountExists(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusConflict, "account_exists",
		"An account for this email already exists. Sign in instead.")
}

func newSignupCode() (string, error) {
	limit := big.NewInt(1)
	for range signupCodeDigits {
		limit.Mul(limit, big.NewInt(10))
	}
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", signupCodeDigits, n), nil
}

func (h *Handler) sendSignupCodeEmail(ctx context.Context, email, code string) {
	content := emaillayout.Content{
		Heading: "Confirm your email",
		Body: emaillayout.Join(
			emaillayout.P("Enter this code on the OpenLoc sign-up page to create your account:"),
			emaillayout.Callout("Your code", code),
		),
		Notes: emaillayout.Note("The code expires in 15 minutes. If you didn't sign up for OpenLoc, you can ignore this email."),
	}
	h.sendLayoutEmail(ctx, h.hosts.Of(ctx), email, "Your OpenLoc code: "+code, content, "signup-code")
}

// sendSignupAccountExistsEmail answers a sign-up for an address that has an
// account: it sends no code, and points to sign-in and password reset.
func (h *Handler) sendSignupAccountExistsEmail(ctx context.Context, email string) {
	link := emaillayout.AppURL(h.hosts.Of(ctx), "/forgot-password")
	content := emaillayout.Content{
		Heading: "You already have an account",
		Body:    emaillayout.P("Someone tried to create an OpenLoc account with this email address, but it already has one. Sign in instead. If you forgot your password, you can set a new one."),
		Button:  &emaillayout.Button{Label: "Set a new password", URL: link},
		Notes: emaillayout.Join(
			emaillayout.Note("If it wasn't you, you can ignore this email."),
			emaillayout.LinkFallback(link),
		),
	}
	h.sendLayoutEmail(ctx, h.hosts.Of(ctx), email, "Your OpenLoc account", content, "signup-account-exists")
}
