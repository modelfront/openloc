package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// VendorPair is one language pair a vendor org's people cover.
type VendorPair struct {
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
}

// AssignableVendor is a vendor org a client may hand tasks to.
type AssignableVendor struct {
	ID            int64        `json:"id"`
	Name          string       `json:"name"`
	LanguagePairs []VendorPair `json:"language_pairs"`
}

// ListAssignableVendors is the client's vendor orgs with the pairs their
// enabled people cover.
func ListAssignableVendors(ctx context.Context, q db.Querier, tenantID int64) ([]AssignableVendor, error) {
	rows, err := q.ListAssignableVendorOrgs(ctx, &tenantID)
	if err != nil {
		return nil, fmt.Errorf("list vendor orgs: %w", err)
	}
	out := make([]AssignableVendor, len(rows))
	for i, r := range rows {
		out[i] = AssignableVendor{ID: r.ID, Name: r.Name, LanguagePairs: []VendorPair{}}
		if err := json.Unmarshal(r.LanguagePairs, &out[i].LanguagePairs); err != nil {
			return nil, fmt.Errorf("decode vendor pairs: %w", err)
		}
	}
	return out, nil
}

// HandleListAssignableVendors — GET /api/assignable-vendors. The vendor orgs
// the assign pickers offer. Manager-level, like assigning: owners, admins
// and project managers.
func (h *Handler) HandleListAssignableVendors(w http.ResponseWriter, r *http.Request) {
	vendors, err := ListAssignableVendors(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()))
	if err != nil {
		httputil.ServerError(w, "list", "vendor organizations")
		return
	}
	httputil.Data(w, vendors)
}
