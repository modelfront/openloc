package tmsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/elastic/go-elasticsearch/v9/esapi"

	db "openloc/internal/database/sqlcgen"
)

// RepairResult counts what Repair queued.
type RepairResult struct {
	Upserts, Deletes, Unparked int64
}

// ErrUnsettled: Repair refuses a report of an unsettled index; the rebuild
// replaces its documents, so check again once it has swapped in.
var ErrUnsettled = errors.New("the TM search index is being rebuilt: run the check again once the rebuild has swapped in")

// ErrNewer: Repair refuses a report of an index a newer binary owns; this
// binary would write its documents in the older shape. After a rollback
// nothing runs that version any more: `server tm-reindex` from this one
// replaces the index (Rebuild names a newer index being built, to delete
// first).
var ErrNewer = errors.New("a newer version owns the TM search index: run the check from that version, or, if it was rolled back, run `server tm-reindex` from this one")

// Repair queues the differences a Check found: every entry of a mismatched TM
// is queued again, a document whose entry is gone is queued for deletion, and
// parked rows get one more round. The caller drains afterwards. A report of
// an unsettled index is refused with ErrUnsettled, one of a newer binary's
// index with ErrNewer, and nothing is queued.
func (ix *Indexer) Repair(ctx context.Context, rep CheckReport) (RepairResult, error) {
	var res RepairResult
	switch {
	case rep.Unsettled:
		return res, ErrUnsettled
	case rep.Newer:
		return res, ErrNewer
	}
	var reindex []int64
	for _, m := range rep.Mismatches {
		if m.Postgres > 0 {
			reindex = append(reindex, m.TMID)
		}
		// Equal counts can hide one entry missing and another extra.
		n, err := ix.queueGone(ctx, rep.Index, m.TMID)
		if err != nil {
			return res, err
		}
		res.Deletes += n
	}
	if len(reindex) > 0 {
		n, err := ix.q.EnqueueTMIndexUpsertsForTMs(ctx, reindex)
		if err != nil {
			return res, fmt.Errorf("queue the TMs' entries: %w", err)
		}
		res.Upserts = n
	}
	n, err := ix.q.UnparkTMIndexOutbox(ctx, maxAttempts)
	if err != nil {
		return res, fmt.Errorf("unpark rows: %w", err)
	}
	res.Unparked = n
	return res, nil
}

// queueGone queues a delete for every document of TM tmID whose entry is not
// in Postgres.
func (ix *Indexer) queueGone(ctx context.Context, index string, tmID int64) (int64, error) {
	inIndex, err := ix.es.idsOfTM(ctx, index, tmID)
	if err != nil {
		return 0, err
	}
	var after int64
	for {
		page, err := ix.q.ListTMEntryIDsPage(ctx, db.ListTMEntryIDsPageParams{TmID: tmID, AfterID: after, PageSize: 10000})
		if err != nil {
			return 0, fmt.Errorf("list TM %d entries: %w", tmID, err)
		}
		for _, id := range page {
			delete(inIndex, id)
		}
		if len(page) < 10000 {
			break
		}
		after = page[len(page)-1]
	}
	if len(inIndex) == 0 {
		return 0, nil
	}
	gone := make([]int64, 0, len(inIndex))
	for id := range inIndex {
		gone = append(gone, id)
	}
	n, err := ix.q.EnqueueTMIndexDeletes(ctx, db.EnqueueTMIndexDeletesParams{EntryIds: gone, TmID: tmID})
	if err != nil {
		return 0, fmt.Errorf("queue deletes of TM %d: %w", tmID, err)
	}
	return n, nil
}

// idsOfTM lists every document id of TM tmID, with a scroll.
func (c *Client) idsOfTM(ctx context.Context, index string, tmID int64) (map[int64]bool, error) {
	body, err := json.Marshal(map[string]any{
		"size": 5000, "_source": false, "sort": []string{"_doc"},
		"query": map[string]any{"term": map[string]any{"tm_id": tmID}},
	})
	if err != nil {
		return nil, err
	}
	type page struct {
		ScrollID string `json:"_scroll_id"`
		Hits     struct {
			Hits []struct {
				ID string `json:"_id"`
			} `json:"hits"`
		} `json:"hits"`
	}
	var p page
	req := esapi.SearchRequest{Index: []string{index}, Body: bytes.NewReader(body), Scroll: time.Minute, Routing: []string{strconv.FormatInt(tmID, 10)}}
	if err := c.do(ctx, adminTimeout, req, &p); err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for len(p.Hits.Hits) > 0 {
		for _, h := range p.Hits.Hits {
			id, err := strconv.ParseInt(h.ID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("elasticsearch: document id %q is not an entry id", h.ID)
			}
			out[id] = true
		}
		next := page{}
		if err := c.do(ctx, adminTimeout, esapi.ScrollRequest{ScrollID: p.ScrollID, Scroll: time.Minute}, &next); err != nil {
			return nil, err
		}
		p = next
	}
	if p.ScrollID != "" {
		if err := c.do(ctx, adminTimeout, esapi.ClearScrollRequest{ScrollID: []string{p.ScrollID}}, nil); err != nil && !IsNotFound(err) {
			return nil, err
		}
	}
	return out, nil
}

// DrainAll's steps, reported to drainAllStep: before a drain, after it, and
// before the pause between tries.
const (
	stepDrain   = "drain"
	stepDrained = "drained"
	stepPause   = "pause"
)

// drainAllStep, when set by a test, runs at each step of DrainAll.
var drainAllStep func(step string)

func reportDrainAllStep(step string) {
	if drainAllStep != nil {
		drainAllStep(step)
	}
}

// DrainAll drains until nothing is queued, parked rows aside, also while
// another replica's drain holds the runner (it waits for that one to finish)
// or the index is overloaded (it tries again after a pause). It gives up
// when ctx ends.
func (ix *Indexer) DrainAll(ctx context.Context) error {
	var lastBusy error
	gaveUp := func() error {
		if lastBusy != nil {
			return fmt.Errorf("changes still queued, the index turning writes away (%w): %w", lastBusy, ctx.Err())
		}
		return fmt.Errorf("changes still queued: %w", ctx.Err())
	}
	for {
		pause := readyPoll
		reportDrainAllStep(stepDrain)
		_, err := ix.Drain(ctx)
		reportDrainAllStep(stepDrained)
		switch {
		case errors.Is(err, errIndexBusy):
			pause, lastBusy = ix.es.retryPause(), err
		case err != nil && ctx.Err() != nil:
			return gaveUp()
		case err != nil:
			return err
		}
		pending, err := ix.q.HasTMIndexOutboxPending(ctx, db.HasTMIndexOutboxPendingParams{AfterSeq: 0, MaxAttempts: maxAttempts})
		switch {
		case err != nil && ctx.Err() != nil:
			return gaveUp()
		case err != nil || !pending:
			return err
		}
		reportDrainAllStep(stepPause)
		select {
		case <-ctx.Done():
			return gaveUp()
		case <-time.After(pause):
		}
	}
}
