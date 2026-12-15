package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeAppStoreStateRow = int64(20261130134123)
	verAppStoreStateRow       = int64(20261130171620)
)

// TestMigrationAppStoreStateRow: a saved connection without a state gets one
// 'active' row dated from its connect; one with a state, or no connection at
// all (a hosted server before its first report), gets none.
func TestMigrationAppStoreStateRow(t *testing.T) {
	const connect = `INSERT INTO app_store_connection (instance_id, secret_encrypted, plan, instance_key, key_expires_at, company, admin_email, connected_at)
		VALUES ('iid-1', 'x', 'own_content', 'key', now(), 'Acme', 'ops@acme.example', '2026-11-20T10:00:00Z')`
	for _, tc := range []struct {
		name  string
		setup []string
		// total is the number of history rows after Up; added how many are
		// the migration's.
		total, added int
	}{
		{"a connection without a state", []string{connect}, 1, 1},
		{"a connection with a state", []string{connect,
			`INSERT INTO app_store_access_history (instance_id, state, reason) VALUES ('iid-1', 'trial', 'own')`}, 1, 0},
		{"a connection beside another instance's state", []string{connect,
			`INSERT INTO app_store_access_history (instance_id, state, reason) VALUES ('iid-0', 'revoked', 'own')`}, 2, 1},
		{"no connection", nil, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqldb := setupDB(t)
			dir := migrationsDir()
			f := &routerFixture{t: t, db: sqldb}
			if err := goose.UpTo(sqldb, dir, verBeforeAppStoreStateRow); err != nil {
				t.Fatalf("up to pre-migration: %v", err)
			}
			for _, q := range tc.setup {
				if _, err := sqldb.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			check := func(step string) {
				t.Helper()
				t.Log(step)
				f.count(tc.total, `SELECT count(*) FROM app_store_access_history`)
				f.count(tc.added, `SELECT count(*) FROM app_store_access_history WHERE instance_id = 'iid-1' AND state = 'active' AND reason = ''
					AND since = '2026-11-20T10:00:00Z' AND license_ends_at IS NULL AND access_ends_at IS NULL`)
			}
			if err := goose.UpTo(sqldb, dir, verAppStoreStateRow); err != nil {
				t.Fatalf("up: %v", err)
			}
			check("after up")
			if err := goose.DownTo(sqldb, dir, verBeforeAppStoreStateRow); err != nil {
				t.Fatalf("down: %v", err)
			}
			if err := goose.UpTo(sqldb, dir, verAppStoreStateRow); err != nil {
				t.Fatalf("up again: %v", err)
			}
			check("after down and up again")
		})
	}
}
