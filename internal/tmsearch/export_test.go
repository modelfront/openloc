package tmsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/elastic/go-elasticsearch/v9/esapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Test hooks for the external tests (package tmsearch_test, which may import
// testutil: testutil imports the API, which imports this package).

func (c *Client) LiveIndexForTest(ctx context.Context) (string, error) {
	st, err := c.state(ctx)
	return st.live, err
}

func (c *Client) PhysicalIndicesForTest(ctx context.Context) ([]string, error) {
	st, err := c.state(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for name := range st.all {
		out = append(out, name)
	}
	return out, nil
}

// DeleteDocForTest removes a document behind the outbox's back.
func (c *Client) DeleteDocForTest(ctx context.Context, index string, id, tmID int64) error {
	_, err := c.bulk(ctx, []string{index}, []writeOp{deleteOp(id, tmID)}, bulkLatest)
	return err
}

func (c *Client) CountsByTMForTest(ctx context.Context, index string) (map[int64]int64, error) {
	return c.countsByTM(ctx, index, nil)
}

func (ix *Indexer) WaitIndexedWithin(ctx context.Context, tmIDs []int64, limit time.Duration) error {
	return ix.waitIndexed(ctx, tmIDs, limit)
}

func (ix *Indexer) ReadyForTest(ctx context.Context) (bool, error) { return ix.ready(ctx) }

// SetCloseBackfillConn replaces how the backfill closes its connection until
// the test ends.
func SetCloseBackfillConn(t interface{ Cleanup(func()) }, fn func(*pgx.Conn) error) {
	prev := closeBackfillConn
	closeBackfillConn = fn
	t.Cleanup(func() { closeBackfillConn = prev })
}

// SetAfterBackfillBatch runs fn after each recorded backfill batch until the
// test ends; an error stops the backfill there, as a crash would.
func SetAfterBackfillBatch(t interface{ Cleanup(func()) }, fn func() error) {
	afterBackfillBatch = fn
	t.Cleanup(func() { afterBackfillBatch = nil })
}

// SetBuildClockAhead lets d pass for the pauses and the notices of a build
// that keeps failing.
func SetBuildClockAhead(t interface{ Cleanup(func()) }, d time.Duration) {
	buildClock = func() time.Time { return time.Now().Add(d) }
	t.Cleanup(func() { buildClock = time.Now })
}

// SetBackfillBatchForTest makes each backfill bulk carry n entries.
func SetBackfillBatchForTest(t interface{ Cleanup(func()) }, n int32) {
	old := backfillBatch
	backfillBatch = n
	t.Cleanup(func() { backfillBatch = old })
}

// CreateBuildingForTest creates the next physical index under the building
// alias, as Ensure and tm-reindex do.
func (ix *Indexer) CreateBuildingForTest(ctx context.Context) (string, error) {
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return "", err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		return "", err
	}
	name := st.nextIndexName(ix.es.physicalPrefix())
	return name, ix.es.createBuilding(ctx, name, indexMeta{DBID: dbID, Schema: schemaVersion})
}

// LockTMForTest takes a TM's drain lock in tx, as a running drain holds it.
func LockTMForTest(ctx context.Context, tx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, tmID int64) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, ($2::bigint % 2147483647)::int)", lockClass, tmID)
	return err
}

func (c *Client) RefreshSharedForTest(ctx context.Context) error { return c.refreshShared(ctx) }

// SetBusyPauseForTest makes every overload pause last d.
func SetBusyPauseForTest(t interface{ Cleanup(func()) }, d time.Duration) {
	oldMin, oldMax := busyPause, maxBusyPause
	busyPause, maxBusyPause = d, d
	t.Cleanup(func() { busyPause, maxBusyPause = oldMin, oldMax })
}

// RefreshPendingForTest reports whether a shared refresh waits to be sent.
func (c *Client) RefreshPendingForTest() bool {
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	return c.shared.pending != nil
}

// DrainAll's steps, as SetDrainAllStep reports them.
const (
	DrainAllStepDrain = stepDrain
	DrainAllStepPause = stepPause
)

// SetDrainAllStep runs fn at each step of DrainAll.
func SetDrainAllStep(t interface{ Cleanup(func()) }, fn func(step string)) {
	drainAllStep = fn
	t.Cleanup(func() { drainAllStep = nil })
}

// SetAfterDrainAllTry runs fn after each drain DrainAll tries.
func SetAfterDrainAllTry(t interface{ Cleanup(func()) }, fn func()) {
	SetDrainAllStep(t, func(step string) {
		if step == stepDrained {
			fn()
		}
	})
}

// SchemaVersionForTest is the mapping version an up-to-date index carries.
const SchemaVersionForTest = schemaVersion

const BackfillLockKeyForTest = backfillLockKey

// CreatePreviousSchemaLiveForTest creates the live index as the binary one
// schema older did: without the status and project_id fields, and its
// documents (one per entry) without them too.
func (ix *Indexer) CreatePreviousSchemaLiveForTest(ctx context.Context, docs ...PreviousSchemaDoc) (string, error) {
	return ix.createIndexForTest(ctx, ix.es.alias, schemaVersion-1, docs)
}

// CreateBuildingWithSchemaForTest creates an index being built with the given
// mapping version: an older one is a backfill a deploy cut off, a newer one a
// newer binary's rebuild.
func (ix *Indexer) CreateBuildingWithSchemaForTest(ctx context.Context, schema int) (string, error) {
	return ix.createIndexForTest(ctx, ix.es.buildingAlias(), schema, nil)
}

// CreateLiveWithSchemaForTest creates the live index with the given mapping
// version and no Filled mark, as an older binary's backfill swaps one in.
func (ix *Indexer) CreateLiveWithSchemaForTest(ctx context.Context, schema int) (string, error) {
	return ix.createIndexForTest(ctx, ix.es.alias, schema, nil)
}

// createIndexForTest creates an index under alias with the given mapping
// version; one older than this binary's lacks the status and project_id
// fields.
func (ix *Indexer) createIndexForTest(ctx context.Context, alias string, schema int, docs []PreviousSchemaDoc) (string, error) {
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return "", err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		return "", err
	}
	name := st.nextIndexName(ix.es.physicalPrefix())
	body := indexBody(indexMeta{DBID: dbID, Schema: schema}, alias)
	if schema < schemaVersion {
		props := body["mappings"].(map[string]any)["properties"].(map[string]any)
		for _, f := range olderSchemaFields {
			delete(props, f)
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	if err := ix.es.do(ctx, adminTimeout, esapi.IndicesCreateRequest{Index: name, Body: bytes.NewReader(raw)}, nil); err != nil {
		return "", err
	}
	for _, d := range docs {
		raw, err := json.Marshal(olderDocSource(d))
		if err != nil {
			return "", err
		}
		req := esapi.IndexRequest{Index: name, DocumentID: strconv.FormatInt(d.ID, 10), Routing: []string{strconv.FormatInt(d.TMID, 10)}, Body: bytes.NewReader(raw), Refresh: "true"}
		if err := ix.es.do(ctx, adminTimeout, req, nil); err != nil {
			return "", err
		}
	}
	return name, nil
}

// olderSchemaFields are the fields an older binary's index and documents
// lack.
var olderSchemaFields = []string{"status", "project_id", "target_text", "doc_schema"}

// olderDocSource is d as an older binary writes it.
func olderDocSource(d PreviousSchemaDoc) map[string]any {
	src := doc{ID: d.ID, TMID: d.TMID, TenantID: d.TenantID, SourceLang: d.SourceLang, TargetLang: d.TargetLang, SourceText: d.SourceText}.source()
	for _, f := range olderSchemaFields {
		delete(src, f)
	}
	return src
}

// IndexOlderDocForTest writes d into the live index as a pod of the older
// version does during a rolling deploy: without the newer fields.
func (ix *Indexer) IndexOlderDocForTest(ctx context.Context, d PreviousSchemaDoc) error {
	return ix.indexSourceForTest(ctx, d, olderDocSource(d))
}

// IndexNewerDocForTest writes d into the live index as a pod of a newer
// version does: every field, stamped with a newer doc_schema.
func (ix *Indexer) IndexNewerDocForTest(ctx context.Context, d PreviousSchemaDoc) error {
	src := doc{ID: d.ID, TMID: d.TMID, TenantID: d.TenantID, SourceLang: d.SourceLang, TargetLang: d.TargetLang, SourceText: d.SourceText}.source()
	src["doc_schema"] = schemaVersion + 1
	return ix.indexSourceForTest(ctx, d, src)
}

func (ix *Indexer) indexSourceForTest(ctx context.Context, d PreviousSchemaDoc, src map[string]any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	req := esapi.IndexRequest{Index: ix.es.alias, DocumentID: strconv.FormatInt(d.ID, 10), Routing: []string{strconv.FormatInt(d.TMID, 10)}, Body: bytes.NewReader(raw), Refresh: "true"}
	return ix.es.do(ctx, adminTimeout, req, nil)
}

// PreviousSchemaDoc is one document of CreatePreviousSchemaLiveForTest.
type PreviousSchemaDoc struct {
	ID, TMID, TenantID     int64
	SourceLang, TargetLang string
	SourceText             string
}

// LiveSchemaForTest is the mapping version the live index carries, and the
// version of the binary whose backfill filled it (0: not marked).
func (c *Client) LiveSchemaForTest(ctx context.Context) (schema, filled int, err error) {
	st, err := c.state(ctx)
	return st.liveMeta.Schema, st.liveMeta.Filled, err
}

// BuildingIndexForTest is the index being built, if any.
func (c *Client) BuildingIndexForTest(ctx context.Context) (string, error) {
	st, err := c.state(ctx)
	return st.building, err
}

// SetBeforeSharedRefresh runs fn as each shared refresh is sent, before it
// reaches Elasticsearch.
func SetBeforeSharedRefresh(t interface{ Cleanup(func()) }, fn func()) {
	beforeSharedRefresh = fn
	t.Cleanup(func() { beforeSharedRefresh = nil })
}

// SetAfterCatchUpState runs fn after each read of a catch-up's queue.
func SetAfterCatchUpState(t interface{ Cleanup(func()) }, fn func()) {
	afterCatchUpState = fn
	t.Cleanup(func() { afterCatchUpState = nil })
}

// DrainTMsForTest writes one batch of the TMs' queued rows, as another
// drain would, without making it searchable.
func (ix *Indexer) DrainTMsForTest(ctx context.Context, tmIDs []int64) error {
	_, _, err := ix.drainBatch(ctx, batchScope{tmIDs: tmIDs, throughSeq: math.MaxInt64})
	return err
}

// SetAfterCatchUpBusy runs fn each time a catch-up finds another drain
// holding one of its TMs, after that try let its connection go.
func SetAfterCatchUpBusy(t interface{ Cleanup(func()) }, fn func()) {
	afterCatchUpBusy = fn
	t.Cleanup(func() { afterCatchUpBusy = nil })
}

// StopAutoRefreshForTest turns the live index's own refresh off, so only an
// explicit refresh makes a write searchable.
func (c *Client) StopAutoRefreshForTest(ctx context.Context) error {
	return c.do(ctx, adminTimeout, esapi.IndicesPutSettingsRequest{
		Index: []string{c.alias},
		Body:  bytes.NewReader([]byte(`{"index":{"refresh_interval":"-1"}}`)),
	}, nil)
}

// CatchUpWaitForTest is how long a lookup waits for a held TM at most.
var CatchUpWaitForTest = catchUpWait

// SetCatchUpWaitForTest makes a lookup wait for a held TM at most d.
func SetCatchUpWaitForTest(t interface{ Cleanup(func()) }, d time.Duration) {
	old := catchUpWait
	catchUpWait = d
	t.Cleanup(func() { catchUpWait = old })
}
