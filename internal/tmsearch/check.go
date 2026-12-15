package tmsearch

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/elastic/go-elasticsearch/v9/esapi"

	db "openloc/internal/database/sqlcgen"
)

// checkSample is how many entries of each TM the check looks up by id.
const checkSample = 1000

// TMMismatch is one TM whose index differs from Postgres.
type TMMismatch struct {
	TMID int64
	// Entries in Postgres and documents in the index.
	Postgres, Index int64
	// MissingSample: sampled entries the index does not hold.
	MissingSample int
	// Outdated: documents an older binary wrote, without this schema's
	// fields (a change made while older pods still ran a rolling deploy).
	Outdated int64
}

// CheckReport is what `server tm-index-check` prints.
type CheckReport struct {
	Index string
	// Unsettled: this binary's rebuild is running, or the live index was not
	// filled by this binary (an older one's backfill swapped it in), so its
	// documents may still be an older binary's and the check cannot judge
	// them yet. Run it again once the rebuild has swapped in.
	Unsettled bool
	// Newer: a newer binary's mapping owns the live index or its rebuild;
	// this binary leaves it alone and does not count outdated documents.
	Newer      bool
	TMs        int
	Mismatches []TMMismatch
	Pending    int64
	Parked     int64
}

// OK reports a settled, consistent index with nothing parked.
func (r CheckReport) OK() bool { return !r.Unsettled && len(r.Mismatches) == 0 && r.Parked == 0 }

// Check compares the live index with Postgres, TM by TM: document counts
// against entry counts, and a sample of each TM's entries looked up by id.
// Run it with the outbox drained; queued changes show as mismatches.
func (ix *Indexer) Check(ctx context.Context) (CheckReport, error) {
	var rep CheckReport
	st, err := ix.es.state(ctx)
	if err != nil {
		return rep, err
	}
	if st.live == "" {
		return rep, errNotReady
	}
	rep.Index = st.live
	if err := ix.es.Refresh(ctx); err != nil {
		return rep, err
	}
	pg, err := ix.q.CountTMEntriesPerTM(ctx)
	if err != nil {
		return rep, fmt.Errorf("count entries: %w", err)
	}
	counts, err := ix.es.countsByTM(ctx, st.live, nil)
	if err != nil {
		return rep, err
	}
	// Only a settled index of this binary's mapping can tell its documents
	// apart: an unsettled one is being rebuilt, and counting there would send
	// a repair after documents the rebuild replaces anyway; a newer one is not
	// this binary's to judge.
	rep.Newer = st.liveMeta.newer() || (st.building != "" && st.buildingMeta.newer())
	rep.Unsettled = !rep.Newer && (st.building != "" || !st.liveMeta.current())
	var outdated map[int64]int64
	if !rep.Unsettled && !rep.Newer {
		older := map[string]any{"bool": map[string]any{"must_not": map[string]any{"range": map[string]any{"doc_schema": map[string]any{"gte": schemaVersion}}}}}
		if outdated, err = ix.es.countsByTM(ctx, st.live, older); err != nil {
			return rep, err
		}
	}
	seen := map[int64]bool{}
	for _, row := range pg {
		seen[row.TmID] = true
		m := TMMismatch{TMID: row.TmID, Postgres: row.Entries, Index: counts[row.TmID]}
		sample, err := ix.q.SampleTMEntryIDs(ctx, db.SampleTMEntryIDsParams{TmID: row.TmID, SampleSize: checkSample})
		if err != nil {
			return rep, fmt.Errorf("sample TM %d: %w", row.TmID, err)
		}
		missing, err := ix.es.missingIDs(ctx, st.live, row.TmID, sample)
		if err != nil {
			return rep, err
		}
		m.MissingSample = len(missing)
		m.Outdated = outdated[row.TmID]
		if m.Postgres != m.Index || m.MissingSample > 0 || m.Outdated > 0 {
			rep.Mismatches = append(rep.Mismatches, m)
		}
	}
	for tmID, n := range counts {
		if !seen[tmID] {
			rep.Mismatches = append(rep.Mismatches, TMMismatch{TMID: tmID, Index: n})
		}
	}
	slices.SortFunc(rep.Mismatches, func(a, b TMMismatch) int { return cmp.Compare(a.TMID, b.TMID) })
	rep.TMs = len(pg)
	stats, err := ix.q.TMIndexOutboxStats(ctx, maxAttempts)
	if err != nil {
		return rep, fmt.Errorf("read the outbox: %w", err)
	}
	rep.Pending, rep.Parked = stats.Pending, stats.Parked
	return rep, nil
}

// countsByTM counts the index's documents per TM, every TM, page by page;
// query (nil: every document) narrows the documents counted.
func (c *Client) countsByTM(ctx context.Context, index string, query map[string]any) (map[int64]int64, error) {
	out := map[int64]int64{}
	var after map[string]any
	for {
		comp := map[string]any{
			"size":    1000,
			"sources": []any{map[string]any{"tm": map[string]any{"terms": map[string]any{"field": "tm_id"}}}},
		}
		if after != nil {
			comp["after"] = after
		}
		search := map[string]any{
			"size": 0, "track_total_hits": false,
			"aggs": map[string]any{"tms": map[string]any{"composite": comp}},
		}
		if query != nil {
			search["query"] = query
		}
		body, err := json.Marshal(search)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Aggregations struct {
				TMs struct {
					AfterKey map[string]any `json:"after_key"`
					Buckets  []struct {
						Key struct {
							TM int64 `json:"tm"`
						} `json:"key"`
						DocCount int64 `json:"doc_count"`
					} `json:"buckets"`
				} `json:"tms"`
			} `json:"aggregations"`
		}
		req := esapi.SearchRequest{Index: []string{index}, Body: bytes.NewReader(body)}
		if err := c.do(ctx, adminTimeout, req, &resp); err != nil {
			return nil, err
		}
		for _, b := range resp.Aggregations.TMs.Buckets {
			out[b.Key.TM] = b.DocCount
		}
		if len(resp.Aggregations.TMs.Buckets) == 0 || resp.Aggregations.TMs.AfterKey == nil {
			return out, nil
		}
		after = resp.Aggregations.TMs.AfterKey
	}
}

// missingIDs returns the ids of TM tmID the index does not hold.
func (c *Client) missingIDs(ctx context.Context, index string, tmID int64, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	docs := make([]map[string]any, len(ids))
	for i, id := range ids {
		docs[i] = map[string]any{"_id": strconv.FormatInt(id, 10), "routing": strconv.FormatInt(tmID, 10)}
	}
	body, err := json.Marshal(map[string]any{"docs": docs})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Docs []struct {
			ID    string `json:"_id"`
			Found bool   `json:"found"`
		} `json:"docs"`
	}
	req := esapi.MgetRequest{Index: index, Body: bytes.NewReader(body), Source: []string{"false"}}
	if err := c.do(ctx, adminTimeout, req, &resp); err != nil {
		return nil, err
	}
	var missing []int64
	for _, d := range resp.Docs {
		if !d.Found {
			id, err := strconv.ParseInt(d.ID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("elasticsearch: document id %q is not an entry id", d.ID)
			}
			missing = append(missing, id)
		}
	}
	return missing, nil
}
