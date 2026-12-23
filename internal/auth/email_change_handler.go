package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// emailChangeExpiry is how long an email-change link works.
const emailChangeExpiry = time.Hour

// Confirmation emails one person may trigger: emailChangeMailBurst at once,
// then one every emailChangeMailRefill. Anyone who signs in has an identity,
// so without this budget one account could mail any address with its chosen
// name in it.
const (
	emailChangeMailBurst  = 5
	emailChangeMailRefill = 10 * time.Minute
)

// newEmailChangeMailLimiter is the per-user budget, keyed by user id (ids
// come from our own database, so the key space is bounded).
func newEmailChangeMailLimiter() *httputil.KeyedLimiter[int64] {
	return httputil.NewKeyedLimiter[int64](1/emailChangeMailRefill.Seconds(), emailChangeMailBurst, 0, "email-change")
}

// emailChangeView is GET /api/auth/email-change: the orgs a change would
// disable and the ones that block it now.
type emailChangeView struct {
	Email   string           `json:"email"`
	Orgs    []EmailChangeOrg `json:"orgs"`
	Blocked []EmailChangeOrg `json:"blocked"`
	// LinkAvailable: the server sends email, so a link can prove the new
	// address. Otherwise only a Google or Microsoft sign-in can.
	LinkAvailable bool `json:"link_available"`
}

// MailDelivers reports whether sender gets email to people: not with none,
// and not with the console fallback that only logs.
func MailDelivers(sender EmailSender) bool {
	if sender == nil {
		return false
	}
	logsOnly, ok := sender.(interface{ LogsOnly() bool })
	return !ok || !logsOnly.LogsOnly()
}

// emailChangeUser loads the signed-in person for an email change, or writes
// the refusal: an operator in an org as an operator (the profile is the org
// owner's, the session the operator's), and a current platform-operator
// address, whose rights come from the server's configuration. A demo visit
// and an operator signed in as a member never reach the route
// (RequireIdentity).
func (h *Handler) emailChangeUser(w http.ResponseWriter, r *http.Request) (db.User, bool) {
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil && claims.Impersonated {
		httputil.ErrorCode(w, http.StatusForbidden, "email_change_refused", "The email can't be changed while you are logged in as an organization.")
		return db.User{}, false
	}
	user, err := h.queries.GetUser(r.Context(), UserIDFromContext(r.Context()))
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return db.User{}, false
	}
	if h.IsPlatformAdmin(user.Email) {
		writePlatformAddressRefused(w)
		return db.User{}, false
	}
	return user, true
}

func writePlatformAddressRefused(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusForbidden, "email_change_refused", "Platform operator addresses are set in the server's configuration and can't be changed here.")
}

// HandleEmailChangeCheck — GET /api/auth/email-change: what a change would
// do now. Any signed-in person, with or without a selected org.
func (h *Handler) HandleEmailChangeCheck(w http.ResponseWriter, r *http.Request) {
	user, ok := h.emailChangeUser(w, r)
	if !ok {
		return
	}
	// Outside a transaction the row locks last only for this statement.
	rows, err := h.queries.LockEmailChangeMembers(r.Context(), user.ID)
	if httputil.ServiceError(w, err, "list", "organizations") {
		return
	}
	plan := planEmailChange(user.ID, rows)
	httputil.Data(w, emailChangeView{Email: user.Email, Orgs: nonNil(plan.disable), Blocked: nonNil(plan.blocked), LinkAvailable: MailDelivers(h.sender)})
}

// HandleRequestEmailChange — POST /api/auth/email-change {email}: mails a
// one-hour link to the new address. The answer never says whether the
// address has an account: the confirm does, to whoever holds the mailbox.
// A new request ends earlier links.
func (h *Handler) HandleRequestEmailChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	user, ok := h.emailChangeUser(w, r)
	if !ok {
		return
	}
	email, valid := parseNewEmail(req.Email)
	if !valid {
		httputil.BadRequest(w, "enter a valid email address")
		return
	}
	if email == user.Email {
		httputil.BadRequest(w, "this is already your email")
		return
	}
	if !MailDelivers(h.sender) {
		httputil.ErrorCode(w, http.StatusServiceUnavailable, "email_unavailable", "This server can't send email. Use Google or Microsoft to confirm the new address.")
		return
	}
	rows, err := h.queries.LockEmailChangeMembers(r.Context(), user.ID)
	if httputil.ServiceError(w, err, "list", "organizations") {
		return
	}
	if plan := planEmailChange(user.ID, rows); len(plan.blocked) > 0 {
		writeEmailChangeError(w, r, EmailChangeBlockedError{Orgs: plan.blocked})
		return
	}
	if ok, wait := h.emailChangeMails.Take(user.ID); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		httputil.ErrorCode(w, http.StatusTooManyRequests, "too_many_requests", "Too many confirmation emails. Wait a few minutes and try again.")
		return
	}
	// A platform operator's address is answered like any other and sent
	// nothing: a distinct answer would tell anyone signed in which addresses
	// run the server. The confirm refuses it anyway.
	if h.IsPlatformAdmin(email) {
		httputil.JSON(w, http.StatusAccepted, map[string]any{"data": map[string]string{"sent_to": email}})
		return
	}

	raw, err := newAuthToken()
	if err != nil {
		httputil.ServerError(w, "generate", "link")
		return
	}
	if err := h.queries.DeleteEmailChangeTokensForUser(r.Context(), user.ID); err != nil {
		httputil.ServerError(w, "create", "link")
		return
	}
	if _, err := h.queries.CreateEmailChangeToken(r.Context(), db.CreateEmailChangeTokenParams{
		UserID: user.ID, NewEmail: email, TokenHash: HashPAT(raw),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(emailChangeExpiry), Valid: true},
	}); err != nil {
		httputil.ServerError(w, "create", "link")
		return
	}
	link := emaillayout.AppURL(h.hosts.Of(r.Context()), "/confirm-email/"+raw)
	h.sendLayoutEmail(r.Context(), h.hosts.Of(r.Context()), email, "Confirm your new OpenLoc sign-in email", emaillayout.Content{
		Heading: "Confirm your new sign-in email",
		Body: emaillayout.Join(
			emaillayout.P("%s asked to use this address to sign in to OpenLoc.", emaillayout.Strong(user.Name)),
			emaillayout.P("After you confirm, your access to each organization stays off until someone there enables it again."),
		),
		Button: &emaillayout.Button{Label: "Confirm new email", URL: link},
		Notes: emaillayout.Join(
			emaillayout.Note("This link expires in 1 hour and can be used once. If you didn't ask for this, you can ignore this email."),
			emaillayout.LinkFallback(link),
		),
	}, "email-change-confirm")
	httputil.JSON(w, http.StatusAccepted, map[string]any{"data": map[string]string{"sent_to": email}})
}

// HandleConfirmEmailChange — POST /api/auth/email-change/confirm {token}:
// redeems a link. Opening it proved the new address; the person who asked
// for the link proved the account. Like a password reset, it signs the
// browser in afresh (an identity session, landing on the org picker): every
// earlier session ended with the change.
func (h *Handler) HandleConfirmEmailChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	row, err := h.queries.GetValidEmailChangeToken(r.Context(), HashPAT(req.Token))
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.ErrorCode(w, http.StatusBadRequest, "invalid_token", "This link is invalid or has expired. Ask for a new one.")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "look up an email change link", "email-change-link-lookup-failed")
		httputil.ServerError(w, "load", "link")
		return
	}
	user, err := h.queries.GetUser(r.Context(), row.UserID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}
	if h.IsPlatformAdmin(user.Email) || h.IsPlatformAdmin(row.NewEmail) {
		writePlatformAddressRefused(w)
		return
	}
	changed, ok := h.applyEmailChange(w, r, row.UserID, row.NewEmail)
	if !ok {
		return
	}
	httputil.Data(w, map[string]any{"email": changed.user.Email, "orgs": nonNil(changed.plan.disable)})
}

// applyEmailChange is completeEmailChange that writes the error on failure.
func (h *Handler) applyEmailChange(w http.ResponseWriter, r *http.Request, userID int64, newEmail string) (emailChanged, bool) {
	changed, err := h.completeEmailChange(w, r, userID, newEmail)
	if err != nil {
		writeEmailChangeError(w, r, err)
		return emailChanged{}, false
	}
	return changed, true
}

// completeEmailChange runs changeEmail, then sends the notices and signs the
// browser in with a fresh identity session.
func (h *Handler) completeEmailChange(w http.ResponseWriter, r *http.Request, userID int64, newEmail string) (emailChanged, error) {
	ctx := r.Context()
	changed, err := changeEmail(ctx, h.pool, userID, newEmail)
	if err != nil {
		return emailChanged{}, err
	}
	logging.Info(ctx, "changed own email", "email-changed", logging.UserID(userID),
		logging.Count(len(changed.plan.disable)))
	// The notices go out after the answer: a slow mail server must not hold a
	// change that already committed, nor the person's fresh session. Each
	// send has the sender's own timeout.
	notices := context.WithoutCancel(ctx)
	go func() {
		defer errtrack.Monitor(notices, "auth", "email-change-notices")
		h.notifyEmailChanged(notices, changed)
	}()
	// The emailed link proves the mailbox only: as weak as a password.
	token, err := GenerateIdentityTokenSince(NewSession(ctx, SignInPassword), userID, h.jwtSecret)
	if err != nil {
		return emailChanged{}, fmt.Errorf("sign in after the change: %w", err)
	}
	h.setTokenCookie(w, r, token)
	return changed, nil
}

// emailChangeErrorCode is the stable code and message of a refused change.
func emailChangeErrorCode(err error) (status int, code, msg string, ok bool) {
	var blocked EmailChangeBlockedError
	switch {
	case errors.As(err, &blocked):
		return http.StatusConflict, "email_change_blocked", blockedMessage(blocked.Orgs), true
	case errors.Is(err, ErrEmailTaken):
		return http.StatusConflict, "email_taken", "This address already belongs to another account.", true
	case errors.Is(err, ErrSameEmail):
		return http.StatusBadRequest, "email_unchanged", "This is already your email.", true
	case errors.Is(err, ErrEmailChangeAccount):
		return http.StatusBadRequest, "invalid_token", "This link is invalid or has expired. Ask for a new one.", true
	}
	return 0, "", "", false
}

func writeEmailChangeError(w http.ResponseWriter, r *http.Request, err error) {
	if status, code, msg, ok := emailChangeErrorCode(err); ok {
		httputil.ErrorCode(w, status, code, msg)
		return
	}
	logging.Error(r.Context(), err, "email change failed", "email-change-failed")
	httputil.ServerError(w, "change", "email")
}

// blockedMessage says what to do in each org that blocks a change, and why.
func blockedMessage(orgs []EmailChangeOrg) string {
	steps := make([]string, len(orgs))
	for i, o := range orgs {
		role := "Admin"
		if o.Needs == RoleOwner {
			role = "Owner"
		}
		steps[i] = fmt.Sprintf("In %s, make another member %s (Organization settings → People).", o.Name, strings.ToLower(role))
	}
	return strings.Join(steps, " ") + " Otherwise nobody can turn your access back on after the change."
}

// notifyEmailChanged tells the old address that the email changed, and the
// people who may enable the person in each org that their access is off.
// Best-effort: a failed lookup or send is logged, never the change undone.
func (h *Handler) notifyEmailChanged(ctx context.Context, c emailChanged) {
	if h.sender == nil {
		return
	}
	h.sendLayoutEmail(ctx, h.hosts.Of(ctx), c.oldEmail, "Your OpenLoc sign-in email was changed", emaillayout.Content{
		Heading: "Your sign-in email was changed",
		Body: emaillayout.Join(
			emaillayout.P("The email you use to sign in to OpenLoc is now %s.", emaillayout.Strong(c.user.Email)),
			emaillayout.P("If you didn't do this, contact an admin of your organization at once."),
		),
	}, "email-change-old-address")

	var ids []int64
	for _, o := range c.plan.notify {
		ids = append(ids, c.plan.enablers[o.TenantID]...)
	}
	if len(ids) == 0 {
		return
	}
	people, err := h.queries.ListActiveUsersByIDs(ctx, ids)
	if err != nil {
		logging.Error(ctx, err, "load the people to tell about an email change", "email-change-notice-lookup-failed")
		return
	}
	byID := make(map[int64]string, len(people))
	for _, p := range people {
		byID[p.ID] = p.Email
	}
	link := h.appLink("/org/people")
	for _, o := range c.plan.notify {
		subject := fmt.Sprintf("%s changed their email: enable their access to %s", c.user.Name, o.Name)
		content := emaillayout.Content{
			Heading: "A member changed their email",
			Body: emaillayout.Join(
				emaillayout.P("%s changed the email they sign in with. Their access to %s is off until an owner or admin enables it.", emaillayout.Strong(c.user.Name), emaillayout.Strong(o.Name)),
				emaillayout.P("Enable them only if you know the new address is theirs."),
			),
			Details: []emaillayout.Row{
				{Label: "Previous email", Value: c.oldEmail},
				{Label: "New email", Value: c.user.Email},
				{Label: "Role", Value: o.Role},
			},
			Button: &emaillayout.Button{Label: "Open People", URL: link},
		}
		for _, id := range c.plan.enablers[o.TenantID] {
			if to, ok := byID[id]; ok {
				h.sendLayoutEmail(ctx, h.hosts.App, to, subject, content, "email-change-enabler-notice")
			}
		}
	}
}

func nonNil(orgs []EmailChangeOrg) []EmailChangeOrg {
	if orgs == nil {
		return []EmailChangeOrg{}
	}
	return orgs
}
