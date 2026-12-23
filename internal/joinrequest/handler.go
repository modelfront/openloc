package joinrequest

import (
	"errors"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Handler serves the join requests: HandleRequest and HandlePortalRequest are
// identity routes, HandleList and HandleDismiss need an owner or admin.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// HandleRequest files the signed-in person's request to join the organization
// of their email domain. An identity route: the person belongs to no
// organization yet.
func (h *Handler) HandleRequest(w http.ResponseWriter, r *http.Request) {
	h.request(w, r, auth.JoinKindTeam)
}

// HandlePortalRequest files the signed-in person's request to use the
// translation portal of the organization of their email domain, for a portal
// that is closed to its domain. An identity route, like HandleRequest.
func (h *Handler) HandlePortalRequest(w http.ResponseWriter, r *http.Request) {
	h.request(w, r, auth.JoinKindPortal)
}

func (h *Handler) request(w http.ResponseWriter, r *http.Request, kind string) {
	err := h.svc.Request(r.Context(), auth.UserIDFromContext(r.Context()), kind)
	switch {
	case errors.Is(err, ErrNoOrg):
		httputil.ErrorCode(w, http.StatusNotFound, "no_org", "No organization uses your email domain.")
	case errors.Is(err, ErrOrgInactive):
		httputil.ErrorCode(w, http.StatusConflict, "org_inactive", "The organization for your email domain is not active. Contact our team.")
	case errors.Is(err, ErrAlreadyMember):
		httputil.ErrorCode(w, http.StatusConflict, "already_member", "You already belong to this organization.")
	case err != nil:
		logging.Error(r.Context(), err, "join request not filed", "join-request-failed")
		httputil.ServerError(w, "send", "request")
	default:
		httputil.NoContent(w)
	}
}

// listPageMax caps one page of the Team list's join requests.
const listPageMax = 100

// HandleList lists one page of the organization's open join requests, newest
// first, searched by email or name (`q`). Owner/admin.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	page, err := httputil.ParseOffsetPage(r, listPageMax)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	rows, err := h.svc.q.ListOpenJoinRequestsPage(r.Context(), db.ListOpenJoinRequestsPageParams{
		TenantID: auth.TenantIDFromContext(r.Context()), Q: page.Q, Off: page.Off(), Lim: page.Limit + 1,
	})
	if err != nil {
		logging.Error(r.Context(), err, "join requests not listed", "join-request-list-failed")
		httputil.ServerError(w, "load", "join requests")
		return
	}
	hasMore := len(rows) > int(page.Limit)
	if hasMore {
		rows = rows[:page.Limit]
	}
	var total int64
	items := make([]JoinRequest, len(rows))
	for i, row := range rows {
		items[i] = JoinRequest{ID: row.ID, UserID: row.UserID, Email: row.Email, Name: row.Name, Kind: row.Kind, RequestedAt: row.RequestedAt.Time}
		total = row.Total
	}
	total = httputil.PageTotal(page.Cursor, len(items), total)
	httputil.Paginated(w, items, page.Cursor+int64(len(items)), hasMore, total)
}

// HandleDismiss dismisses one open join request of the organization; the
// person is not told. Owner/admin.
func (h *Handler) HandleDismiss(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "requestID")
	if err != nil {
		httputil.BadRequest(w, "invalid request id")
		return
	}
	n, err := h.svc.q.DismissJoinRequest(r.Context(), db.DismissJoinRequestParams{ID: id, TenantID: auth.TenantIDFromContext(r.Context())})
	if err != nil {
		logging.Error(r.Context(), err, "join request not dismissed", "join-request-dismiss-failed")
		httputil.ServerError(w, "dismiss", "request")
		return
	}
	if n == 0 {
		httputil.NotFound(w, "join request")
		return
	}
	logging.Info(r.Context(), "join request dismissed", "join-request-dismissed")
	httputil.NoContent(w)
}
