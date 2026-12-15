package qa

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Access scope for the handlers below: owner, admin and project manager, like
// every other QA profile route (RequireManager on the route group).

// DuplicateProfile copies a profile and all its rules into a new profile named
// "<name> (copy)", numbered like an import when that name is taken. It goes
// through the export file, so a copy carries exactly what an export does.
func DuplicateProfile(ctx context.Context, q db.Querier, pool *pgxpool.Pool, tenantID, id int64) (db.QaProfile, error) {
	f, err := ExportProfile(ctx, q, tenantID, id)
	if err != nil {
		return db.QaProfile{}, err
	}
	f.Name += " (copy)"
	return ImportProfile(ctx, q, pool, tenantID, f)
}

// HandleDuplicateProfile creates a copy of a profile with all its rules.
func (h *Handler) HandleDuplicateProfile(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "profileID")
	if err != nil {
		httputil.BadRequest(w, "invalid profile ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	profile, err := DuplicateProfile(r.Context(), h.queries, h.service.pool, tenantID, id)
	if err != nil {
		httputil.ServiceError(w, err, "duplicate", "QA profile")
		return
	}
	httputil.Created(w, profile)
}

// HandleUpsertRules creates or replaces several rules of a profile in one
// transaction: the page's group actions (all checks of a group on, off, or
// at one severity). A bad rule leaves every rule as it was.
func (h *Handler) HandleUpsertRules(w http.ResponseWriter, r *http.Request) {
	profileID, err := httputil.ParseID(r, "profileID")
	if err != nil {
		httputil.BadRequest(w, "invalid profile ID")
		return
	}
	var req struct {
		Rules []RuleInput `json:"rules"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "rules is required")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	rules, err := UpsertRules(r.Context(), h.queries, h.service.pool, tenantID, profileID, req.Rules)
	if err != nil {
		httputil.ServiceError(w, err, "upsert", "QA rules")
		return
	}
	httputil.Data(w, toRuleResponseList(rules))
}
