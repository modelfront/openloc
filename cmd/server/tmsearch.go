package main

import (
	"context"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/config"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/pglisten"
	"openloc/internal/promexport"
	"openloc/internal/tmsearch"
)

// startupESWait is how long startup waits for Elasticsearch before it serves
// without it; fuzzy TM lookups fail until it answers, nothing else does.
const startupESWait = 30 * time.Second

// newTMSearch builds the TM search client and its indexer. A bad URL is a
// configuration error and stops the start; an unreachable Elasticsearch does
// not.
func newTMSearch(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, enq tmsearch.TaskEnqueuer) (*tmsearch.Client, *tmsearch.Indexer) {
	client, err := tmsearch.New(tmsearch.Config{URL: cfg.ElasticsearchURL, Password: cfg.ElasticsearchPassword, Alias: cfg.ElasticsearchIndex})
	if err != nil {
		fatal(ctx, err, "TM search client misconfigured", "startup-elasticsearch-config-invalid")
	}
	return client, tmsearch.NewIndexer(pool, client, enq)
}

// startTMSearch wires the index's sync: the outbox notices queue a drain, and
// in the background startup waits for Elasticsearch, then creates the index
// (and its first backfill) if it is missing. The scheduler's minute sweep
// (registerTMSearchSweep) covers anything a notice missed.
func startTMSearch(ctx context.Context, ix *tmsearch.Indexer, enq tmsearch.TaskEnqueuer, listener *pglisten.Listener) {
	promexport.Register(tmsearch.NewCollector(ix))
	waker := tmsearch.NewWaker(enq)
	listener.Handle(tmsearch.OutboxChannel, waker)
	go func() {
		defer errtrack.Monitor(ctx, "startup", "tm-index-waker")
		waker.Run(ctx)
	}()
	go func() {
		defer errtrack.Monitor(ctx, "startup", "tm-index-ensure")
		if err := ix.WaitReachable(ctx, startupESWait); err != nil {
			logging.Error(ctx, err, "Elasticsearch is unreachable; fuzzy TM lookups fail until it answers",
				"startup-elasticsearch-unreachable")
			return
		}
		if err := ix.EnsureAndBackfill(ctx); err != nil {
			logging.Error(ctx, err, "TM index setup failed; the drain retries it every minute", "startup-tm-index-failed")
			return
		}
		logging.Info(ctx, "TM search index ready or being built", "startup-tm-index-ok")
	}()
}

// registerTMSearchSweep queues a drain every minute: the safety net under the
// outbox notices, and how a server that started without Elasticsearch creates
// the index once it answers.
func registerTMSearchSweep(ctx context.Context, s *asynq.Scheduler, queue string) {
	opts := append([]asynq.Option{asynq.Queue(queue)}, tmsearch.DrainTaskOptions()...)
	if _, err := s.Register("@every 1m", tmsearch.NewDrainTask(), opts...); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}
}
