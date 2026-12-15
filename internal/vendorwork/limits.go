package vendorwork

import (
	"context"
	"net/http"

	"openloc/internal/assignlimit"
	"openloc/internal/httputil"
)

// HandleLimitOptions — GET /api/vendor-work/limit-options: the client's steps
// and Domain values the vendor org's admins may put on their members (those
// the client allows the vendor org, all of them while it set none), and the
// allowed ones no enabled member can take, for the Members page's warning.
// Owner/admin of the vendor org. Nothing else of the client shows.
func (h *Handler) HandleLimitOptions(w http.ResponseWriter, r *http.Request) {
	out, err := h.LimitOptions(r.Context())
	if httputil.ServiceError(w, err, "list", "limit options") {
		return
	}
	httputil.Data(w, out)
}

// LimitOptions is HandleLimitOptions for the vendor org in ctx.
func (s *Service) LimitOptions(ctx context.Context) (assignlimit.Options, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return assignlimit.Options{}, err
	}
	return assignlimit.VendorOptions(ctx, s.queries, sc.clientID, sc.vendorID)
}
