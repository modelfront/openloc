package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// The sign-in rules API: GET and PUT /api/org/sign-in-rules, owner and admin
// only (RequireRole on the routes). Only an organization of its own sets
// rules; a vendor org's members follow its client's.

// Rule scopes (sign_in_rules.scope).
const (
	SignInScopeOrg       = "org"
	SignInScopeTeam      = "team"
	SignInScopeCustomers = "customers"
	SignInScopeVendor    = "vendor"
)

// requirementNone in a PUT removes the scope's rule.
const requirementNone = "none"

// SetOAuthProviders gives the handler this server's Google and Microsoft
// keys. A sign-in rule may require only a provider that has keys.
func (h *Handler) SetOAuthProviders(p *OAuthProviders) {
	h.oauth = p
}

type signInRuleView struct {
	Scope          string  `json:"scope"`
	VendorTenantID *int64  `json:"vendor_tenant_id"`
	VendorName     *string `json:"vendor_name"`
	Requirement    string  `json:"requirement"`
}

var (
	errRuleConflict  = errors.New("auth: two providers would cover the same people")
	errRuleLocksSelf = errors.New("auth: the rule would lock the saver out")
)

// HandleListSignInRules is GET /api/org/sign-in-rules.
func (h *Handler) HandleListSignInRules(w http.ResponseWriter, r *http.Request) {
	tenantID := TenantIDFromContext(r.Context())
	if !h.ownOrgForRules(w, r, tenantID) {
		return
	}
	rules, err := h.listSignInRules(r.Context(), h.queries, tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "sign-in rules")
		return
	}
	httputil.Data(w, rules)
}

// HandleSetSignInRule is PUT /api/org/sign-in-rules
// {scope, vendor_tenant_id?, requirement}: sets one scope's rule, or removes
// it with requirement "none". Refused (409) when the result would put two
// providers on the same people (an 'org' provider rule and another provider
// on any other scope), or would refuse the saver's own session: an admin
// turns a rule on only once they meet it, so nobody locks the organization
// out of itself.
func (h *Handler) HandleSetSignInRule(w http.ResponseWriter, r *http.Request) {
	req, ok := h.decodeSignInRule(w, r)
	if !ok {
		return
	}

	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	userID := UserIDFromContext(ctx)
	if !h.ownOrgForRules(w, r, tenantID) {
		return
	}
	claims, _ := ClaimsFromContext(ctx)
	var rules []signInRuleView
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		if req.Requirement == requirementNone {
			if _, err := q.DeleteSignInRule(ctx, db.DeleteSignInRuleParams{TenantID: tenantID, Scope: req.Scope, VendorTenantID: req.VendorTenantID}); err != nil {
				return err
			}
		} else if _, err := q.UpsertSignInRule(ctx, db.UpsertSignInRuleParams{
			TenantID: tenantID, Scope: req.Scope, VendorTenantID: req.VendorTenantID,
			Requirement: req.Requirement, CreatedBy: &userID,
		}); err != nil {
			return err
		}
		var err error
		if rules, err = h.listSignInRules(ctx, q, tenantID); err != nil {
			return err
		}
		if providerConflict(rules) {
			return errRuleConflict
		}
		if claims != nil && signInRulesApply(claims) {
			missing, err := SignInMissing(ctx, q, tenantID, userID, claims.SignIn)
			if err != nil {
				return err
			}
			if missing != "" {
				return errRuleLocksSelf
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httputil.NotFound(w, "vendor organization")
		return
	case errors.Is(err, errRuleConflict):
		httputil.ErrorCode(w, http.StatusConflict, "provider_conflict",
			"The whole organization already needs another sign-in provider. Use the same provider, or two-step sign-in.")
		return
	case errors.Is(err, errRuleLocksSelf):
		httputil.ErrorCode(w, http.StatusConflict, "would_lock_you_out",
			"This rule covers you, and your session does not meet it. Sign in the way it requires first, then save it.")
		return
	case err != nil:
		httputil.ServerError(w, "save", "sign-in rule")
		return
	}
	logging.Info(ctx, "set sign-in rule", "sign-in-rule-set",
		logging.Label("sign_in_scope", req.Scope), logging.Label("sign_in_requirement", req.Requirement))
	httputil.Data(w, rules)
}

// signInRuleRequest is the body of a rule save or preview.
type signInRuleRequest struct {
	Scope          string `json:"scope"`
	VendorTenantID *int64 `json:"vendor_tenant_id"`
	Requirement    string `json:"requirement"`
}

// decodeSignInRule reads and checks a rule request; it answers 400 itself.
func (h *Handler) decodeSignInRule(w http.ResponseWriter, r *http.Request) (signInRuleRequest, bool) {
	var req signInRuleRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return req, false
	}
	switch req.Scope {
	case SignInScopeOrg, SignInScopeTeam, SignInScopeCustomers:
		if req.VendorTenantID != nil {
			httputil.BadRequest(w, "vendor_tenant_id is only for the vendor scope")
			return req, false
		}
	case SignInScopeVendor:
		if req.VendorTenantID == nil {
			httputil.BadRequest(w, "vendor_tenant_id is required for the vendor scope")
			return req, false
		}
	default:
		httputil.BadRequest(w, "scope must be org, team, customers or vendor")
		return req, false
	}
	switch req.Requirement {
	case requirementNone, RequireTwoStep:
	case RequireGoogle, RequireMicrosoft:
		if !h.oauth.Enabled(req.Requirement) {
			httputil.BadRequest(w, "this server does not offer that sign-in provider")
			return req, false
		}
	default:
		httputil.BadRequest(w, "requirement must be none, 2fa, google or microsoft")
		return req, false
	}
	return req, true
}

// errPreviewDone rolls back the trial save of a rule preview.
var errPreviewDone = errors.New("auth: rule preview")

// HandlePreviewSignInRule is POST /api/org/sign-in-rules/preview
// {scope, vendor_tenant_id?, requirement}: who a rule would cover, for the
// confirmation before saving it. The rule is saved in a transaction that is
// rolled back, so the count follows the same check as every request
// (sign_in_requirements). people: members the rule would add (vendor org
// members included; those another rule covers already do not count);
// without_two_step: those of them who sign in with a password and have
// two-step sign-in off. Changes nothing.
func (h *Handler) HandlePreviewSignInRule(w http.ResponseWriter, r *http.Request) {
	req, ok := h.decodeSignInRule(w, r)
	if !ok {
		return
	}
	if req.Requirement == requirementNone {
		httputil.BadRequest(w, "a preview needs a requirement")
		return
	}
	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	if !h.ownOrgForRules(w, r, tenantID) {
		return
	}
	var people, needSetup int
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		list := db.ListMembersRequiringParams{TenantID: tenantID, Requirement: req.Requirement}
		before, err := q.ListMembersRequiring(ctx, list)
		if err != nil {
			return err
		}
		covered := make(map[int64]bool, len(before))
		for _, m := range before {
			covered[m.ID] = true
		}
		if _, err := q.UpsertSignInRule(ctx, db.UpsertSignInRuleParams{
			TenantID: tenantID, Scope: req.Scope, VendorTenantID: req.VendorTenantID, Requirement: req.Requirement,
		}); err != nil {
			return err
		}
		after, err := q.ListMembersRequiring(ctx, list)
		if err != nil {
			return err
		}
		for _, m := range after {
			if covered[m.ID] {
				continue
			}
			people++
			if m.NeedsSetup {
				needSetup++
			}
		}
		return errPreviewDone
	})
	switch {
	case errors.Is(err, errPreviewDone):
	case errors.Is(err, pgx.ErrNoRows):
		httputil.NotFound(w, "vendor organization")
		return
	default:
		httputil.ServiceError(w, err, "preview", "sign-in rule")
		return
	}
	httputil.Data(w, map[string]any{"people": people, "without_two_step": needSetup})
}

// ownOrgForRules answers 403 for an organization that may not set rules: a
// vendor org (its client's rules hold) or the demo organization.
func (h *Handler) ownOrgForRules(w http.ResponseWriter, r *http.Request, tenantID int64) bool {
	t, err := h.queries.GetTenant(r.Context(), tenantID)
	if err != nil {
		httputil.DBError(w, err, "organization")
		return false
	}
	if t.Kind == TenantKindVendor || t.Kind == TenantKindDemo {
		httputil.Error(w, http.StatusForbidden, "sign-in rules are set by your own organization")
		return false
	}
	return true
}

func (h *Handler) listSignInRules(ctx context.Context, q db.Querier, tenantID int64) ([]signInRuleView, error) {
	rows, err := q.ListSignInRules(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]signInRuleView, 0, len(rows))
	for _, row := range rows {
		out = append(out, signInRuleView{Scope: row.Scope, VendorTenantID: row.VendorTenantID, VendorName: row.VendorName, Requirement: row.Requirement})
	}
	return out, nil
}

// providerConflict reports an 'org' rule for one provider beside a rule for
// another provider: the people of that other scope could meet neither.
func providerConflict(rules []signInRuleView) bool {
	orgProvider := ""
	for _, r := range rules {
		if r.Scope == SignInScopeOrg && r.Requirement != RequireTwoStep {
			orgProvider = r.Requirement
		}
	}
	if orgProvider == "" {
		return false
	}
	for _, r := range rules {
		if r.Requirement != RequireTwoStep && r.Requirement != orgProvider {
			return true
		}
	}
	return false
}
