package database

import (
	"context"
	"fmt"
	"net/url"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"
)

// New opens a pool with pgx's default size, max(4, NumCPU), unless the URL
// sets pool_max_conns. Short commands (migrate, create-org, seeds) use it.
func New(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return NewWithMaxConns(ctx, databaseURL, 0)
}

// NewWithMaxConns opens a pool of at most maxConns connections. A
// pool_max_conns in the URL wins over maxConns; 0 keeps pgx's default.
func NewWithMaxConns(ctx context.Context, databaseURL string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := poolConfig(databaseURL, maxConns)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}

// dsnMaxConns finds pool_max_conns in a keyword/value connection string.
var dsnMaxConns = regexp.MustCompile(`(^|\s)pool_max_conns\s*=`)

func poolConfig(databaseURL string, maxConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	if maxConns > 0 && !setsMaxConns(databaseURL) {
		cfg.MaxConns = maxConns
	}
	return cfg, nil
}

// setsMaxConns reports whether the connection string names pool_max_conns,
// in URL or keyword/value form.
func setsMaxConns(databaseURL string) bool {
	if u, err := url.Parse(databaseURL); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		return u.Query().Has("pool_max_conns")
	}
	return dsnMaxConns.MatchString(databaseURL)
}
