package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"openloc/internal/config"
	"openloc/internal/database"
	"openloc/internal/tmsearch"
)

// openTMIndex connects to the database and Elasticsearch for a one-shot
// command. close releases the database.
func openTMIndex(ctx context.Context, cfg config.Config) (ix *tmsearch.Indexer, closeFn func(), err error) {
	pool, err := database.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect: %w", err)
	}
	if err := database.VerifyMigrated(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("the database is not migrated (run `server migrate` first): %w", err)
	}
	client, err := tmsearch.New(tmsearch.Config{URL: cfg.ElasticsearchURL, Password: cfg.ElasticsearchPassword, Alias: cfg.ElasticsearchIndex})
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	ix = tmsearch.NewIndexer(pool, client, nil)
	if err := ix.WaitReachable(ctx, startupESWait); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("elasticsearch at %s does not answer: %w", cfg.ElasticsearchURL, err)
	}
	return ix, pool.Close, nil
}

// runTMReindex rebuilds the index beside the live one and swaps it in. Live
// searches keep running on the old index until the swap; the server's drain
// writes every change made meanwhile to both.
func runTMReindex(ctx context.Context, cfg config.Config, stdout io.Writer) error {
	ix, closeFn, err := openTMIndex(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	fmt.Fprintln(stdout, "rebuilding the TM search index…")
	if err := ix.Rebuild(ctx); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "TM search index rebuilt and live at alias %s\n", ix.Client().Alias())
	return nil
}

// repairSyncWait bounds how long --repair waits for its changes to reach the
// index.
const repairSyncWait = 10 * time.Minute

// errIndexDiffers: the check found differences (the exit status says so).
var errIndexDiffers = errors.New("the TM search index differs from the database")

// runTMIndexCheck compares the index with the database, TM by TM; with
// --repair it queues the differences, drains them and checks again.
func runTMIndexCheck(ctx context.Context, cfg config.Config, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("tm-index-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repair := fs.Bool("repair", false, "queue the differences and sync them")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n\n%s", err, commandsUsage)
	}
	ix, closeFn, err := openTMIndex(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	rep, err := ix.Check(ctx)
	if err != nil {
		return err
	}
	printCheck(stdout, rep)
	if rep.OK() {
		return nil
	}
	if !*repair {
		return errIndexDiffers
	}
	res, err := ix.Repair(ctx, rep)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "repair queued %d entries, %d deletes, %d parked rows; syncing…\n", res.Upserts, res.Deletes, res.Unparked)
	syncCtx, cancel := context.WithTimeout(ctx, repairSyncWait)
	defer cancel()
	if err := ix.DrainAll(syncCtx); err != nil {
		return err
	}
	if rep, err = ix.Check(ctx); err != nil {
		return err
	}
	printCheck(stdout, rep)
	if !rep.OK() {
		return errIndexDiffers
	}
	return nil
}

func printCheck(w io.Writer, rep tmsearch.CheckReport) {
	fmt.Fprintf(w, "index %s: %d TMs, %d mismatched, %d changes queued, %d parked\n",
		rep.Index, rep.TMs, len(rep.Mismatches), rep.Pending, rep.Parked)
	if rep.Unsettled {
		fmt.Fprintln(w, "  the index is being rebuilt, or an older version filled it: run the check again once the rebuild has swapped in")
	}
	if rep.Newer {
		fmt.Fprintln(w, "  a newer version owns this index: run the check from that version, or, if it was rolled back, run `server tm-reindex` from this one")
	}
	for _, m := range rep.Mismatches {
		fmt.Fprintf(w, "  TM %d: %d entries in the database, %d in the index, %d of the sample missing, %d written by an older version\n",
			m.TMID, m.Postgres, m.Index, m.MissingSample, m.Outdated)
	}
}
