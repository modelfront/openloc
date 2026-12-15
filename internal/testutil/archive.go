package testutil

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SetProjectArchived stamps or clears a project's archived_at straight in the
// database, for tests whose subject is what an archived project does rather
// than how it is archived.
func SetProjectArchived(t testing.TB, pool *pgxpool.Pool, projectID int64, archived bool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE projects SET archived_at = CASE WHEN $2::bool THEN now() END WHERE id = $1`, projectID, archived); err != nil {
		t.Fatalf("set project %d archived=%v: %v", projectID, archived, err)
	}
}
