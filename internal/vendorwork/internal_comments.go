package vendorwork

import (
	"context"
	"fmt"
	"net/http"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// HandleInternalComments — GET /api/vendor-work/internal-comments?job_ids=:
// InternalThreads. For the vendor's admins and project managers, who deliver.
func (h *Handler) HandleInternalComments(w http.ResponseWriter, r *http.Request) {
	ids, ok := parseIDList(r.URL.Query().Get("job_ids"))
	if !ok {
		httputil.BadRequest(w, "job_ids must name 1 to 200 jobs")
		return
	}
	rows, err := h.InternalThreads(r.Context(), ids)
	if httputil.ServiceError(w, err, "count", "comment threads") {
		return
	}
	httputil.Data(w, rows)
}

// InternalThreads is how many open internal comment threads the vendor has
// on each of jobIDs: the threads a delivery with "share_comments" shares with
// the client. A job with none, or of another client, is left out.
func (s *Service) InternalThreads(ctx context.Context, jobIDs []int64) ([]db.CountVendorInternalThreadsRow, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.queries.CountVendorInternalThreads(ctx, db.CountVendorInternalThreadsParams{
		JobIds: jobIDs, ClientTenantID: sc.clientID, VendorTenantID: sc.vendorID,
	})
	if err != nil {
		return nil, fmt.Errorf("count internal comment threads: %w", err)
	}
	return rows, nil
}
