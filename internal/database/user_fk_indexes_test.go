package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// unindexedUserFKs lists every foreign key column that references users(id)
// and leads no valid index usable for that lookup: a full index, or a partial
// one whose only condition is that the column is not null.
const unindexedUserFKs = `
SELECT c.conrelid::regclass::text || '.' || a.attname
FROM pg_constraint c
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass
  AND NOT EXISTS (
    SELECT 1 FROM pg_index i
    WHERE i.indrelid = c.conrelid AND i.indisvalid AND i.indkey[0] = c.conkey[1]
      AND (i.indpred IS NULL
           OR pg_get_expr(i.indpred, i.indrelid) = '(' || quote_ident(a.attname) || ' IS NOT NULL)')
  )
ORDER BY 1`

// TestUserForeignKeysIndexed keeps erasing a person fast: deleting a users row
// looks up the referencing rows of every foreign key to users, and a column
// without an index makes each of those lookups read its whole table.
func TestUserForeignKeysIndexed(t *testing.T) {
	db := setupDB(t)
	if err := goose.Up(db, migrationsDir(), goose.WithAllowMissing()); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	rows, err := db.Query(unindexedUserFKs)
	if err != nil {
		t.Fatalf("query foreign keys: %v", err)
	}
	defer rows.Close()
	var missing []string
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatalf("scan: %v", err)
		}
		missing = append(missing, col)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("foreign keys to users without an index (add one in a migration, "+
			"partial WHERE <col> IS NOT NULL for a nullable column): %v", missing)
	}
}
