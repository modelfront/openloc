package database

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPoolConfig_MaxConns(t *testing.T) {
	pgxDefault := func(t *testing.T, url string) int32 {
		t.Helper()
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.MaxConns
	}
	const plainURL = "postgres://u:p@localhost:5432/db?sslmode=disable"
	cases := []struct {
		name     string
		url      string
		maxConns int32
		want     int32
	}{
		{"the setting sizes the pool", plainURL, 17, 17},
		{"the URL's pool_max_conns wins over the setting", "postgres://u:p@localhost:5432/db?sslmode=disable&pool_max_conns=3", 17, 3},
		{"pool_max_conns in a keyword DSN wins too", "host=localhost user=u dbname=db pool_max_conns=3", 17, 3},
		{"no setting keeps pgx's default", plainURL, 0, pgxDefault(t, plainURL)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := poolConfig(tc.url, tc.maxConns)
			if err != nil {
				t.Fatalf("poolConfig: %v", err)
			}
			if cfg.MaxConns != tc.want {
				t.Errorf("MaxConns = %d, want %d", cfg.MaxConns, tc.want)
			}
		})
	}
}

func TestPoolConfig_RejectsABadURL(t *testing.T) {
	if _, err := poolConfig("postgres://u:p@localhost:5432/db?pool_max_conns=zero", 10); err == nil {
		t.Fatal("want an error for a pool_max_conns that is not a number")
	}
}
