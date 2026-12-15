package appearance

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// appearanceReader answers GetUserAppearance with err; any other query
// panics through the nil embedded Querier.
type appearanceReader struct {
	db.Querier
	err error
}

func (q appearanceReader) GetUserAppearance(context.Context, int64) (db.GetUserAppearanceRow, error) {
	return db.GetUserAppearanceRow{}, q.err
}

func getAppearance(t *testing.T, q db.Querier) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/appearance", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 7, TenantID: 1, Role: "linguist"}))
	rec := httptest.NewRecorder()
	NewHandler(q).HandleGet(rec, req)
	return rec
}

// A user with no row yet gets the defaults. A read that fails is an error,
// never defaults: the page keeps what it is answered and saves it back whole,
// which would overwrite the stored palettes and event theme settings.
func TestHandleGetOnlyNoRowMeansDefaults(t *testing.T) {
	if rec := getAppearance(t, appearanceReader{err: pgx.ErrNoRows}); rec.Code != http.StatusOK {
		t.Errorf("no row yet: status %d, want 200 with defaults", rec.Code)
	}
	if rec := getAppearance(t, appearanceReader{err: errors.New("connection reset")}); rec.Code != http.StatusInternalServerError {
		t.Errorf("failed read: status %d, want 500, never defaults", rec.Code)
	}
}
