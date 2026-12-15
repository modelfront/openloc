package portal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/mt/mttest"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/portal"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/template"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tmsearch"
	"openloc/internal/worker"
	"openloc/internal/workflow"
)

// queue records the pipeline runs an upload asks for, so the test runs them.
type queue struct {
	mu    sync.Mutex
	calls []worker.PipelinePayload
	// failLang makes the enqueue of that target language fail, as when Redis
	// drops a connection.
	failLang string
	// inline runs each job the moment it is queued, as a fast worker does
	// while the rest of the send is still being stored.
	inline func(worker.PipelinePayload)
}

func (e *queue) EnqueuePipeline(fileID int64, sourceLang, targetLang string, jobID, tenantID int64, phases pipeline.TranslatePhases, triggeredBy *int64) error {
	p := worker.PipelinePayload{TenantID: tenantID, JobID: jobID, FileID: fileID,
		SourceLanguage: sourceLang, TargetLanguage: targetLang, Phases: phases, TriggeredBy: triggeredBy}
	e.mu.Lock()
	if targetLang == e.failLang {
		e.mu.Unlock()
		return errors.New("queue unreachable")
	}
	inline := e.inline
	if inline == nil {
		e.calls = append(e.calls, p)
	}
	e.mu.Unlock()
	if inline != nil {
		inline(p)
	}
	return nil
}

func (e *queue) EnqueueAnalysis(int64, int64) error { return nil }

func (e *queue) take() []worker.PipelinePayload {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.calls
	e.calls = nil
	return out
}

// fixture is one org with a Raw MT template on a mock engine, its owner, a
// project manager, two customers, and a second org with a customer.
type fixture struct {
	t          *testing.T
	pool       *pgxpool.Pool
	q          db.Querier
	router     http.Handler
	queue      *queue
	store      *file.MemoryStore
	tenant     int64
	owner, pm  int64
	req, req2  int64
	other      int64 // a second org
	otherReq   int64
	mockEngine int64
	template   int64
	router2ID  int64 // the Raw MT template's MT router
	// notif sends the notices; nil sends none (withNotices sets it).
	notif *notification.Service
	// allowance is the plan's day allowance for the jobs f.run runs; nil
	// limits nothing.
	allowance planlimit.Allowance
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	f := &fixture{t: t, pool: pool, q: q, queue: &queue{}, store: file.NewMemoryStore()}
	f.router = apptest.NewTestRouterWithStorage(pool, f.queue, f.store)
	tenant := testutil.SeedTenant(t, q, "Portal")
	f.tenant = tenant.ID
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant, "owner@portal.test", "pw", "owner").ID
	f.pm = testutil.SeedUserWithRole(t, q, f.tenant, "pm@portal.test", "pw", "project_manager").ID
	f.req = testutil.SeedUserWithRole(t, q, f.tenant, "req@portal.test", "pw", "requester").ID
	f.req2 = testutil.SeedUserWithRole(t, q, f.tenant, "req2@portal.test", "pw", "requester").ID
	other := testutil.SeedTenant(t, q, "Elsewhere")
	f.other = other.ID
	f.otherReq = testutil.SeedUserWithRole(t, q, f.other, "req@elsewhere.test", "pw", "requester").ID

	f.mockEngine = testutil.SeedMTEngine(t, q, f.tenant, "Mock", "mock").ID
	rec := f.as(f.owner, "owner", "POST", "/api/mt-routers", map[string]any{
		"name": "Portal router", "default": map[string]any{"mt_engine_id": f.mockEngine},
	})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	f.router2ID = dataID(t, rec)
	if err := systemworkflow.EnsurePretranslate(ctx, q, f.tenant); err != nil {
		t.Fatal(err)
	}
	f.template = f.rawMTTemplate("Raw MT").ID
	return f
}

// rawMTTemplate creates a pre-translation-only template on the fixture's
// router, for any language.
func (f *fixture) rawMTTemplate(name string) db.Template {
	f.t.Helper()
	return f.rawMTTemplateFor(name, nil)
}

// rawMTTemplateFor is rawMTTemplate with the template's own source language
// and target languages.
func (f *fixture) rawMTTemplateFor(name string, source *string, targets ...string) db.Template {
	f.t.Helper()
	ctx := context.Background()
	wf, err := systemworkflow.Pretranslate(ctx, f.q, f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	tmpl, _, err := template.Create(ctx, f.q, f.pool, f.tenant, template.CreateInput{
		Name: name, SourceLanguage: source, TargetLanguages: targets,
		Setup: settings.Setup{MTRouterID: &f.router2ID, WorkflowID: &wf.ID},
	})
	if err != nil {
		f.t.Fatalf("create template: %v", err)
	}
	return tmpl
}

func (f *fixture) as(userID int64, role, method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	tenant := f.tenant
	if userID == f.otherReq {
		tenant = f.other
	}
	return testutil.DoRequestWithRole(f.t, f.router, method, path, body, userID, tenant, role)
}

func (f *fixture) asReq(method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.as(f.req, "requester", method, path, body)
}

// withKey sends a request with an access key.
func (f *fixture) withKey(key, method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, r)
	return rec
}

// enable sets the portal up with the Raw MT template (any language) as the
// default setup, plus whatever extra fields are given.
func (f *fixture) enable(extra map[string]any) {
	f.t.Helper()
	body := map[string]any{
		"org_setups": []map[string]any{{"template_id": f.template, "label": "General", "is_default": true}},
	}
	for k, v := range extra {
		body[k] = v
	}
	rec := f.as(f.owner, "owner", "PUT", "/api/portal/settings", body)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
}

// ready reads the customer's portal config and returns its ready flag.
func (f *fixture) ready() bool {
	f.t.Helper()
	rec := f.asReq("GET", "/api/portal/config", nil)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
	var cfg struct {
		Data struct {
			Ready bool `json:"ready"`
		} `json:"data"`
	}
	testutil.DecodeJSON(f.t, rec, &cfg)
	return cfg.Data.Ready
}

// noTMHits is a TM search that finds nothing: these tests check the portal
// and its MT, not TM matching (covered in internal/tmsearch and the pipeline).
type noTMHits struct{}

func (noTMHits) Find(_ context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	return make([][]tmsearch.Hit, len(lookups)), nil
}

// run runs every queued pipeline job with the real pipeline on the mock
// engine.
func (f *fixture) run() {
	f.t.Helper()
	f.runAll(false)
}

// runAllowingFailures is run where a job may fail for good.
func (f *fixture) runAllowingFailures() {
	f.t.Helper()
	f.runAll(true)
}

func (f *fixture) runAll(allowFailures bool) {
	f.t.Helper()
	for _, p := range f.queue.take() {
		f.runJob(p, allowFailures)
	}
}

// runJob runs one queued job as the worker does, notices included once
// withNotices set them up.
func (f *fixture) runJob(p worker.PipelinePayload, allowFailures bool) {
	f.t.Helper()
	svc := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store).SetMTIntegrations(mttest.Integrations{}).SetTMSearch(noTMHits{}, nil).SetAllowance(f.allowance)
	h := worker.NewHandler(svc, f.q).WithWorkflow(workflow.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), nil), f.pool)
	if f.notif != nil {
		h = h.WithFailureNotifier(f.notif).WithSettledNotifier(portal.NewNotifier(f.q, f.notif.Send))
	}
	raw, _ := json.Marshal(p)
	if err := h.HandlePipeline(context.Background(), asynq.NewTask(worker.TaskPipeline, raw)); err != nil && !allowFailures {
		f.t.Fatalf("HandlePipeline: %v", err)
	}
}

type languageJSON struct {
	Language string `json:"language"`
	Status   string `json:"status"`
	JobID    int64  `json:"job_id"`
}

type requestJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Renamed   bool   `json:"renamed"`
	Status    string `json:"status"`
	SetupID   *int64 `json:"setup_id"`
	WordCount int32  `json:"word_count"`
	Files     []struct {
		ID        int64          `json:"id"`
		Name      string         `json:"name"`
		WordCount int32          `json:"word_count"`
		Status    string         `json:"status"`
		Languages []languageJSON `json:"languages"`
	} `json:"files"`
	NotSent []struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	} `json:"not_sent"`
}

// languages lists every file's languages, in file order.
func (r requestJSON) languages() []languageJSON {
	var out []languageJSON
	for _, f := range r.Files {
		out = append(out, f.Languages...)
	}
	return out
}

func decodeRequest(t *testing.T, rec *httptest.ResponseRecorder) requestJSON {
	t.Helper()
	var out struct {
		Data requestJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

func dataID(t *testing.T, rec *httptest.ResponseRecorder) int64 {
	t.Helper()
	var out struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	return out.Data.ID
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return out.Error.Code
}

// upload makes a request of a one-line TXT file as the main customer.
func (f *fixture) upload(text string, targets []string, setupID int64) *httptest.ResponseRecorder {
	f.t.Helper()
	fields := map[string]string{"source": "en", "targets": strings.Join(targets, ",")}
	if setupID != 0 {
		fields["setup_id"] = strconv.FormatInt(setupID, 10)
	}
	return testutil.DoMultipartUpload(f.t, f.router, "/api/portal/requests", "note.txt", []byte(text), fields, f.req, f.tenant, "requester")
}

// bytesFile is a portal.InFile already in memory.
func bytesFile(name string, content []byte) portal.InFile {
	return portal.InFile{Name: name, Size: int64(len(content)), Read: func() ([]byte, error) { return content, nil }}
}

// uploadFiles sends several files as one request of the main customer.
func (f *fixture) uploadFiles(files []testutil.UploadFile, targets []string) *httptest.ResponseRecorder {
	f.t.Helper()
	fields := map[string]string{"source": "en", "targets": strings.Join(targets, ",")}
	return testutil.DoMultipartUploadFiles(f.t, f.router, "/api/portal/requests", files, fields, f.req, f.tenant, "requester")
}

// translate translates a text on the spot as the main customer.
func (f *fixture) translate(text string, targets []string, setupID int64) *httptest.ResponseRecorder {
	f.t.Helper()
	body := map[string]any{"text": text, "source": "en", "targets": targets}
	if setupID != 0 {
		body["setup_id"] = setupID
	}
	return f.asReq("POST", "/api/portal/translate", body)
}

func (f *fixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		f.t.Fatalf("count: %v", err)
	}
	return n
}

func (f *fixture) key(userID int64) string {
	return testutil.SeedAPIToken(f.t, f.q, f.tenant, userID, "write", time.Hour)
}

func path(format string, args ...any) string { return fmt.Sprintf(format, args...) }
