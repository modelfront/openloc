package auth

// vendorwork.go — a vendor organization's member working the client's job in
// the CAT editor. The member's token names their vendor org; the job lives in
// the client's org. On the editor's routes, and only while they hold an open
// task of that job for their vendor (its admins and project managers: while
// the vendor holds one), the request runs as a linguist of the
// client (an "acting" request): every handler below then scopes by the client
// as usual, and the linguist gates check the vendor's task.

import (
	"context"
	"errors"
	"net/http"
)

// ActingVendor marks a request a vendor member makes in their client's org.
type ActingVendor struct {
	VendorTenantID int64
	ClientTenantID int64
	VendorName     string
	// Manager: the member is an admin or project manager of the vendor, who
	// may open any of the vendor's open tasks, not only those given to them.
	Manager bool
	// Write: the request changes something, so the member's task must be the
	// job's current step, not only an open one.
	Write bool
	// ClientComments: the member may write comments the client reads: the
	// vendor's admins and project managers, and its linguists when the
	// client allows them (tenants.linguist_comments_allowed).
	ClientComments bool
}

type actingVendorKey struct{}

func withActingVendor(ctx context.Context, a ActingVendor) context.Context {
	return context.WithValue(ctx, actingVendorKey{}, a)
}

// WithActingVendorForTest marks ctx as acting for a vendor, as the middleware
// does, for the tests of a package that reads ActingVendorID.
func WithActingVendorForTest(ctx context.Context, a ActingVendor) context.Context {
	return withActingVendor(ctx, a)
}

// ActingVendorFromContext reports the vendor a request acts for, if any.
func ActingVendorFromContext(ctx context.Context) (ActingVendor, bool) {
	a, ok := ctx.Value(actingVendorKey{}).(ActingVendor)
	return a, ok
}

// ActingVendorID is the vendor org a request acts for, or nil: a history row
// it writes is that vendor's (translation_history.vendor_tenant_id).
func ActingVendorID(ctx context.Context) *int64 {
	if a, ok := ActingVendorFromContext(ctx); ok {
		id := a.VendorTenantID
		return &id
	}
	return nil
}

// ActingGate is what the linguist gate queries take from an acting request:
// the vendor (nil for an in-house linguist), whether it writes, and whether
// the member manages the vendor's work.
func ActingGate(ctx context.Context) (vendor *int64, write, manager bool) {
	if a, ok := ActingVendorFromContext(ctx); ok {
		return &a.VendorTenantID, a.Write, a.Manager
	}
	return nil, false, false
}

// ActingClientComments reports whether what the request writes in a comment
// may reach the client: always for the client's own people, and for a vendor
// member as ActingVendor.ClientComments says.
func ActingClientComments(ctx context.Context) bool {
	a, ok := ActingVendorFromContext(ctx)
	return !ok || a.ClientComments
}

// ErrNoVendorWork is a VendorWorkResolver's answer when the member holds no
// open task the request may reach.
var ErrNoVendorWork = errors.New("no vendor task grants this request")

// VendorWorkResolver decides whether a vendor org's member may make an
// editor request in the client's org. It returns the grant, ErrNoVendorWork,
// or another error when the check itself failed.
type VendorWorkResolver func(ctx context.Context, vendorTenantID, userID int64, r *http.Request) (ActingVendor, error)

// vendorWorkRules are the routes an acting request may take: the CAT
// editor's reads and the work of a linguist on their task. Never the
// routes that spend the client's money (MT apply and preview, re-running the
// AI step) or run the job (stop, clear, skip the AI step, analysis); every
// manager route stays refused by its own role gate.
var vendorWorkRules = []routeRule{
	// One job.
	rule("GET", `^/api/jobs/\d+(/translations|/term-bases|/holds|/holds/stream|/step-statuses|/leverage|/tm-matches|/export|/preview|/qa-report|/workflow/steps)?$`),
	rule("GET", `^/api/jobs/\d+/editor/(index|rows|search|refs|word|fuzzy|comment-counts|edits)$`),
	rule("POST", `^/api/jobs/\d+/(segments/split|segments/join|segments/unjoin|terms|tm-apply|complete|find-replace|run-qa|qa-report/export|spellcheck|workflow/advance|workflow/reject)$`),
	rule("POST", `^/api/jobs/\d+/translations/(unlock|clear|confirm|confirm-all|unconfirm)$`),
	rule("PUT DELETE", `^/api/jobs/\d+/holds/\d+$`),
	// Several files of a project in one editor (every job must be granted).
	rule("GET", `^/api/projects/\d+/editor/(index|rows|search|refs|word|fuzzy|comment-counts|edits|holds|holds/stream|qa-report)$`),
	rule("POST", `^/api/projects/\d+/editor/(propagate|complete|run-qa|qa-report/export)$`),
	// A file's translations, for the languages the member works.
	rule("GET", `^/api/files/\d+/(translations|translations/\d+|comment-counts|export|download)$`),
	rule("PUT", `^/api/files/\d+/translations/(batch-draft|\d+|\d+/draft)$`),
	rule("POST", `^/api/files/\d+/(translations/\d+/(unlock|clear|unconfirm)|propagate|reimport|reimport-xliff)$`),
	// One segment's side panels.
	rule("GET", `^/api/translations/\d+/(comments|comments/mentionable|history|step-statuses|qa)$`),
	rule("POST", `^/api/translations/\d+/(comments|comments/\d+/(resolve|reopen|share)|qa|qa/[a-z0-9_-]+/ignore)$`),
	rule("DELETE", `^/api/translations/\d+/(comments/\d+|qa/[a-z0-9_-]+/ignore)$`),
	// Lookups the editor makes for the project the member works in.
	rule("GET", `^/api/(terminology/lookup|tms/concordance)$`),
	rule("POST", `^/api/spellcheck$`),
}

// vendorWorkRequest reports whether the request is one an acting vendor
// member may make, given a grant.
func vendorWorkRequest(r *http.Request) bool {
	return routeAllowed(vendorWorkRules, r)
}

// actingClaims is the copy of the member's claims an acting request runs
// with: the client's org, as a linguist. The member's own claims are never
// changed.
func actingClaims(c *Claims, a ActingVendor) *Claims {
	acting := *c
	acting.TenantID = a.ClientTenantID
	acting.Role = RoleLinguist
	return &acting
}

// VendorTarget is what one piece of vendor work reaches in the client's org.
// Jobs must all be granted; any one granted job of FileID, TranslationID or
// ProjectID will do. AnyTask asks only for an open task of the vendor.
type VendorTarget struct {
	JobIDs        []int64
	ProjectID     *int64
	FileID        *int64
	TranslationID *int64
	AnyTask       bool
}

// VendorTargetGrant decides whether a vendor org's member may reach the
// target in the client's org: the grant, ErrNoVendorWork, or another error
// when the check itself failed. write asks for the job's current step.
type VendorTargetGrant func(ctx context.Context, vendorTenantID, userID int64, t VendorTarget, write bool) (ActingVendor, error)

// ActAsVendor is ctx for work a vendor org's member does in the client's org
// on a grant: the client's tenant, the linguist role and the grant, the way
// the middleware sets up an acting request. The caller's own claims must be
// on ctx and are never changed.
func ActAsVendor(ctx context.Context, a ActingVendor) (context.Context, error) {
	c, ok := ClaimsFromContext(ctx)
	if !ok {
		return ctx, errors.New("act as vendor: no claims")
	}
	ctx = withVendorOrg(ctx, VendorOrg{})
	return WithClaims(withActingVendor(ctx, a), actingClaims(c, a)), nil
}

// ShownName is who a row names: the vendor org a person did the work for,
// when the query found one the viewer may not see past, else the person. A
// query joins the person only when it is not masked, so a vendor's member is
// never named to the client.
func ShownName(person, vendor *string) *string {
	if vendor != nil {
		return vendor
	}
	return person
}

// IsClientStaff reports whether the caller is one of the org's own staff, who
// read its internal record of a task: neither a vendor member working the
// client's job nor a portal customer. Both see the org's people by name only.
// A context without claims (a worker) counts as staff.
func IsClientStaff(ctx context.Context) bool {
	if _, acting := ActingVendorFromContext(ctx); acting {
		return false
	}
	c, ok := ClaimsFromContext(ctx)
	return !ok || c == nil || c.Role != RoleCustomer
}

// ShowsEmails reports whether a response may show people's emails: only to
// the org's own staff (IsClientStaff).
func ShowsEmails(ctx context.Context) bool { return IsClientStaff(ctx) }
