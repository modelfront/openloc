package tmsearch_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"openloc/internal/tmsearch"
)

// fakeES answers the few Elasticsearch calls the indexer makes, with the
// statuses a test sets, so the paths a real cluster rarely takes (a rejected
// document, an overloaded bulk, a sub-search turned away) run on demand.
type fakeES struct {
	mu    sync.Mutex
	alias string
	dbID  string
	// itemStatus is every bulk item's status (default 200).
	itemStatus int
	// bulkStatuses, when set, is the items' status per bulk call in turn;
	// the last one repeats.
	bulkStatuses []int
	// itemStatusSeq, when set, is each item's status within a bulk, by
	// position.
	itemStatusSeq []int
	// bulkRequestStatuses answers whole bulk requests in turn (0: answer the
	// items); the last one repeats.
	bulkRequestStatuses []int
	// msearchStatus, when set, answers whole _msearch requests.
	msearchStatus int
	// refreshArrived and refreshRelease, when set, hold each _refresh: it
	// signals its arrival on the first and answers once the second gives.
	refreshArrived, refreshRelease chan struct{}
	// msearch answers each _msearch call in turn; the last one repeats.
	msearch []string
	// racyState adds an index being built (alias and _meta) to the index
	// read.
	racyState bool
	// liveSchema, when set, is the live index's mapping version (default:
	// this binary's).
	liveSchema int
	// mappingStatuses answers PUT _mapping calls in turn (0: accept); the
	// last one repeats.
	mappingStatuses []int

	bulkItems, bulkCalls, msearchCalls int
	bulkRequests                       int
	msearchBodies                      []string
	deletes                            []string
	aliasUpdates, refreshes            int
	mappingCalls, creates              int
}

func newFakeES(t *testing.T, alias, dbID string) (*fakeES, string) {
	t.Helper()
	f := &fakeES{alias: alias, dbID: dbID, itemStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeES) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/_refresh") {
		f.mu.Lock()
		arrived, release := f.refreshArrived, f.refreshRelease
		f.mu.Unlock()
		if arrived != nil {
			arrived <- struct{}{}
			<-release
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	live, building := f.alias+"-v1", f.alias+"-v2"
	path := r.URL.Path
	liveSchema := tmsearch.SchemaVersionForTest
	if f.liveSchema != 0 {
		liveSchema = f.liveSchema
	}
	switch {
	case r.Method == http.MethodGet && path == "/_cluster/health":
		fmt.Fprint(w, `{"status":"green"}`)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/"+f.alias+"-v"):
		if f.racyState {
			fmt.Fprintf(w, `{%q:{"aliases":{%q:{}},"mappings":{"_meta":{"db_id":%q,"schema":%d,"filled":%d}},"settings":{"index":{"uuid":"u1"}}},`+
				`%q:{"aliases":{%q:{}},"mappings":{"_meta":{"db_id":%q,"schema":%d}},"settings":{"index":{"uuid":"u2"}}}}`,
				live, f.alias, f.dbID, liveSchema, liveSchema, building, f.alias+"-building", f.dbID, tmsearch.SchemaVersionForTest)
			return
		}
		fmt.Fprintf(w, `{%q:{"aliases":{%q:{}},"mappings":{"_meta":{"db_id":%q,"schema":%d,"filled":%d}},"settings":{"index":{"uuid":"u1"}}}}`,
			live, f.alias, f.dbID, liveSchema, liveSchema)
	case r.Method == http.MethodPut && strings.HasSuffix(path, "/_mapping"):
		status := 0
		if n := len(f.mappingStatuses); n > 0 {
			status = f.mappingStatuses[min(f.mappingCalls, n-1)]
		}
		f.mappingCalls++
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"error":{"type":"fake_mapping_error"},"status":`+fmt.Sprint(status)+`}`)
			return
		}
		fmt.Fprint(w, `{"acknowledged":true}`)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "/"+f.alias+"-v"):
		f.creates++
		fmt.Fprint(w, `{"acknowledged":true}`)
	case r.Method == http.MethodDelete:
		f.deletes = append(f.deletes, path)
		fmt.Fprint(w, `{"acknowledged":true}`)
	case path == "/_aliases":
		f.aliasUpdates++
		fmt.Fprint(w, `{"acknowledged":true}`)
	case strings.HasSuffix(path, "/_refresh"):
		f.refreshes++
		fmt.Fprint(w, `{}`)
	case strings.HasSuffix(path, "/_bulk"):
		if n := len(f.bulkRequestStatuses); n > 0 {
			status := f.bulkRequestStatuses[min(f.bulkRequests, n-1)]
			f.bulkRequests++
			if status != 0 {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":{"type":"fake_overload"},"status":`+fmt.Sprint(status)+`}`)
				return
			}
		}
		f.answerBulk(w, body)
	case strings.HasSuffix(path, "/_msearch"):
		f.msearchBodies = append(f.msearchBodies, string(body))
		if f.msearchStatus != 0 {
			f.msearchCalls++
			w.WriteHeader(f.msearchStatus)
			fmt.Fprint(w, `{"error":{"type":"fake_overload"},"status":`+fmt.Sprint(f.msearchStatus)+`}`)
			return
		}
		i := min(f.msearchCalls, len(f.msearch)-1)
		f.msearchCalls++
		fmt.Fprint(w, f.msearch[i])
	default:
		http.Error(w, `{"error":{"type":"unexpected_call"}}`, http.StatusBadRequest)
	}
}

// answerBulk gives every action line of the bulk body the call's status.
func (f *fakeES) answerBulk(w http.ResponseWriter, body []byte) {
	status := f.itemStatus
	if len(f.bulkStatuses) > 0 {
		status = f.bulkStatuses[min(f.bulkCalls, len(f.bulkStatuses)-1)]
	}
	f.bulkCalls++
	var items []string
	k := 0
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		var action map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &action) != nil {
			continue
		}
		for op := range action {
			if op != "index" && op != "delete" {
				continue
			}
			st := status
			if len(f.itemStatusSeq) > 0 {
				st = f.itemStatusSeq[k%len(f.itemStatusSeq)]
			}
			k++
			item := fmt.Sprintf(`{%q:{"status":%d}}`, op, st)
			if st >= 300 {
				item = fmt.Sprintf(`{%q:{"status":%d,"error":{"type":"fake_error"}}}`, op, st)
			}
			items = append(items, item)
			f.bulkItems++
		}
	}
	fmt.Fprintf(w, `{"errors":%t,"items":[%s]}`, status >= 300 || len(f.itemStatusSeq) > 0, strings.Join(items, ","))
}

func (f *fakeES) counts() (bulkItems, msearchCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bulkItems, f.msearchCalls
}

func (f *fakeES) calls() (bulkCalls, aliasUpdates int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bulkCalls, f.aliasUpdates
}
