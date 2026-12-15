package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
)

// downQuerier fails every membership lookup as a broken database does.
type downQuerier struct{ db.Querier }

func (downQuerier) GetMembership(context.Context, db.GetMembershipParams) (db.Membership, error) {
	return db.Membership{}, errors.New("connection refused")
}

// A failed membership lookup is a server error, not "organization not
// found", when a member selects an organization or its test organization.
func TestSelectOrg_DatabaseErrorIs500(t *testing.T) {
	h := &Handler{queries: downQuerier{}}
	for name, handle := range map[string]http.HandlerFunc{
		"organization":      h.HandleSelectOrg,
		"test organization": h.HandleSelectTestOrg,
	} {
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("tenantID", "7")
		ctx := context.WithValue(WithClaims(context.Background(), &Claims{UserID: 1}), chi.RouteCtxKey, rctx)
		rec := httptest.NewRecorder()
		handle(rec, httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d, want 500", name, rec.Code)
		}
	}
}
