package ai_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// DELETE .../connections/{id} deletes by id and vendor with no tenant column,
// so the handler's connection lookup is the only tenant guard. The victim
// connection has no keys: the "still in use" refusal cannot hide a missing
// tenant check.
func TestIntegrationAIConnection_OtherTenantCannotDelete(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	victimOwner, victim := testutil.RegisterUser(t, q, "victim")
	attackerOwner, attacker := testutil.RegisterUser(t, q, "attacker")

	vendor, err := q.UpsertAIVendor(ctx, db.UpsertAIVendorParams{TenantID: victim, Provider: "openai"})
	if err != nil {
		t.Fatalf("UpsertAIVendor: %v", err)
	}
	conn, err := q.CreateAIConnection(ctx, db.CreateAIConnectionParams{VendorID: vendor.ID, Name: "victim-empty"})
	if err != nil {
		t.Fatalf("CreateAIConnection: %v", err)
	}
	path := fmt.Sprintf("/api/ai/vendors/openai/connections/%d", conn.ID)

	// exists reads the row straight from the table, whatever the tenant.
	exists := func(t *testing.T) bool {
		t.Helper()
		var id int64
		err := pool.QueryRow(ctx, `SELECT id FROM ai_connections WHERE id = $1`, conn.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return false
		}
		if err != nil {
			t.Fatalf("read ai_connections: %v", err)
		}
		return true
	}

	rec := testutil.DoRequest(t, router, http.MethodDelete, path, nil, attackerOwner, attacker)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !exists(t) {
		t.Fatal("another org's DELETE removed the connection")
	}

	rec = testutil.DoRequest(t, router, http.MethodDelete, path, nil, victimOwner, victim)
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if exists(t) {
		t.Error("owner's DELETE returned 204 but the connection is still there")
	}
}
