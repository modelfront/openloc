package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/elastic/go-elasticsearch/v9/esapi"

	"openloc/internal/strdist"
)

// CandidateCount is how many candidates a lookup asks the index for. The
// index ranks by BM25 over trigrams, not by similarity, so it fetches more
// than the caller keeps; the Postgres rows are then filtered and ordered by
// trigram similarity. The parity test pins that this many covers every
// candidate pg_trgm finds.
const CandidateCount = 100

// msearchChunk caps the sub-searches of one _msearch request.
const msearchChunk = 100

// maxQueryGrams caps the trigram clauses of one search. With the filter
// clauses (four terms and visibleFilter's few) it stays under 1024,
// the engine's clause limit on its smallest heaps. Only a text far over the
// rescoring cap has more trigrams.
const maxQueryGrams = 1000

// msearchRetries is how often a search is sent again when one of its
// sub-searches was turned away for overload or a shard error.
const msearchRetries = 2

// Lookup is one fuzzy search: query in one TM of one tenant, for a language
// pair matched on base codes. ProjectID is the project looking: its own
// pending entries are candidates too; 0 finds confirmed entries only.
// Reversed searches a TM used in the reverse pair: the query is matched
// against the entries' target text, and the pair is the project's, so the
// entries' languages are TargetLang → SourceLang.
type Lookup struct {
	TenantID   int64
	TMID       int64
	SourceLang string
	TargetLang string
	Query      string
	ProjectID  int64
	Reversed   bool
}

// Hit is a candidate entry id, best first.
type Hit struct {
	EntryID int64
	Score   float64
}

// Find runs every lookup and returns each one's hits, in order. Any failure,
// including an index that is still being built, is an UnavailableError: a
// lookup never reads as "no matches" when it did not run.
func (c *Client) Find(ctx context.Context, lookups []Lookup) ([][]Hit, error) {
	out := make([][]Hit, 0, len(lookups))
	for start := 0; start < len(lookups); start += msearchChunk {
		chunk := lookups[start:min(start+msearchChunk, len(lookups))]
		hits, err := c.msearchRetrying(ctx, chunk)
		if err != nil {
			return nil, Unavailable(err)
		}
		out = append(out, hits...)
	}
	return out, nil
}

// subSearchError is a failed sub-search of an _msearch whose request itself
// succeeded, so the transport, which retries a failed request, did not.
type subSearchError struct{ ResponseError }

func (e *subSearchError) Unwrap() error { return &e.ResponseError }

// msearchRetrying sends the search again, after a short pause, while a
// sub-search comes back overloaded or unavailable for a moment (the statuses
// the transport retries for a whole request).
func (c *Client) msearchRetrying(ctx context.Context, lookups []Lookup) ([][]Hit, error) {
	for attempt := 0; ; attempt++ {
		hits, err := c.msearch(ctx, lookups)
		var se *subSearchError
		if err == nil || attempt == msearchRetries || !errors.As(err, &se) || !slices.Contains(retryStatuses, se.Status) {
			return hits, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
		}
	}
}

func (c *Client) msearch(ctx context.Context, lookups []Lookup) ([][]Hit, error) {
	lines := make([]any, 0, 2*len(lookups))
	for _, l := range lookups {
		lines = append(lines,
			map[string]any{"index": c.alias, "routing": strconv.FormatInt(l.TMID, 10)},
			searchBody(l))
	}
	body, err := ndjson(lines)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Responses []struct {
			Status int `json:"status"`
			Error  *struct {
				Type string `json:"type"`
			} `json:"error"`
			Hits struct {
				Hits []struct {
					ID    string  `json:"_id"`
					Score float64 `json:"_score"`
				} `json:"hits"`
			} `json:"hits"`
		} `json:"responses"`
	}
	if err := c.do(ctx, searchTimeout, esapi.MsearchRequest{Body: body}, &resp); err != nil {
		return nil, err
	}
	if len(resp.Responses) != len(lookups) {
		return nil, fmt.Errorf("elasticsearch: msearch answered %d of %d searches", len(resp.Responses), len(lookups))
	}
	out := make([][]Hit, len(lookups))
	for i, r := range resp.Responses {
		if r.Error != nil {
			if r.Status == http.StatusNotFound {
				return nil, errNotReady
			}
			return nil, &subSearchError{ResponseError{Status: r.Status, Type: r.Error.Type}}
		}
		hits := make([]Hit, 0, len(r.Hits.Hits))
		for _, h := range r.Hits.Hits {
			id, err := strconv.ParseInt(h.ID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("elasticsearch: document id %q is not an entry id", h.ID)
			}
			hits = append(hits, Hit{EntryID: id, Score: h.Score})
		}
		out[i] = hits
	}
	return out, nil
}

// searchBody is one lookup's query. The filters carry the tenant and the TM
// on every search, so a document of another tenant can never match, and keep
// a pending entry to the project that wrote it, so another project's pending
// entries never take a candidate slot.
//
// The query is the query text's own trigrams, computed here exactly as
// pg_trgm does (strdist.Trigrams), one term clause each: the index's n-gram
// filter puts every gram of a word at one position, which a match query would
// read as synonyms of one clause. At least ceil(30%) of the clauses must
// match: a similarity of at least 0.3 (shared / union) needs at least 30% of
// the query's distinct trigrams shared, so this keeps every candidate pg_trgm
// would find and cuts the noise BM25 alone would rank in. A query over
// maxQueryGrams trigrams keeps an even spread of them and needs one match.
func searchBody(l Lookup) map[string]any {
	grams := strdist.Trigrams(l.Query)
	need := (3*len(grams) + 9) / 10 // ceil(0.3 n) in integers
	if len(grams) > maxQueryGrams {
		grams, need = spread(grams, maxQueryGrams), 1
	}
	field, srcBase, tgtBase := "source_text", baseCode(l.SourceLang), baseCode(l.TargetLang)
	if l.Reversed {
		field, srcBase, tgtBase = "target_text", tgtBase, srcBase
	}
	should := make([]any, len(grams))
	for i, g := range grams {
		should[i] = map[string]any{"term": map[string]any{field: g}}
	}
	return map[string]any{
		"size":             CandidateCount,
		"_source":          false,
		"track_total_hits": false,
		"query": map[string]any{"bool": map[string]any{
			"filter": []any{
				map[string]any{"term": map[string]any{"tenant_id": l.TenantID}},
				map[string]any{"term": map[string]any{"tm_id": l.TMID}},
				map[string]any{"term": map[string]any{"src_base": srcBase}},
				map[string]any{"term": map[string]any{"tgt_base": tgtBase}},
				visibleFilter(l.ProjectID),
			},
			"should":               should,
			"minimum_should_match": max(need, 1),
		}},
	}
}

// visibleFilter keeps a pending entry to the project that wrote it. A
// document with no status passes too: one written by an older binary, into an
// index built before the field existed, which serves until its rebuild swaps
// in. FindCandidates re-checks the rows it reads back, so such a document
// never becomes another project's candidate.
func visibleFilter(projectID int64) map[string]any {
	return map[string]any{"bool": map[string]any{
		"should": []any{
			map[string]any{"term": map[string]any{"status": "confirmed"}},
			map[string]any{"term": map[string]any{"project_id": projectID}},
			map[string]any{"bool": map[string]any{"must_not": map[string]any{"exists": map[string]any{"field": "status"}}}},
		},
		"minimum_should_match": 1,
	}}
}

// spread keeps n of the items, evenly spaced.
func spread(items []string, n int) []string {
	out := make([]string, n)
	for i := range n {
		out[i] = items[i*len(items)/n]
	}
	return out
}
