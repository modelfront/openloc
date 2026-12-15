package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TMEntryStamps is who created a TM entry and when, who changed it last and
// when, and where it comes from: "editor" or "import" ("" is "import").
type TMEntryStamps struct {
	CreatedBy, UpdatedBy string
	CreatedAt, UpdatedAt time.Time
	Origin               string
}

// SeedTMEntryStamped stores one confirmed TM entry with the given stamps as
// they are (no query sets both users and both dates), and returns its id.
func SeedTMEntryStamped(t testing.TB, pool *pgxpool.Pool, tmID int64, sourceLang, targetLang, source, target string, s TMEntryStamps) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		                                source_hash, target_hash, created_by, updated_by, tu_id, created_at, updated_at, origin)
		VALUES ($1, $2, $3, $4, $5, md5($4), md5($5), $6, $7, '', $8, $9, COALESCE(NULLIF($10::text, ''), 'import')::tm_entry_origin)
		RETURNING id`,
		tmID, sourceLang, targetLang, source, target, s.CreatedBy, s.UpdatedBy, s.CreatedAt, s.UpdatedAt, s.Origin,
	).Scan(&id); err != nil {
		t.Fatalf("seed stamped TM entry %q: %v", source, err)
	}
	return id
}
