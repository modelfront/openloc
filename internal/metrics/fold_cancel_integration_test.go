package metrics_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/metrics"
)

// cancelAfterFirstQuery cancels its context when the first query ends.
type cancelAfterFirstQuery struct {
	cancel context.CancelFunc
	done   bool
}

func (c *cancelAfterFirstQuery) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (c *cancelAfterFirstQuery) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {
	if !c.done {
		c.done = true
		c.cancel()
	}
}

// A chart whose request ends between its first query and the fold returns
// the request's error, not a quietly truncated chart.
func TestIntegrationMetricsFoldPassesCancellationUp(t *testing.T) {
	f := newMetricsFixture(t)
	f.seedFoldUsers(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tracer := &cancelAfterFirstQuery{cancel: cancel}
	cfg, err := pgxpool.ParseConfig(f.pool.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	req := foldRequest
	req.From, req.To = time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1)
	res, err := metrics.Run(ctx, pool, f.tenantA.ID, req)
	if !tracer.done {
		t.Fatal("the first query never ran")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = (%+v, %v), want context.Canceled", res, err)
	}
}
