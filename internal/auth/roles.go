package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// The five-role model:
//   - owner            : full super-admin (everything admin can + owner-only deletes)
//   - admin            : full operational power, minus owner-only deletes
//   - project_manager  : admin minus delete-project/TM/TB; own tasks only
//   - linguist         : restricted — Tasks + the CAT editor for jobs assigned to
//     them. This is the role every vendor invite creates.
//   - customer         : the customer portal, and their own portal requests as
//     projects (list, Files, Tasks) and in the CAT editor
//     (customer.go holds the barrier).
const (
	RoleOwner          = "owner"
	RoleAdmin          = "admin"
	RoleProjectManager = "project_manager"
	RoleLinguist       = "linguist"
	RoleCustomer       = "customer"
)

// storedCustomerRole is the value a customer membership or invite holds in the
// database. Every role read passes NormalizeRole; every write passes
// StoredRole.
const storedCustomerRole = "requester"

// NormalizeRole returns the role as the code compares it: the stored customer
// value reads as RoleCustomer.
func NormalizeRole(role string) string {
	if role == storedCustomerRole {
		return RoleCustomer
	}
	return role
}

// StoredRole returns the value to write for role: RoleCustomer is stored as
// storedCustomerRole.
func StoredRole(role string) string {
	if role == RoleCustomer {
		return storedCustomerRole
	}
	return role
}

// roleInSentence are the roles as a sentence names them, with their
// article.
var roleInSentence = map[string]string{
	RoleOwner: "an owner", RoleAdmin: "an admin", RoleProjectManager: "a project manager",
	RoleLinguist: "a linguist", RoleCustomer: "a customer",
}

// RoleInSentence is role as an email sentence says it: "an admin", "a
// project manager". A role it does not know reads "a member".
func RoleInSentence(role string) string {
	if s, ok := roleInSentence[NormalizeRole(role)]; ok {
		return s
	}
	return "a member"
}

func roleOf(r *http.Request) string { return RoleFromContext(r.Context()) }

// IsAdmin reports owner OR admin (the full-access tier).
func IsAdmin(r *http.Request) bool {
	return IsAdminRole(roleOf(r))
}

// IsAdminRole reports whether role is owner or admin.
func IsAdminRole(role string) bool {
	return role == RoleOwner || role == RoleAdmin
}

// IsManager reports owner, admin, OR project_manager — the roles that may manage
// projects, TMs, terminology, customers, vendors, templates, engines, QA.
func IsManager(r *http.Request) bool {
	role := roleOf(r)
	return role == RoleOwner || role == RoleAdmin || role == RoleProjectManager
}

// IsManagerRole is IsManager for a role string already pulled off the context.
func IsManagerRole(role string) bool {
	return role == RoleOwner || role == RoleAdmin || role == RoleProjectManager
}

// roleRank orders the roles by how much each may do.
var roleRank = map[string]int{RoleCustomer: 1, RoleLinguist: 2, RoleProjectManager: 3, RoleAdmin: 4, RoleOwner: 5}

// RoleAtLeast reports whether role ranks the same as or above other. An
// unknown role on either side is never at least anything.
func RoleAtLeast(role, other string) bool {
	r, o := roleRank[NormalizeRole(role)], roleRank[NormalizeRole(other)]
	return r > 0 && o > 0 && r >= o
}

// RoleAbove reports whether role ranks strictly above other. An unknown other
// (someone no longer in the org) ranks below every known role.
func RoleAbove(role, other string) bool {
	r := roleRank[NormalizeRole(role)]
	return r > 0 && r > roleRank[NormalizeRole(other)]
}

// IsLinguist reports the restricted linguist role.
func IsLinguist(r *http.Request) bool { return roleOf(r) == RoleLinguist }

// RequireManager blocks non-managers (linguists, customers) from a route group
// with 403. It is the single gate for
// the entire management / enumeration surface (project lists, TM/terminology/
// customer/template admin, invites, analytics). Linguist-permitted routes
// (Tasks, their assigned job's CAT editor, shared translator lookups) don't use it.
func RequireManager() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !IsManager(r) {
				httputil.Error(w, http.StatusForbidden, "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// IsPortalRole reports whether role may use the translation portal: owner,
// admin, project manager or customer. A linguist may not.
func IsPortalRole(role string) bool {
	return IsManagerRole(role) || role == RoleCustomer
}

// RequirePortalUser refuses every role but the portal's (IsPortalRole) with
// 403. It gates the portal's member routes in the app and in /api/v1.
func RequirePortalUser() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !IsPortalRole(roleOf(r)) {
				httputil.Error(w, http.StatusForbidden, "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// linguistGateRole decides the linguist gates for every role but linguist
// and customer: managers pass and any other role (unknown) is refused.
// decided is false for a linguist, whose assignment the caller checks, and
// for a customer, whose own portal request the caller checks.
func linguistGateRole(ctx context.Context) (pass, decided bool) {
	role := RoleFromContext(ctx)
	if IsManagerRole(role) {
		return true, true
	}
	return false, role != RoleLinguist && role != RoleCustomer
}

// isCustomer reports a customer, who passes the linguist gates only on the
// jobs of a project they made in the portal.
func isCustomer(ctx context.Context) bool { return RoleFromContext(ctx) == RoleCustomer }

// customerIDs are the tenant and user the customer's own-request queries
// pin.
func customerIDs(ctx context.Context) (tenantID int64, userID *int64) {
	id := UserIDFromContext(ctx)
	return TenantIDFromContext(ctx), &id
}

// LinguistMayAccessJob is the linguist job gate without HTTP: managers always
// pass; a linguist passes only when assigned to a step of the job; a
// customer only on a job of their own portal request; any other role is
// refused.
// Shared by the REST middleware and the MCP backend, which has no middleware.
func LinguistMayAccessJob(ctx context.Context, queries db.Querier, jobID int64) (bool, error) {
	if pass, decided := linguistGateRole(ctx); decided {
		return pass, nil
	}
	userID := UserIDFromContext(ctx)
	if isCustomer(ctx) {
		tenantID, user := customerIDs(ctx)
		return queries.IsPortalRequesterOfJob(ctx, db.IsPortalRequesterOfJobParams{JobID: jobID, TenantID: tenantID, UserID: user})
	}
	vendor, write, manager := ActingGate(ctx)
	return queries.IsUserAssignedToJob(ctx, db.IsUserAssignedToJobParams{JobID: jobID, UserID: userID, VendorTenantID: vendor, VendorWrite: write, VendorManager: manager})
}

// LinguistMayAccessFile is LinguistMayAccessJob for a file: a linguist passes
// when assigned to any job of the file. Only for what every language shares
// (source segments, the source download); translations go through
// LinguistMayAccessFileLanguage or LinguistMayAccessTranslation.
func LinguistMayAccessFile(ctx context.Context, queries db.Querier, fileID int64) (bool, error) {
	if pass, decided := linguistGateRole(ctx); decided {
		return pass, nil
	}
	userID := UserIDFromContext(ctx)
	if isCustomer(ctx) {
		tenantID, user := customerIDs(ctx)
		return queries.IsPortalRequesterOfFile(ctx, db.IsPortalRequesterOfFileParams{FileID: fileID, TenantID: tenantID, UserID: user})
	}
	vendor, write, manager := ActingGate(ctx)
	return queries.IsUserAssignedToFile(ctx, db.IsUserAssignedToFileParams{FileID: fileID, UserID: userID, VendorTenantID: vendor, VendorWrite: write, VendorManager: manager})
}

// LinguistMayAccessFileLanguage is the linguist gate for one language of a
// file: a linguist passes only when assigned to the file's job in lang.
// Managers always pass; other roles are refused.
func LinguistMayAccessFileLanguage(ctx context.Context, queries db.Querier, fileID int64, lang string) (bool, error) {
	if pass, decided := linguistGateRole(ctx); decided {
		return pass, nil
	}
	userID := UserIDFromContext(ctx)
	if isCustomer(ctx) {
		tenantID, user := customerIDs(ctx)
		return queries.IsPortalRequesterOfFileLanguage(ctx, db.IsPortalRequesterOfFileLanguageParams{
			FileID: fileID, TargetLanguage: lang, TenantID: tenantID, UserID: user,
		})
	}
	vendor, write, manager := ActingGate(ctx)
	return queries.IsUserAssignedToFileLanguage(ctx, db.IsUserAssignedToFileLanguageParams{
		FileID: fileID, TargetLanguage: lang, UserID: userID, VendorTenantID: vendor, VendorWrite: write, VendorManager: manager,
	})
}

// LinguistMayAccessTranslation is LinguistMayAccessFileLanguage for the file
// and target language of one translation.
func LinguistMayAccessTranslation(ctx context.Context, queries db.Querier, translationID int64) (bool, error) {
	if pass, decided := linguistGateRole(ctx); decided {
		return pass, nil
	}
	userID := UserIDFromContext(ctx)
	if isCustomer(ctx) {
		tenantID, user := customerIDs(ctx)
		return queries.IsPortalRequesterOfTranslation(ctx, db.IsPortalRequesterOfTranslationParams{
			TranslationID: translationID, TenantID: tenantID, UserID: user,
		})
	}
	vendor, write, manager := ActingGate(ctx)
	return queries.IsUserAssignedToTranslation(ctx, db.IsUserAssignedToTranslationParams{
		TranslationID: translationID, UserID: userID, VendorTenantID: vendor, VendorWrite: write, VendorManager: manager,
	})
}

// LinguistFileLanguageAccess applies LinguistMayAccessFileLanguage to a
// request. On refusal or lookup failure it writes the response itself and
// returns false, so the caller just returns.
func LinguistFileLanguageAccess(w http.ResponseWriter, r *http.Request, queries db.Querier, fileID int64, lang string) bool {
	assigned, err := LinguistMayAccessFileLanguage(r.Context(), queries, fileID, lang)
	if err != nil {
		httputil.ServiceError(w, fmt.Errorf("verify language assignment: %w", err), "verify", "language assignment")
		return false
	}
	if !assigned {
		httputil.Error(w, http.StatusForbidden, "this language is not assigned to you")
		return false
	}
	return true
}

// RequireLinguistJobAccess restricts LINGUISTS to jobs they're assigned to;
// managers pass through and other roles are refused (tenant scoping still applies via
// RequireJobOwnership, which must run before this). Apply inside the
// /api/jobs/{jobID} group so a linguist can only touch their own assigned job.
func RequireLinguistJobAccess(queries db.Querier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if IsManager(r) {
				next.ServeHTTP(w, r)
				return
			}
			jobID, err := httputil.ParseID(r, "jobID")
			if err != nil {
				httputil.BadRequest(w, "invalid job ID")
				return
			}
			if !LinguistJobAccess(w, r, queries, jobID) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// LinguistJobAccess applies the linguist job gate to a job id that did not
// come from the URL (a body field, say). Managers always pass. For a
// linguist it requires an assignment to the job; on refusal or lookup failure
// it writes the response itself and returns false, so the caller just returns.
func LinguistJobAccess(w http.ResponseWriter, r *http.Request, queries db.Querier, jobID int64) bool {
	if IsManager(r) {
		return true
	}
	assigned, err := LinguistMayAccessJob(r.Context(), queries, jobID)
	if err != nil {
		httputil.ServerError(w, "verify", "job assignment")
		return false
	}
	if !assigned {
		httputil.Error(w, http.StatusForbidden, "job is not assigned to you")
		return false
	}
	return true
}

// RequireLinguistTranslationAccess restricts LINGUISTS to translations of a
// job they're assigned to (the translation's file AND target language); managers
// pass through and other roles are refused. Apply to every {translationID} route.
func RequireLinguistTranslationAccess(queries db.Querier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if IsManager(r) {
				next.ServeHTTP(w, r)
				return
			}
			translationID, err := httputil.ParseID(r, "translationID")
			if err != nil {
				httputil.BadRequest(w, "invalid translation ID")
				return
			}
			assigned, err := LinguistMayAccessTranslation(r.Context(), queries, translationID)
			if err != nil {
				httputil.ServerError(w, "verify", "translation assignment")
				return
			}
			if !assigned {
				httputil.Error(w, http.StatusForbidden, "translation is not part of your assigned work")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireLinguistFileAccess restricts LINGUISTS to files that have a job assigned
// to them (they need the file's source segments to translate); managers pass
// through and other roles are refused. Apply inside the /api/files/{fileID} group, after
// RequireFileOwnership. It passes on any job of the file, so a route under it
// that reads or writes one language adds the language gate.
func RequireLinguistFileAccess(queries db.Querier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if IsManager(r) {
				next.ServeHTTP(w, r)
				return
			}
			fileID, err := httputil.ParseID(r, "fileID")
			if err != nil {
				httputil.BadRequest(w, "invalid file ID")
				return
			}
			assigned, err := LinguistMayAccessFile(r.Context(), queries, fileID)
			if err != nil {
				httputil.ServerError(w, "verify", "file assignment")
				return
			}
			if !assigned {
				httputil.Error(w, http.StatusForbidden, "file is not assigned to you")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CustomerProjectAccess holds a customer to their own portal projects on a
// route that takes a project or template id from the query (concordance, term
// lookup): any other project, and every template, reads as not found. Other
// roles pass. On refusal or lookup failure it writes the response itself and
// returns false.
func CustomerProjectAccess(w http.ResponseWriter, r *http.Request, queries db.Querier, projectID int64) bool {
	own, err := CustomerMayReadProject(r.Context(), queries, projectID)
	if err != nil {
		httputil.ServiceError(w, err, "verify", "portal request")
		return false
	}
	if !own {
		httputil.NotFound(w, "project")
		return false
	}
	return true
}

// CustomerMayReadProject reports whether the caller may read the project: a
// customer only their own portal request (never project 0), every other role
// always. It writes no response, so a caller that reached the project through
// another entity answers with that entity's own not found.
func CustomerMayReadProject(ctx context.Context, queries db.Querier, projectID int64) (bool, error) {
	if !isCustomer(ctx) {
		return true, nil
	}
	if projectID == 0 {
		return false, nil
	}
	tenantID, user := customerIDs(ctx)
	own, err := queries.IsPortalRequesterOfProject(ctx, db.IsPortalRequesterOfProjectParams{
		ProjectID: projectID, TenantID: tenantID, UserID: user,
	})
	if err != nil {
		return false, fmt.Errorf("verify portal request: %w", err)
	}
	return own, nil
}

// normalizeOrgRoles rewrites each org row's role as the code compares it, for
// the org lists the API answers with.
func normalizeOrgRoles(orgs []db.ListMembershipsWithTenantRow) []db.ListMembershipsWithTenantRow {
	for i := range orgs {
		orgs[i].Role = NormalizeRole(orgs[i].Role)
	}
	return orgs
}

// How a person joined an org (memberships.joined_via).
const (
	JoinedViaInvite = "invite"
	JoinedViaDomain = "domain"
)

// SplitRoles reads the roles a member is given: the main one, which decides
// what they may do, and the extra ones. Only linguist is an extra role, and
// only next to an owner, admin or project manager: it marks a manager who
// also translates. A linguist or a customer holds that one role.
func SplitRoles(roles []string) (main string, extras []string, err error) {
	seen := map[string]bool{}
	for _, r := range roles {
		r = NormalizeRole(r)
		if roleRank[r] == 0 {
			return "", nil, errors.New("invalid role")
		}
		if seen[r] {
			continue
		}
		seen[r] = true
		if roleRank[r] > roleRank[main] {
			main = r
		}
	}
	if main == "" {
		return "", nil, errors.New("at least one role is required")
	}
	extras = []string{}
	for r := range seen {
		switch {
		case r == main:
		case r == RoleLinguist && IsManagerRole(main):
			extras = append(extras, r)
		default:
			return "", nil, fmt.Errorf("%s and %s do not combine: only linguist can be added, to an owner, admin or project manager", main, r)
		}
	}
	return main, extras, nil
}

// MemberRoles lists a membership's roles as the API answers them: the main
// one first, then the extra ones.
func MemberRoles(role string, extras []string) []string {
	out := []string{NormalizeRole(role)}
	for _, r := range extras {
		out = append(out, NormalizeRole(r))
	}
	return out
}
