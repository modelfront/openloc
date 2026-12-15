package llmlog_test

// GET /api/llm-calls is the org's own slice of the log: a call belongs to the
// org it was recorded for. These tests pin that another org's calls never
// appear, that another org's ids and call links are not found, and that only
// managers and up reach either route.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/llmdebug"
	"openloc/internal/testutil"
)

type callsResp struct {
	Data []struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		JobID  int64  `json:"job_id"`
		FileID int64  `json:"file_id"`
		User   string `json:"user"`
	} `json:"data"`
	Cursor  uint64 `json:"cursor"`
	HasMore bool   `json:"has_more"`
	Oldest  string `json:"oldest"`
}

func (r callsResp) users() []string {
	var out []string
	for _, c := range r.Data {
		out = append(out, c.User)
	}
	return out
}

type world struct {
	router              http.Handler
	userA, tenantA      int64
	userB, tenantB      int64
	fileA, fileB        db.File
	jobA, jobB          db.Job
	linguistA, managerA int64
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	w := &world{}
	w.userA, w.tenantA = testutil.RegisterUser(t, q, "llmcalls-a")
	w.userB, w.tenantB = testutil.RegisterUser(t, q, "llmcalls-b")
	w.linguistA = testutil.SeedUserWithRole(t, q, w.tenantA, "llmcalls-ling@test.com", "pw", "linguist").ID
	w.managerA = testutil.SeedUserWithRole(t, q, w.tenantA, "llmcalls-pm@test.com", "pw", "project_manager").ID

	projA := testutil.SeedProject(t, q, w.tenantA, "A", "en", []string{"de"})
	projB := testutil.SeedProject(t, q, w.tenantB, "B", "en", []string{"de"})
	w.fileA = testutil.SeedFile(t, q, projA.ID, "a.txt", db.FileFormatTxt)
	w.fileB = testutil.SeedFile(t, q, projB.ID, "b.txt", db.FileFormatTxt)
	w.jobA = testutil.SeedJob(t, q, w.fileA.ID, "de")
	w.jobB = testutil.SeedJob(t, q, w.fileB.ID, "de")

	ring := llmdebug.NewRing(50)
	ctx := context.Background()
	t0 := time.Now().Add(-time.Minute)
	for i, e := range []llmdebug.Entry{
		{TenantID: w.tenantA, Kind: llmdebug.KindMT, JobID: w.jobA.ID, FileID: w.fileA.ID, User: "a-mt"},
		{TenantID: w.tenantA, Kind: llmdebug.KindQE, JobID: w.jobA.ID, FileID: w.fileA.ID, User: "a-qe"},
		{TenantID: w.tenantA, Kind: llmdebug.KindAPE, JobID: w.jobA.ID, FileID: w.fileA.ID, User: "a-ape"},
		{TenantID: w.tenantB, Kind: llmdebug.KindMT, JobID: w.jobB.ID, FileID: w.fileB.ID, User: "b-mt"},
		{TenantID: w.tenantB, Kind: llmdebug.KindQE, JobID: w.jobB.ID, FileID: w.fileB.ID, User: "b-qe"},
		{TenantID: w.tenantB, Kind: llmdebug.KindExtension, User: "b-engine-test"},
		{Kind: llmdebug.KindExtension, User: "no-org"},
	} {
		e.Time = t0.Add(time.Duration(i) * time.Second)
		ring.Record(ctx, e)
	}

	w.router = api.NewRouter(api.Deps{
		Queries:      db.New(pool),
		DB:           pool,
		JWTSecret:    testutil.TestJWTSecret,
		BaseURL:      "http://localhost:5173",
		LLMDebugRing: ring,
	})
	return w
}

func (w *world) get(t *testing.T, userID, tenantID int64, query string) (int, callsResp) {
	t.Helper()
	return w.getAs(t, userID, tenantID, "owner", query)
}

func (w *world) getAs(t *testing.T, userID, tenantID int64, role, query string) (int, callsResp) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, w.router, http.MethodGet, "/api/llm-calls"+query, nil, userID, tenantID, role)
	var out callsResp
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v — body %s", err, rec.Body)
		}
	}
	return rec.Code, out
}

func TestIntegrationLLMCalls_OwnOrgOnly(t *testing.T) {
	w := newWorld(t)

	code, res := w.get(t, w.userA, w.tenantA, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d", code)
	}
	// Newest first; org B's calls and the call made outside any org never show.
	testutil.AssertStrings(t, "own calls", res.users(), []string{"a-ape", "a-qe", "a-mt"})
	if res.Oldest == "" {
		t.Error("oldest is empty for a log with calls")
	}

	// The AI tab asks for several kinds at once.
	_, res = w.get(t, w.userA, w.tenantA, "?kind=qe,ape,extension")
	testutil.AssertStrings(t, "AI kinds", res.users(), []string{"a-ape", "a-qe"})
	_, res = w.get(t, w.userA, w.tenantA, "?kind=mt")
	testutil.AssertStrings(t, "MT kind", res.users(), []string{"a-mt"})

	// Org B sees only its own.
	_, res = w.get(t, w.userB, w.tenantB, "")
	// A call without a file, such as an engine test, is still the org's own.
	testutil.AssertStrings(t, "org B", res.users(), []string{"b-engine-test", "b-qe", "b-mt"})
}

func TestIntegrationLLMCalls_OtherOrgIDsNotFound(t *testing.T) {
	w := newWorld(t)
	for _, q := range []string{
		fmt.Sprintf("?job_id=%d", w.jobB.ID),
		fmt.Sprintf("?file_id=%d", w.fileB.ID),
		fmt.Sprintf("?project_id=%d", w.fileB.ProjectID),
	} {
		if code, _ := w.get(t, w.userA, w.tenantA, q); code != http.StatusNotFound {
			t.Errorf("%s of org B: want 404, got %d", q, code)
		}
	}
	code, res := w.get(t, w.userA, w.tenantA, fmt.Sprintf("?job_id=%d", w.jobA.ID))
	if code != http.StatusOK {
		t.Fatalf("own job: want 200, got %d", code)
	}
	testutil.AssertStrings(t, "own job", res.users(), []string{"a-ape", "a-qe", "a-mt"})
}

func TestIntegrationLLMCalls_Paging(t *testing.T) {
	w := newWorld(t)
	_, first := w.get(t, w.userA, w.tenantA, "?limit=2")
	testutil.AssertStrings(t, "page 1", first.users(), []string{"a-ape", "a-qe"})
	if !first.HasMore || first.Cursor == 0 {
		t.Fatalf("page 1: want has_more and a cursor, got %v/%d", first.HasMore, first.Cursor)
	}
	_, second := w.get(t, w.userA, w.tenantA, fmt.Sprintf("?limit=2&cursor=%d", first.Cursor))
	testutil.AssertStrings(t, "page 2", second.users(), []string{"a-mt"})
	if second.HasMore {
		t.Error("page 2: has_more on the last page")
	}
}

func TestIntegrationLLMCalls_Gates(t *testing.T) {
	w := newWorld(t)
	if code, _ := w.getAs(t, w.linguistA, w.tenantA, "linguist", ""); code != http.StatusForbidden {
		t.Errorf("linguist: want 403, got %d", code)
	}
	if code, _ := w.getAs(t, w.managerA, w.tenantA, "project_manager", ""); code != http.StatusOK {
		t.Errorf("project manager: want 200, got %d", code)
	}
	if code, _ := w.get(t, 0, 0, ""); code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: want 401, got %d", code)
	}
	if code, _ := w.get(t, w.userA, w.tenantA, "?kind=bogus"); code != http.StatusBadRequest {
		t.Errorf("bad kind: want 400, got %d", code)
	}
}

// Without a log the route is absent, so the tab has nothing to call.
func TestIntegrationLLMCalls_NoLogNoRoute(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	userID, tenantID := testutil.RegisterUser(t, q, "llmcalls-nolog")
	router := api.NewRouter(api.Deps{Queries: db.New(pool), DB: pool, JWTSecret: testutil.TestJWTSecret, BaseURL: "http://localhost:5173"})
	rec := testutil.DoRequest(t, router, http.MethodGet, "/api/llm-calls", nil, userID, tenantID)
	if rec.Code != http.StatusNotFound {
		t.Errorf("no log: want 404, got %d", rec.Code)
	}
}

// A call link opens the org's own call; another org's call and an unknown id
// are the same 404, and the link has the list's gate.
func TestIntegrationLLMCalls_GetByID(t *testing.T) {
	w := newWorld(t)
	_, own := w.get(t, w.userA, w.tenantA, "")
	_, other := w.get(t, w.userB, w.tenantB, "")
	if len(own.Data) == 0 || len(other.Data) == 0 || own.Data[0].ID == "" {
		t.Fatalf("setup: calls without ids: %+v / %+v", own.Data, other.Data)
	}
	get := func(userID, tenantID int64, role, id string) (int, string) {
		rec := testutil.DoRequestWithRole(t, w.router, http.MethodGet, "/api/llm-calls/"+id, nil, userID, tenantID, role)
		var out struct {
			Data struct {
				User string `json:"user"`
			} `json:"data"`
		}
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode: %v — body %s", err, rec.Body)
			}
		}
		return rec.Code, out.Data.User
	}

	if code, user := get(w.userA, w.tenantA, "owner", own.Data[0].ID); code != http.StatusOK || user != "a-ape" {
		t.Errorf("own call: %d %q, want 200 a-ape", code, user)
	}
	if code, _ := get(w.managerA, w.tenantA, "project_manager", own.Data[0].ID); code != http.StatusOK {
		t.Errorf("project manager: want 200, got %d", code)
	}
	if code, _ := get(w.userA, w.tenantA, "owner", other.Data[0].ID); code != http.StatusNotFound {
		t.Errorf("org B's call: want 404, got %d", code)
	}
	if code, _ := get(w.userA, w.tenantA, "owner", "999999"); code != http.StatusNotFound {
		t.Errorf("unknown id: want 404, got %d", code)
	}
	if code, _ := get(w.linguistA, w.tenantA, "linguist", own.Data[0].ID); code != http.StatusForbidden {
		t.Errorf("linguist: want 403, got %d", code)
	}
}

// memStore is an in-memory bucket for the persisted log: Store writes into it
// and Reader reads it back.
type memStore struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (m *memStore) Put(_ context.Context, key string, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = b
	return nil
}

func (m *memStore) ListKeys(_ context.Context, prefix string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *memStore) Download(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objects[key]
	if !ok {
		return nil, errors.New("no such key")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

// The persisted log end to end: calls recorded under each org's context land
// in its folder, the list and the call link read them back, and a call link
// of another org is not found.
func TestIntegrationLLMCalls_PersistedLog(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	userA, tenantA := testutil.RegisterUser(t, q, "llmcalls-pa")
	userB, tenantB := testutil.RegisterUser(t, q, "llmcalls-pb")

	bucket := &memStore{objects: map[string][]byte{}}
	store := llmdebug.NewStore(bucket, llmdebug.StoreOpts{FlushInterval: time.Hour, Host: "pod-a"})
	for _, c := range []struct {
		tenant int64
		user   string
	}{{tenantA, "a-1"}, {tenantB, "b-1"}, {tenantA, "a-2"}, {0, "no-org"}} {
		store.Record(llmdebug.WithMeta(context.Background(), llmdebug.Meta{TenantID: c.tenant}), llmdebug.Entry{Kind: llmdebug.KindMT, User: c.user})
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.Close(closeCtx); err != nil {
		t.Fatalf("close store: %v", err)
	}

	router := api.NewRouter(api.Deps{
		Queries: db.New(pool), DB: pool, JWTSecret: testutil.TestJWTSecret, BaseURL: "http://localhost:5173",
		LLMDebugReader: llmdebug.NewReader(bucket, "", 0),
	})
	list := func(userID, tenantID int64) callsResp {
		rec := testutil.DoRequest(t, router, http.MethodGet, "/api/llm-calls", nil, userID, tenantID)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		var out callsResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}
	a, b := list(userA, tenantA), list(userB, tenantB)
	got := a.users()
	sort.Strings(got)
	testutil.AssertStrings(t, "org A", got, []string{"a-1", "a-2"})
	testutil.AssertStrings(t, "org B", b.users(), []string{"b-1"})

	if rec := testutil.DoRequest(t, router, http.MethodGet, "/api/llm-calls/"+a.Data[0].ID, nil, userA, tenantA); rec.Code != http.StatusOK {
		t.Errorf("own call link: want 200, got %d", rec.Code)
	}
	if rec := testutil.DoRequest(t, router, http.MethodGet, "/api/llm-calls/"+b.Data[0].ID, nil, userA, tenantA); rec.Code != http.StatusNotFound {
		t.Errorf("org B's call link opened by org A: want 404, got %d", rec.Code)
	}
}
