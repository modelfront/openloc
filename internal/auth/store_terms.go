package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/pkg/storeapi"
)

// FieldAcceptStoreTerms is the request field of the tick that accepts the
// OpenLoc Integration Store Terms for a new organization: on the first-run
// setup and at sign-up.
const FieldAcceptStoreTerms = "accept_store_terms"

// ErrStoreTermsRequired refuses a new organization whose maker did not
// tick the Store Terms.
var ErrStoreTermsRequired = errors.New("the Store Terms are not accepted")

const msgStoreTermsRequired = "Accept the OpenLoc Integration Store Terms to create the organization."

// SetStoreTermsPaper gives the Store Terms as the paper the tick of a new
// organization shows (storeterms.Service.Paper).
func (h *Handler) SetStoreTermsPaper(paper func(context.Context) storeapi.Paper) {
	h.storeTermsPaper = paper
}

// storeTermsVersion is the version of the Store Terms the server knows; ""
// when none.
func (h *Handler) storeTermsVersion(ctx context.Context) string {
	if p := h.storeTermsTick(ctx); p != nil {
		return p.Version
	}
	return ""
}

// storeTermsTick is the paper the tick of a new organization shows; nil
// when none is set.
func (h *Handler) storeTermsTick(ctx context.Context) *storeapi.Paper {
	if h.storeTermsPaper == nil {
		return nil
	}
	p := h.storeTermsPaper(ctx)
	return &p
}

// refuseStoreTerms writes the refusal of a new organization without the tick.
func refuseStoreTerms(w http.ResponseWriter) {
	httputil.FieldError(w, http.StatusBadRequest, FieldAcceptStoreTerms, msgStoreTermsRequired)
}

// RecordStoreTerms writes tenantID's yes to the Store Terms, given by userID
// (0: no user), on q: who, when, and the version the server knows ("":
// none). Every first yes writes it this way: setup, sign-up, the held page
// and the hosted papers. The first record is kept.
func RecordStoreTerms(ctx context.Context, q db.Querier, tenantID, userID int64, version string) error {
	uid := &userID
	if userID == 0 {
		uid = nil
	}
	var v *string
	if version != "" {
		v = &version
	}
	if err := q.AcceptStoreTerms(ctx, db.AcceptStoreTermsParams{TenantID: tenantID, UserID: uid, TermsVersion: v}); err != nil {
		return fmt.Errorf("record Store Terms: %w", err)
	}
	return nil
}
