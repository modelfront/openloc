package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AgeProject moves every clock of a project back by d: the project, its
// history, its files, its jobs and its translations (the job counts follow
// the translations). Each clock moves by the same amount, so their order
// stays: a translation written after its job closed is still after it.
func AgeProject(t testing.TB, pool *pgxpool.Pool, projectID int64, d time.Duration) {
	t.Helper()
	for _, sql := range []string{
		`UPDATE translations tr SET updated_at = tr.updated_at - $2::float8 * interval '1 second'
		 FROM segments s JOIN files f ON f.id = s.file_id
		 WHERE tr.segment_id = s.id AND f.project_id = $1`,
		`UPDATE jobs j SET updated_at = j.updated_at - $2::float8 * interval '1 second' FROM files f WHERE j.file_id = f.id AND f.project_id = $1`,
		`UPDATE files SET updated_at = updated_at - $2::float8 * interval '1 second' WHERE project_id = $1`,
		`UPDATE project_events SET created_at = created_at - $2::float8 * interval '1 second' WHERE project_id = $1`,
		`UPDATE projects SET updated_at = updated_at - $2::float8 * interval '1 second' WHERE id = $1`,
	} {
		if _, err := pool.Exec(context.Background(), sql, projectID, d.Seconds()); err != nil {
			t.Fatalf("age project %d: %v", projectID, err)
		}
	}
}
