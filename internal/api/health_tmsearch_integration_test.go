package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tmsearch"
)

type healthBody struct {
	Status        string `json:"status"`
	Elasticsearch *struct {
		Reachable     bool    `json:"reachable"`
		Ready         bool    `json:"ready"`
		OutboxPending int64   `json:"outbox_pending"`
		OutboxOldest  float64 `json:"outbox_oldest_seconds"`
	} `json:"elasticsearch"`
}

func getHealth(t *testing.T, h http.Handler) (int, healthBody) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health/complete", nil))
	var body healthBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return w.Code, body
}

// The deep health check reports the TM index: healthy with the outbox numbers
// however far behind it is, 503 once Elasticsearch cannot be reached.
// Monitoring, the self-host healthcheck and the test stacks read it.
func TestIntegrationHealthComplete_ReportsTheTMIndex(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	s := apptest.SetupTMSearch(t, pool)
	tenant := testutil.SeedTenant(t, q, "acme")
	tm := testutil.SeedTM(t, q, tenant.ID, "Main")
	if _, err := q.InsertTM(t.Context(), db.InsertTMParams{
		TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Queued entry", TargetText: "Eintrag", CreatedBy: "test",
	}); err != nil {
		t.Fatal(err)
	}

	router := apptest.NewTestRouterWith(pool, s.Wire)
	code, body := getHealth(t, router)
	if code != http.StatusOK || body.Status != "healthy" {
		t.Fatalf("a fresh queue: %d %q, want 200 healthy", code, body.Status)
	}
	if es := body.Elasticsearch; es == nil || !es.Reachable || !es.Ready || es.OutboxPending != 1 {
		t.Fatalf("elasticsearch block %+v, want reachable, ready, one change queued", es)
	}

	// A lag is reported, never a failure: minutes of it during a large
	// import are normal, and the alert rules judge it.
	if _, err := pool.Exec(t.Context(), "UPDATE tm_index_outbox SET created_at = now() - interval '10 minutes'"); err != nil {
		t.Fatal(err)
	}
	code, body = getHealth(t, router)
	if code != http.StatusOK || body.Elasticsearch == nil || body.Elasticsearch.OutboxOldest < 600 {
		t.Fatalf("a 10-minute-old queued change: %d %+v, want 200 with the age reported", code, body.Elasticsearch)
	}

	s.Sync(t)
	if _, body := getHealth(t, router); body.Elasticsearch.OutboxPending != 0 {
		t.Fatalf("after the drain outbox_pending = %d, want 0", body.Elasticsearch.OutboxPending)
	}

	down, err := tmsearch.New(tmsearch.Config{URL: "http://127.0.0.1:1", Alias: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	router = apptest.NewTestRouterWith(pool, func(d *api.Deps) {
		d.TMIndex = tmsearch.NewIndexer(pool, down, nil)
	})
	code, body = getHealth(t, router)
	if code != http.StatusServiceUnavailable || body.Status != "unhealthy" {
		t.Fatalf("Elasticsearch down: %d %q, want 503 unhealthy", code, body.Status)
	}
	if es := body.Elasticsearch; es == nil || es.Reachable {
		t.Fatalf("elasticsearch block %+v, want reachable=false", es)
	}
}
