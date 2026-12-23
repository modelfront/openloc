package auth

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/portalhost"
	"openloc/internal/projectdelete"
	"openloc/internal/ptr"
	"openloc/internal/tenantdelete"
	"openloc/pkg/storeapi"
)

const tokenExpiry = 24 * time.Hour
const cookieName = "openloc_token"

// EmailSender delivers transactional emails (org-signup notifications).
// Satisfied by notification.Sender (SMTPSender or GmailSender, ConsoleSender
// in dev) — declared locally so the auth package doesn't depend on the
// notification package. nil disables signup emails.
type EmailSender interface {
	SendEmail(ctx context.Context, to, subject string, body emaillayout.Email) error
}

// normalizeEmail lowercases and trims an email so that "Foo@Bar.com" and
// "  foo@bar.com  " resolve to the same identity. Per RFC 5321 §2.4 the domain
// is case-insensitive and the local-part SHOULD be treated case-insensitively
// in practice; every major TMS and web app does this. Applied at every entry
// point that compares emails (OAuth, dev-login, profile update).
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Handler handles authentication endpoints.
type Handler struct {
	queries        db.Querier
	pool           *pgxpool.Pool // for multi-step signup transactions; nil in unit tests that don't hit signup
	jwtSecret      string
	baseURL        string
	hosts          portalhost.Hosts // the app's and the Portal's origins (SetPortalHost)
	devAutoLogin   bool
	sender         EmailSender               // nil disables signup emails
	platformAdmins EmailSet                  // operator emails (PLATFORM_ADMIN_EMAILS)
	demoOrg        bool                      // the Playground is on (DEMO_ORG)
	hostingRegion  string                    // this hosted instance's region code, or "" (HOSTING_REGION)
	hostingOthers  []config.HostingInstance  // the other hosted instances (HOSTING_OTHER_INSTANCES)
	deleteQueue    tenantdelete.TaskEnqueuer // nil: an organization delete runs in the request
	storeSync      StoreSync                 // nil: the Store hears of a delete from the next report
	// fileStore holds the stored files an in-request delete removes. nil
	// removes none.
	fileStore projectdelete.ObjectStore
	// orgFinder finds a person's organization in another region
	// (other_region.go); nil finds nothing.
	orgFinder OrgFinder
	// trials asks the Store for a new organization's trial (trial.go).
	trials TrialSignup
	// emailChangeMails is the per-user budget of email-change confirmation mails.
	emailChangeMails *httputil.KeyedLimiter[int64]
	secretBox        SecretBox                            // encrypts authenticator secrets; nil: two-step sign-in off
	oauth            *OAuthProviders                      // Google and Microsoft keys (SetOAuthProviders); nil = neither
	setupEnvFile     string                               // env file the setup page writes provider keys to (SetSetupEnvFile); "" = none
	storeTermsPaper  func(context.Context) storeapi.Paper // the Store Terms the tick shows (SetStoreTermsPaper)
}

func NewHandler(q db.Querier, pool *pgxpool.Pool, jwtSecret, baseURL string, devAutoLogin bool, sender EmailSender, platformAdminEmails []string) *Handler {
	return &Handler{
		queries:        q,
		pool:           pool,
		jwtSecret:      jwtSecret,
		baseURL:        baseURL,
		hosts:          portalhost.New(baseURL, ""),
		devAutoLogin:   devAutoLogin,
		sender:         sender,
		platformAdmins: NewEmailSet(platformAdminEmails),

		emailChangeMails: newEmailChangeMailLimiter(),
	}
}

// SetDemoOrg turns the Playground on. Off (the default), entering it is refused
// even when a demo organization is still in the database.
func (h *Handler) SetDemoOrg(on bool) {
	h.demoOrg = on
}

// SetPortalHost gives the Portal its own host (PORTAL_HOST); "" leaves the
// server with one.
func (h *Handler) SetPortalHost(host string) {
	h.hosts = portalhost.New(h.baseURL, host)
}

// SetHosting names the hosted instance the sign-in page shows ("" for none) and
// the other ones it links to.
func (h *Handler) SetHosting(region string, others []config.HostingInstance) {
	h.hostingRegion = region
	h.hostingOthers = others
}

// IsPlatformAdmin reports whether an email is a configured platform operator
// (PLATFORM_ADMIN_EMAILS). Case-insensitive.
func (h *Handler) IsPlatformAdmin(email string) bool {
	return h.platformAdmins.Has(email)
}

// meResponse builds the /auth/me payload. It's identity-aware: the
// org fields are populated only when the caller holds a tenant-scoped token
// (an org has been selected). An identity-scoped token, or a token of an org
// being deleted, reports needs_org_selection=true and the client routes to
// the org picker.
func (h *Handler) meResponse(r *http.Request, user db.User) map[string]any {
	claims, _ := ClaimsFromContext(r.Context())
	inOrg := claims != nil && claims.Scope == ScopeTenant && !h.orgDeleting(r, claims.TenantID)
	resp := map[string]any{
		"id":                  user.ID,
		"email":               user.Email,
		"name":                user.Name,
		"needs_org_selection": !inOrg,
		"is_platform_admin":   h.IsPlatformAdmin(user.Email),
		"is_instance_admin":   h.IsInstanceAdmin(r.Context(), user.Email, claims),
		"two_step_enabled":    twoStepEnabled(user),
	}
	if !inOrg {
		if block := h.signupBlockFor(r.Context(), user.Email); block != "" {
			resp["signup_blocked"] = block
			team, portal := h.joinRequestedAt(r.Context(), user)
			if team != nil {
				resp["join_requested_at"] = team
			}
			if portal != nil {
				resp["portal_requested_at"] = portal
			}
		}
	}
	// An operator viewing an organization keeps the flag even once it is being
	// deleted, so the app still offers the way back to the console.
	if claims != nil && claims.Impersonated {
		resp["impersonating"] = true
		resp["impersonating_user"] = claims.AsUser()
		resp["is_platform_admin"] = false
	}
	if inOrg {
		resp["tenant_id"] = claims.TenantID
		resp["role"] = claims.Role
		// The SPA hides the platform surface and shows a banner while true.
		resp["impersonating"] = claims.Impersonated
		if t, err := h.queries.GetTenantProfile(r.Context(), db.GetTenantProfileParams{TenantID: claims.TenantID, UserID: claims.UserID}); err == nil {
			resp["tenant_name"] = t.Name
			resp["tenant_slug"] = t.Slug
			resp["tenant_kind"] = t.TenantKind
			// A test organization: the id of its organization. The SPA
			// shows the Test mark on every page.
			if t.TestOf != nil {
				resp["test_of"] = *t.TestOf
				// Its banner says that this usage stays out of the organization's.
				resp["usage_counted"] = t.UsageCounted
			}
			if t.ClientOrgName != nil {
				resp["client_org_name"] = *t.ClientOrgName
			}
			// Signal a not-yet-approved org so the SPA routes to the
			// blocked screen instead of the app. /me is identity-scoped so it
			// keeps working while the org is gated, unlike app routes which the
			// pending-gate 403s. tenant_status lets the screen tailor its copy
			// (under review vs disabled).
			resp["org_pending"] = t.Status != statusApproved
			resp["tenant_status"] = t.Status
			// A new org whose trial waits for its owner or admin: the SPA
			// shows the trial page instead of the blocked screen.
			if t.Status == statusPending {
				waits, err := h.queries.SignupTrialWaits(r.Context(), claims.TenantID)
				if err != nil {
					logging.Error(r.Context(), err, "waiting trial check failed", "signup-trial-check-failed")
				}
				resp["trial_waiting"] = waits
			}
			// A vendor org works only while its client does; the gate answers
			// client_inactive, so the SPA shows the blocked screen.
			if t.Status == statusApproved && t.TenantKind == TenantKindVendor && (t.ClientStatus == nil || *t.ClientStatus != statusApproved) {
				resp["org_pending"] = true
				resp["tenant_status"] = "client_inactive"
			}
			// The client turned the vendor org off: the gate answers
			// vendor_org_disabled, so the SPA shows the blocked screen.
			if t.Status == statusApproved && t.TenantKind == TenantKindVendor && t.VendorDisabledAt.Valid {
				resp["org_pending"] = true
				resp["tenant_status"] = "vendor_disabled"
			}
			// On a server we host and share: the org's trial, its end, and
			// when an ended trial's data goes. The SPA shows the banner and
			// the refusal of a second trial.
			if t.SharedState != nil {
				access := SharedAccess{State: *t.SharedState, Reason: ptr.Deref(t.SharedReason),
					AccessEndsAt: timeOf(t.SharedAccessEndsAt), DeleteAt: timeOf(t.SharedDeleteAt)}
				// Access that ended is read-only before the Store's next
				// answer says so: the gate's read_only has the same rule.
				if access.AccessEndsAt != nil && !time.Now().Before(*access.AccessEndsAt) &&
					(access.State == storeapi.StateTrial || access.State == storeapi.StateActive) {
					access.State = storeapi.StateExpired
				}
				if access.State == storeapi.StateTrial && access.AccessEndsAt != nil {
					n := DaysLeft(*access.AccessEndsAt, time.Now())
					access.DaysLeft = &n
					if since := timeOf(t.SharedSince); since != nil {
						length := trialDays(*since, *access.AccessEndsAt)
						access.TrialDays = &length
					}
				}
				resp["shared_access"] = access
			}
			// The org disabled this membership: the SPA shows the blocked
			// screen, as the gate refuses every org route.
			if t.MemberDisabledAt.Valid {
				resp["membership_disabled"] = true
			}
			if t.TenantKind == TenantKindVendor {
				// What the client allows this vendor org's AI channels; the
				// SPA hides the assistant the client switched off.
				resp["vendor_ai_access"] = VendorAIAccess{MCP: t.AiMcpAllowed, Assistant: t.AiAssistantAllowed, Edits: t.AiEditsAllowed}
				// The client keeps this vendor org's work online: the SPA
				// hides the downloads and the XLIFF import.
				resp["vendor_online_only"] = t.OnlineOnly
				// Whether the client lets this vendor org's linguists write
				// comments it reads: the SPA hides sharing from them otherwise.
				resp["vendor_linguist_comments"] = t.LinguistCommentsAllowed
			}
		}
		// The org's sign-in rules refuse this session: the SPA shows what is
		// missing (sign_in_required: "2fa", "google" or "microsoft").
		if signInRulesApply(claims) {
			missing, err := SignInMissing(r.Context(), h.queries, claims.TenantID, claims.UserID, claims.SignIn)
			if err != nil {
				logging.Error(r.Context(), err, "sign-in rules check failed", "sign-in-rules-check-failed")
			} else if missing != "" {
				resp["sign_in_required"] = missing
			}
		}
		// A demo visit: the profile is the demo guide's;
		// demo_return_org_name names the org that leaving the demo returns to.
		if claims.Demo {
			resp["demo"] = true
			resp["is_platform_admin"] = false
			if claims.RealTenantID != 0 {
				if t, err := h.queries.GetTenant(r.Context(), claims.RealTenantID); err == nil {
					resp["demo_return_org_name"] = t.Name
				}
			}
		}
		// Operator "logged in as" this org: present the session AS the
		// org — show its owner as the signed-in identity and drop the platform
		// flag, so everything reads like that org is logged in. The amber banner
		// remains the one tell, and `id` stays the operator's user so actions are
		// still audited under them (only the display identity is swapped).
		if claims.Impersonated && !claims.AsUser() {
			resp["is_platform_admin"] = false
			if owner, err := h.queries.GetTenantOwner(r.Context(), claims.TenantID); err == nil {
				resp["name"] = owner.Name
				resp["email"] = owner.Email
			}
		}
	}
	return resp
}

// HandleGetMe returns the current authenticated identity's profile (+ current
// org context when one is selected). Served under RequireIdentity so the org
// picker can render before an org is chosen.
func (h *Handler) HandleGetMe(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	user, err := h.queries.GetUser(r.Context(), userID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}
	httputil.Data(w, h.meResponse(r, user))
}

// maxUserNameLen caps a person's name, in characters. The name fields in
// Settings and on the invite page have the same maxLength.
const maxUserNameLen = 200

// nameTooLong answers 400 when name is past maxUserNameLen characters, and
// reports whether it did.
func nameTooLong(w http.ResponseWriter, name string) bool {
	if utf8.RuneCountInString(name) <= maxUserNameLen {
		return false
	}
	httputil.BadRequest(w, fmt.Sprintf("name must be at most %d characters", maxUserNameLen))
	return true
}

// HandleUpdateMe updates the current authenticated identity's profile. The
// email changes only through the email-change flow (email_change.go), which
// proves the new address: email-matched invites, joining the portal by domain and the
// platform-operator list all trust that it belongs to this user. `email` is
// still accepted when it equals the current address, so a form that sends the
// whole profile keeps working. An operator logged in as an org can't save:
// the form shows the org owner's profile, but the session's user is the
// operator, so a save would rename the operator.
func (h *Handler) HandleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil && claims.Impersonated {
		httputil.Error(w, http.StatusForbidden, "the profile can't be changed while you are logged in as an organization")
		return
	}
	userID := UserIDFromContext(r.Context())

	var req struct {
		Name  *string `json:"name"`
		Email *string `json:"email"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}

	current, err := h.queries.GetUser(r.Context(), userID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}
	if req.Email != nil && normalizeEmail(*req.Email) != current.Email {
		httputil.BadRequest(w, "email cannot be changed")
		return
	}

	name := current.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			httputil.BadRequest(w, "name cannot be empty")
			return
		}
		if nameTooLong(w, name) {
			return
		}
	}
	user, err := h.queries.UpdateUserProfile(r.Context(), db.UpdateUserProfileParams{
		ID:   userID,
		Name: name,
	})
	if err != nil {
		logging.Error(r.Context(), err, "updating the profile failed", "auth.update_me_failed")
		httputil.ServerError(w, "update", "profile")
		return
	}

	httputil.Data(w, h.meResponse(r, user))
}

// HandleListOrgs returns every org the authenticated identity can enter (the
// Slack-style workspace list). It first idempotently materializes any org
// access the identity has a pending invite to, so a returning user picks up newly-granted orgs without
// re-authenticating. Served under RequireIdentity.
func (h *Handler) HandleListOrgs(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	user, err := h.queries.GetUser(r.Context(), userID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}
	h.materializeMemberships(r.Context(), userID, user.Email, "")

	orgs, err := MembershipsHere(r.Context(), h.queries, userID)
	if err != nil {
		httputil.ServerError(w, "list", "organizations")
		return
	}
	httputil.Data(w, normalizeOrgRoles(orgs))
}

// HandleSelectOrg mints a tenant-scoped token for one of the identity's orgs.
// 404 if the identity isn't a member of the requested tenant (don't leak
// existence). Served under RequireIdentity — an identity token calls this to
// exchange for a tenant token.
func (h *Handler) HandleSelectOrg(w http.ResponseWriter, r *http.Request) {
	tenantID, err := httputil.ParseID(r, "tenantID")
	if err != nil {
		httputil.BadRequest(w, "invalid organization ID")
		return
	}
	h.selectOrg(w, r, UserIDFromContext(r.Context()), tenantID)
}

// selectOrg answers HandleSelectOrg for tenantID.
func (h *Handler) selectOrg(w http.ResponseWriter, r *http.Request, userID, tenantID int64) {
	membership, ok := h.memberOf(w, r, userID, tenantID)
	if !ok {
		return
	}

	token, err := GenerateTokenSince(SessionOf(r.Context()), userID, tenantID, membership.Role, h.jwtSecret, tokenExpiry)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	// Remember this as the identity's most recent org (defaults the picker).
	if err := h.queries.SetLastTenant(r.Context(), db.SetLastTenantParams{ID: userID, LastTenantID: &tenantID}); err != nil {
		httputil.ServerError(w, "update", "user")
		return
	}
	h.setTokenCookie(w, r, token)

	tenant, err := h.queries.GetTenant(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "load", "organization")
		return
	}
	user, err := h.queries.GetUser(r.Context(), userID)
	if err != nil {
		httputil.ServerError(w, "load", "user")
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user": map[string]any{
			"id":        user.ID,
			"email":     user.Email,
			"name":      user.Name,
			"tenant_id": tenantID,
			"role":      NormalizeRole(membership.Role),
		},
		"tenant": map[string]any{
			"id":   tenant.ID,
			"name": tenant.Name,
			"slug": tenant.Slug,
		},
	})
}

// devSwitchableRoles is the set the dev role switcher can assume.
var devSwitchableRoles = map[string]bool{
	RoleOwner: true, RoleAdmin: true, RoleProjectManager: true, RoleLinguist: true, RoleCustomer: true,
}

// HandleDevSetRole lets the current user switch their OWN role in the CURRENT
// org, bypassing the normal admin/hierarchy guards. DEV-ONLY — returns 404
// unless dev auto-login is enabled. Powers the header role switcher used to
// test role-gated UI locally. Role lives on the membership and in the
// JWT, so we persist the membership role AND mint a fresh tenant token.
func (h *Handler) HandleDevSetRole(w http.ResponseWriter, r *http.Request) {
	if !h.devAutoLogin {
		httputil.Error(w, http.StatusNotFound, "not found")
		return
	}
	userID := UserIDFromContext(r.Context())
	tenantID := TenantIDFromContext(r.Context())

	var req struct {
		Role string `json:"role"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	req.Role = NormalizeRole(req.Role)
	if !devSwitchableRoles[req.Role] {
		httputil.BadRequest(w, "invalid role")
		return
	}
	// The org's kind limits the roles, as for a member role change: a vendor
	// org has no owner.
	if err := checkAssignableRole(r.Context(), h.queries, tenantID, req.Role); err != nil {
		WriteMemberError(w, err)
		return
	}

	if err := h.queries.UpdateMembershipRole(r.Context(), db.UpdateMembershipRoleParams{
		UserID:   userID,
		TenantID: tenantID,
		Role:     StoredRole(req.Role),
	}); err != nil {
		httputil.ServerError(w, "update", "role")
		return
	}
	token, err := GenerateTokenSince(SessionOf(r.Context()), userID, tenantID, req.Role, h.jwtSecret, tokenExpiry)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	h.setTokenCookie(w, r, token)
	httputil.JSON(w, http.StatusOK, map[string]any{"token": token, "role": req.Role})
}

// HandleLogout clears the auth cookie.
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	h.setCookie(w, r, cookieName, "", -1)
	httputil.NoContent(w)
}

// HandleListMembers returns members of the current org.
//
// By default returns ACTIVE users only. Pass `?include_inactive=true` to
// include globally-deactivated identities (rare — per-org "remove member"
// deletes the membership rather than deactivating the account).
func (h *Handler) HandleListMembers(w http.ResponseWriter, r *http.Request) {
	tenantID := TenantIDFromContext(r.Context())
	includeInactive := r.URL.Query().Get("include_inactive") == "true"
	members, err := h.queries.ListMembersByTenant(r.Context(), db.ListMembersByTenantParams{
		TenantID:        tenantID,
		IncludeInactive: includeInactive,
	})
	if err != nil {
		httputil.ServerError(w, "list", "members")
		return
	}
	for i := range members {
		members[i].Role = NormalizeRole(members[i].Role)
	}
	httputil.Data(w, members)
}

// HandleRemoveMember removes a user from the CURRENT org by deleting their
// membership and releasing their segment holds; see RemoveMember for the
// guards.
func (h *Handler) HandleRemoveMember(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	if err := RemoveMember(r.Context(), h.pool, ActorFromContext(r.Context()), userID); err != nil {
		WriteMemberError(w, err)
		return
	}
	httputil.NoContent(w)
}

// memberOf returns userID's membership of tenantID. Without one that counts on this host, or while
// the organization is being deleted, it answers 404; a failed lookup is a
// 500.
func (h *Handler) memberOf(w http.ResponseWriter, r *http.Request, userID, tenantID int64) (db.Membership, bool) {
	m, err := MembershipHere(r.Context(), h.queries, userID, tenantID)
	if httputil.DBError(w, err, "organization") {
		return m, false
	}
	if h.orgDeleting(r, tenantID) {
		httputil.NotFound(w, "organization")
		return m, false
	}
	return m, true
}

// orgDeleting reports whether the organization is being deleted, which makes
// it gone for its members. A failed lookup counts as not deleting: the
// tenant gate on every app route still decides access.
func (h *Handler) orgDeleting(r *http.Request, tenantID int64) bool {
	t, err := h.queries.GetTenantStatus(r.Context(), tenantID)
	return err == nil && t.Status == tenantdelete.StatusDeleting
}

// setTokenCookie sets an HttpOnly cookie with the JWT token.
func (h *Handler) setTokenCookie(w http.ResponseWriter, r *http.Request, token string) {
	h.setCookie(w, r, cookieName, token, int(tokenExpiry.Seconds()))
}

// setStateCookie sets (maxAge > 0) or clears (maxAge < 0) the OAuth CSRF
// state cookie.
func (h *Handler) setStateCookie(w http.ResponseWriter, r *http.Request, state string, maxAge int) {
	h.setCookie(w, r, oauthStateCookie, state, maxAge)
}

// setCookie writes one of the auth cookies. Setting and clearing a cookie go
// through here, so both carry the same attributes; a clear that differs leaves
// the browser's cookie in place.
func (h *Handler) setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   httputil.SecureCookie(r, h.baseURL),
		SameSite: http.SameSiteLaxMode,
	})
}

var nonAlphanumRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify converts a name to a URL-friendly slug.
func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = nonAlphanumRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "org"
	}
	return s
}
