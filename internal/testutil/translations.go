package testutil

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// KeyedTranslation is one translation of a file as a test reads it back.
type KeyedTranslation struct {
	Status       string
	Locked       bool
	Text         string
	ConfirmedVia string
	EditedBy     *int64
	Origin       string   // empty when the row has none
	MatchPercent string   // TM match percent; empty when the row has none
	History      []string // history kinds, oldest first
}

// TranslationsByKey reads the translations of fileID in lang by segment key.
func TranslationsByKey(t *testing.T, pool *pgxpool.Pool, fileID int64, lang string) map[string]KeyedTranslation {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT s.segment_key, t.status::text, t.locked, coalesce(t.active_text, ''), t.confirmed_via, t.edited_by,
		       coalesce(t.origin::text, ''), coalesce(t.tm_match_percent::text, ''),
		       coalesce((SELECT array_agg(h.kind::text ORDER BY h.id) FROM translation_history h WHERE h.translation_id = t.id), '{}')
		FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.target_language = $2`, fileID, lang)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]KeyedTranslation{}
	for rows.Next() {
		var key string
		var r KeyedTranslation
		if err := rows.Scan(&key, &r.Status, &r.Locked, &r.Text, &r.ConfirmedVia, &r.EditedBy, &r.Origin, &r.MatchPercent, &r.History); err != nil {
			t.Fatal(err)
		}
		got[key] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}
