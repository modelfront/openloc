package main

import (
	"context"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/logging"
	"openloc/internal/promexport"
)

// startMetrics serves the Prometheus numbers on METRICS_ADDR, a listener of
// its own that the public ingress never routes to, until ctx ends.
func startMetrics(ctx context.Context, addr string, pool *pgxpool.Pool, queries *db.Queries,
	redis *asynq.Client, queues *asynq.Inspector, storage *file.Storage) {
	promexport.Register(promexport.NewStateCollector(promexport.StateConfig{
		Jobs:   queries,
		Queues: queues,
		Probes: []promexport.Probe{
			// The check /health/complete runs.
			{Name: "postgres", Check: func(ctx context.Context) error { return database.DeepHealthCheck(ctx, pool) }},
			{Name: "redis", Check: func(context.Context) error { return redis.Ping() }},
			{Name: "object_storage", Check: storage.Ping},
		},
	}))
	registerSandboxMetrics(extension.DefaultSandboxes)
	go func() {
		defer errtrack.Monitor(ctx, "startup", "metrics-server")
		serveMetrics(ctx, addr)
	}()
}

// serveMetrics runs the listener and reports when it cannot start or stops.
// It never stops the app: a taken monitoring port must not take the product
// down. The notice, and the alert on a scrape target that is down, say this
// replica's numbers are missing.
func serveMetrics(ctx context.Context, addr string) {
	if err := promexport.Serve(ctx, addr); err != nil {
		logging.Error(ctx, err, "metrics listener failed; serving without /metrics", "metrics-listener-failed")
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class:     errtrack.ClassMetricsUnavailable,
			Message:   "metrics listener failed",
			Subsystem: "metrics",
			Event:     "metrics-listener-failed",
		})
	}
}

// registerSandboxMetrics exports the integration sandboxes of this process:
// how many are alive, the limit, and how long callers waited for one.
func registerSandboxMetrics(s *extension.Sandboxes) {
	stat := func(f func(extension.SandboxStats) float64) func() float64 {
		return func() float64 { return f(s.Stats()) }
	}
	ns := promexport.Namespace
	promexport.Register(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Namespace: ns, Name: "extension_sandboxes",
		Help: "Integration sandboxes alive in this process."},
		stat(func(st extension.SandboxStats) float64 { return float64(st.Alive) })))
	promexport.Register(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Namespace: ns, Name: "extension_sandboxes_limit",
		Help: "The most integration sandboxes this process keeps alive."},
		stat(func(st extension.SandboxStats) float64 { return float64(st.Limit) })))
	promexport.Register(prometheus.NewCounterFunc(prometheus.CounterOpts{Namespace: ns, Name: "extension_sandbox_waits_total",
		Help: "Callers that waited for an integration sandbox."},
		stat(func(st extension.SandboxStats) float64 { return float64(st.Waits) })))
	promexport.Register(prometheus.NewCounterFunc(prometheus.CounterOpts{Namespace: ns, Name: "extension_sandbox_wait_seconds_total",
		Help: "Time callers spent waiting for an integration sandbox, in all."},
		stat(func(st extension.SandboxStats) float64 { return st.WaitTime.Seconds() })))
}
