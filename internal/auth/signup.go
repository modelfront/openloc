package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/dashboarddefaults"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/mtdefaults"
	"openloc/pkg/storeapi"
)

// Tenant approval lifecycle. The column default is
// statusApproved; self-serve signups start statusPending and
// are gated by auth.Middleware until an operator approves.
const (
	statusPending   = "pending"
	statusApproved  = "approved"
	statusRejected  = "rejected"  // signup declined (never activated)
	statusSuspended = "suspended" // was active, disabled by an operator
)

// maxSlugAttempts bounds the slug-collision retry loop. tenants.name has no
// unique constraint but tenants.slug does, so a fresh slug may collide with an
// existing org of a similar name; we suffix -2, -3, … until one sticks.
const maxSlugAttempts = 10

// createTenantWithSlugRetry creates a tenant, retrying with a numeric slug
// suffix on collision. `create` receives the candidate slug and performs the
// actual INSERT, so every org-creation path shares one collision-handling loop.
// Any other error is returned at once.
//
// Inside a transaction, `create` must report a taken slug without an error
// (CreatePendingTenant and CreateApprovedTenant use ON CONFLICT DO NOTHING):
// a unique violation aborts the transaction, and every retry after it fails.
func createTenantWithSlugRetry(ctx context.Context, name string, create func(slug string) (db.Tenant, error)) (db.Tenant, error) {
	base := Slugify(name)
	for attempt := 0; attempt < maxSlugAttempts; attempt++ {
		slug := base
		if attempt > 0 {
			slug = fmt.Sprintf("%s-%d", base, attempt+1)
		}
		tenant, err := create(slug)
		if err == nil {
			return tenant, nil
		}
		if !isSlugTaken(err) {
			return db.Tenant{}, err
		}
	}
	return db.Tenant{}, fmt.Errorf("no free slug for %q after %d attempts", name, maxSlugAttempts)
}

// isSlugTaken reports whether a tenant INSERT lost to an existing slug: no row
// from an ON CONFLICT DO NOTHING insert, or a unique violation on the slug index.
func isSlugTaken(err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	return httputil.IsUniqueViolationOn(err, "idx_tenants_slug")
}

// orgNameFromDomain derives a human org name from an email domain:
// "example.com" → "Example", "sub.acme.co.uk" → "Sub". Used as the default
// when the signup request doesn't supply a name.
func orgNameFromDomain(domain string) string {
	label := domain
	if i := strings.IndexByte(domain, '.'); i > 0 {
		label = domain[:i]
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return "Organization"
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

// Why an email domain can't back a new org: one already owns it. That org may
// still wait for approval or for its owner to start the trial, or be turned
// off: then nobody in it can invite.
const (
	signupDomainTaken    = "domain_taken"
	signupDomainPending  = "domain_pending"
	signupDomainTrial    = "domain_trial_waiting"
	signupDomainInactive = "domain_inactive"
)

// signupBlock reports why domain can't back a new org, "" when it can. A
// domain backs exactly one org, whatever that org's status.
func (h *Handler) signupBlock(ctx context.Context, domain string) (string, error) {
	existing, err := h.queries.GetTenantByDomain(ctx, &domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	switch existing.Status {
	case statusPending:
		waits, err := h.queries.SignupTrialWaits(ctx, existing.ID)
		if err != nil {
			return "", err
		}
		if waits {
			return signupDomainTrial, nil
		}
		return signupDomainPending, nil
	case statusRejected, statusSuspended:
		return signupDomainInactive, nil
	default:
		return signupDomainTaken, nil
	}
}

// signupBlockFor is signupBlock for /me, for a session with no org selected:
// the SPA shows a person with no org whom to ask instead of the
// create-organization form. A failed check is logged and reports nothing, as
// HandleCreateOrg checks again.
func (h *Handler) signupBlockFor(ctx context.Context, email string) string {
	block, err := h.signupBlock(ctx, EmailDomain(email))
	if err != nil {
		logging.Error(ctx, err, "signup domain check failed", "auth-signup-domain-check-failed")
		return ""
	}
	return block
}

// HandleCreateOrg is the self-serve org-signup endpoint. Served under
// RequireIdentity: the caller has a valid identity but belongs to no org yet.
//
// The org's domain is derived from the caller's VERIFIED email (never the
// request body) so a gmail identity can't mint an "example" org. Free/personal
// email providers are rejected; an already-claimed domain is rejected (the
// caller must be invited or wait for approval instead). On success the tenant
// is created in 'pending' status with the caller as owner, platform
// operators are notified, and a tenant token is returned — the pending-gate in
// auth.Middleware keeps the owner on the "awaiting approval" screen until an
// operator approves. On a server we host and share, the owner starts the
// Store's trial next, which approves it (HandleStartSignupTrial).
func (h *Handler) HandleCreateOrg(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	user, err := h.queries.GetUser(r.Context(), userID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}

	domain := EmailDomain(user.Email)
	if domain == "" {
		httputil.BadRequest(w, "your account has no valid email domain")
		return
	}
	if IsFreeEmailDomain(domain) {
		httputil.ErrorCode(w, http.StatusBadRequest, "free_email",
			"Personal email addresses can't create an organization. Use your work email, or ask an admin to invite you.")
		return
	}

	// A domain can back exactly one org. If one already exists (any status), the
	// caller must be invited / wait — never a duplicate.
	block, err := h.signupBlock(r.Context(), domain)
	if err != nil {
		logging.Error(r.Context(), err, "signup domain check failed", "auth-signup-domain-check-failed")
		httputil.ServerError(w, "create", "organization")
		return
	}
	if block != "" {
		msg := fmt.Sprintf("An organization for %s already exists. Ask an admin to invite you.", domain)
		switch block {
		case signupDomainPending:
			msg = fmt.Sprintf("A signup for %s is already pending approval.", domain)
		case signupDomainTrial:
			msg = fmt.Sprintf("Someone from %s already created an organization. Ask them to start its trial and invite you.", domain)
		case signupDomainInactive:
			msg = fmt.Sprintf("The organization for %s is not active. Contact our team.", domain)
		}
		httputil.ErrorCode(w, http.StatusConflict, "domain_taken", msg)
		return
	}

	// The domain's organization is in another region: a second one here would
	// get no trial. When nobody can say, the sign-up goes on.
	other, err := h.otherRegion(r.Context(), user.Email)
	if err != nil {
		const message, event = "Other region check failed, the sign-up goes on", "auth-other-region-check-failed"
		logging.Warn(r.Context(), err, message, event)
		errtrack.Capture(r.Context(), err, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "auth", Event: event,
		})
	}
	if other != nil {
		region := strings.ToUpper(other.Region)
		httputil.ErrorCode(w, http.StatusConflict, "other_region",
			fmt.Sprintf("Your organization is on %s hosting. Switch to %s to join it.", region, region))
		return
	}

	// Optional caller-supplied name; default to the domain label.
	var req struct {
		Name string `json:"name"`
		// AcceptPapers is the creator's tick on the papers, for the whole
		// organization, where this server asks for it: the id and version of
		// each paper the page showed.
		AcceptPapers []storeapi.AcceptedPaper `json:"accept_papers"`
		// AcceptStoreTerms is the creator's tick on the Store Terms, for the
		// whole organization, on any other server.
		AcceptStoreTerms bool `json:"accept_store_terms"`
	}
	_ = httputil.Decode(r, &req) // body optional
	papers, err := h.signupPapers(r.Context())
	if httputil.WriteCodedError(w, err) {
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "papers check failed", "auth-org-papers-failed")
		httputil.ServerError(w, "create", "organization")
		return
	}
	if len(papers) > 0 && len(req.AcceptPapers) == 0 {
		httputil.ErrorCode(w, http.StatusBadRequest, "papers_required", "Accept the terms to create the organization.")
		return
	}
	if len(papers) == 0 && !req.AcceptStoreTerms {
		refuseStoreTerms(w)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = orgNameFromDomain(domain)
	}

	// Create tenant (pending) + owner membership atomically (multi-step write).
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		httputil.ServerError(w, "create", "organization")
		return
	}
	defer tx.Rollback(r.Context())
	q := db.New(tx)

	tenant, err := createTenantWithSlugRetry(r.Context(), name, func(slug string) (db.Tenant, error) {
		return q.CreatePendingTenant(r.Context(), db.CreatePendingTenantParams{
			Name:   name,
			Slug:   slug,
			Domain: &domain,
		})
	})
	if err != nil {
		httputil.ServerError(w, "create", "organization")
		return
	}

	// A new org must get the deployment's built-in MT engine straight away,
	// not at the next server restart: the Integrations page shows a supplied
	// engine as built in and ready, so without the row it advertises a vendor
	// that cannot be assigned to anything. Inside the same
	// transaction as the tenant, so a half-provisioned org cannot exist.
	if err := mtdefaults.EnsureForTenant(r.Context(), q, tenant.ID); err != nil {
		httputil.ServerError(w, "create", "organization")
		return
	}
	// The org's starting dashboards, in the same transaction as everything else
	// it is provisioned with. A new org opening an empty Dashboards page learns
	// nothing about what the product can measure.
	if err := dashboarddefaults.InstallDefaults(r.Context(), q, tenant.ID, &userID); err != nil {
		httputil.ServerError(w, "create", "organization")
		return
	}
	if err := q.CreateMembership(r.Context(), db.CreateMembershipParams{
		UserID:   userID,
		TenantID: tenant.ID,
		Role:     RoleOwner,
	}); err != nil {
		httputil.ServerError(w, "create", "membership")
		return
	}
	if err := q.SetLastTenant(r.Context(), db.SetLastTenantParams{ID: userID, LastTenantID: &tenant.ID}); err != nil {
		httputil.ServerError(w, "update", "user")
		return
	}
	if len(papers) == 0 {
		if err := RecordStoreTerms(r.Context(), q, tenant.ID, userID, h.storeTermsVersion(r.Context())); err != nil {
			logging.Error(r.Context(), err, "Store Terms record failed", "auth-org-store-terms-record-failed")
			httputil.ServerError(w, "record", "the Store Terms")
			return
		}
	} else {
		err := h.trials.AcceptPapers(r.Context(), q, tenant.ID, userID, papers, req.AcceptPapers)
		if httputil.WriteCodedError(w, err) {
			return
		}
		if err != nil {
			logging.Error(r.Context(), err, "papers record failed", "auth-org-papers-record-failed")
			httputil.ServerError(w, "record", "the terms")
			return
		}
	}
	// A "Default" library workflow, so its Workflows and
	// Steps pages are never empty.
	if err := EnsureDefaultWorkflow(r.Context(), q, tenant.ID); err != nil {
		httputil.ServerError(w, "create", "default workflow")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httputil.ServerError(w, "create", "organization")
		return
	}

	// On a server we host and share, the org waits for its creator to start
	// the trial, which approves it. Anywhere else it waits for an operator,
	// who is told.
	trialWaiting := len(papers) > 0
	if !trialWaiting {
		// Best-effort: the tenant row is durable, so an email failure must not
		// fail the request (mirrors the invite-email pattern).
		h.notifyOperatorsOfSignup(r.Context(), tenant, user)
	}

	// Mint a tenant token for the pending org. The pending-gate blocks real work
	// until approval, but this lets a reload land on the trial page or the
	// awaiting-approval screen without another round-trip.
	token, err := GenerateTokenSince(SessionOf(r.Context()), userID, tenant.ID, RoleOwner, h.jwtSecret, tokenExpiry)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	h.setTokenCookie(w, r, token)
	httputil.JSON(w, http.StatusCreated, map[string]any{
		"token":         token,
		"status":        statusPending,
		"trial_waiting": trialWaiting,
		"tenant": map[string]any{
			"id":     tenant.ID,
			"name":   tenant.Name,
			"slug":   tenant.Slug,
			"domain": domain,
		},
	})
	logging.Info(r.Context(), "org signup created "+statusPending, "auth-org-signup-"+statusPending, logging.TenantID(tenant.ID), logging.UserID(userID), logging.Label("domain", domain))
}

// What a join request asks for: a place in the team, or the translation
// portal.
const (
	JoinKindTeam   = "team"
	JoinKindPortal = "portal"
)

// joinRequestedAt is when the person asked to join the team and the portal of
// the organization of their email domain, nil for what they never asked for. A
// failed read is logged and reports nothing: the page then offers the request
// again, which is harmless.
func (h *Handler) joinRequestedAt(ctx context.Context, user db.User) (team, portal *time.Time) {
	domain := EmailDomain(user.Email)
	req, err := h.queries.GetJoinRequestForUser(ctx, db.GetJoinRequestForUserParams{UserID: user.ID, Domain: &domain})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			logging.Error(ctx, err, "join request check failed", "auth-join-request-check-failed")
		}
		return nil, nil
	}
	var other *time.Time
	if req.OtherKindRequestedAt.Valid {
		other = &req.OtherKindRequestedAt.Time
	}
	if req.Kind == JoinKindPortal {
		return other, &req.RequestedAt.Time
	}
	return &req.RequestedAt.Time, other
}
