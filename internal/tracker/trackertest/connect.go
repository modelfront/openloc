package trackertest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/storeapi"
)

// Connect gives the server a Store connection holding key, valid until
// expires: what the tracker calls are made with.
func Connect(t testing.TB, q db.Querier, key string, expires time.Time) {
	t.Helper()
	if err := q.RecordAppStoreAccess(context.Background(), db.RecordAppStoreAccessParams{InstanceID: "test-instance", State: storeapi.StateActive}); err != nil {
		t.Fatal(err)
	}
	if err := q.SaveAppStoreConnection(context.Background(), db.SaveAppStoreConnectionParams{
		InstanceID: "test-instance", SecretEncrypted: "unused", Plan: "own_content", InstanceKey: key,
		KeyExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true}, Company: "Test", AdminEmail: "ops@test.com",
	}); err != nil {
		t.Fatal(err)
	}
}
