package cms_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/cms"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/llmdebug"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/secrets"
	"openloc/internal/settings"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

const goodToken = "cms-token-1234"

// fakeItem is one item of the fake content system.
type fakeItem struct {
	path, version, filename string
	content                 []byte
}

// fakeCMS is the content system behind the mock connector. It accepts only
// goodToken, serves its items and records every push.
type fakeCMS struct {
	srv *httptest.Server

	mu         sync.Mutex
	items      map[string]fakeItem // by id
	pushes     []extsdk.PushTranslationsRequest
	pushStatus int    // 0 = 200
	pushURL    string // "" = a numbered https link
	// pushRefuse are the items a push refuses, by item id, with the reason.
	pushRefuse map[string]string
	// pushSteps answer the pushes in turn, before pushStatus and pushRefuse.
	pushSteps  []pushStep
	pushDelay  time.Duration
	itemsDelay time.Duration // before every list_items answer
	// limitFetches answers 429 to every fetch after fetchLimit of them.
	limitFetches bool
	fetchLimit   int
	fetches      int
	// pushGate, when set, holds every push: it sends on started and waits
	// for release.
	pushGate *gate
	// accepts is the access token taken in place of goodToken, when set.
	accepts   string
	lastSpace string // the space config value of the last call
	// lastLicense is the X-License-Key header of the last call.
	lastLicense string
}

func newFakeCMS(t *testing.T) *fakeCMS {
	f := &fakeCMS{items: map[string]fakeItem{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCMS) set(id string, it fakeItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id] = it
}

func (f *fakeCMS) setAccepts(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accepts = token
}

func (f *fakeCMS) setPushStatus(s int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushStatus = s
}

// gate holds a push until the test releases it.
type gate struct{ started, release chan struct{} }

func (f *fakeCMS) setPushGate(g *gate) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushGate = g
}

func (f *fakeCMS) setPushDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushDelay = d
}

func (f *fakeCMS) setItemsDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.itemsDelay = d
}

// setFetchLimit lets n more fetches through, then answers 429; a negative
// n lifts the limit.
func (f *fakeCMS) setFetchLimit(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limitFetches, f.fetchLimit, f.fetches = n >= 0, n, 0
}

func (f *fakeCMS) setPushURL(u string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushURL = u
}

func (f *fakeCMS) setPushRefuse(m map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushRefuse = m
}

// pushStep is how the fake answers one push: with an error status, or
// refusing every file of it, or refusing an item id it was not sent.
type pushStep struct {
	status int
	// kind, with status, is the error kind the connector returns
	// (extsdk.ErrorQuota), as a vendor that answers its own limits with a 403.
	kind      string
	refuseAll string
	refuseID  string
}

func (f *fakeCMS) setPushSteps(steps ...pushStep) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushSteps = steps
}

func (f *fakeCMS) pushed() []extsdk.PushTranslationsRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]extsdk.PushTranslationsRequest(nil), f.pushes...)
}

func (f *fakeCMS) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/push" {
		f.mu.Lock()
		d, g := f.pushDelay, f.pushGate
		f.mu.Unlock()
		time.Sleep(d)
		if g != nil {
			g.started <- struct{}{}
			<-g.release
		}
	}
	if r.URL.Path == "/items" {
		f.mu.Lock()
		d := f.itemsDelay
		f.mu.Unlock()
		time.Sleep(d)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/token" {
		f.serveToken(w, r)
		return
	}
	switch r.URL.Path {
	case "/check", "/items", "/item", "/push":
	default:
		http.NotFound(w, r) // like a real server, before it asks who calls
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+cmp.Or(f.accepts, goodToken) {
		http.Error(w, "bad token", http.StatusUnauthorized)
		return
	}
	f.lastSpace = r.URL.Query().Get("space")
	f.lastLicense = r.Header.Get("X-License-Key")
	switch r.URL.Path {
	case "/check":
		w.WriteHeader(http.StatusOK)
	case "/items":
		out := extsdk.ListItemsResponse{Items: []extsdk.Item{}}
		for id, it := range f.items {
			out.Items = append(out.Items, extsdk.Item{ID: id, Path: it.path, Version: it.version})
		}
		writeJSON(w, out)
	case "/item":
		if f.limitFetches && f.fetches >= f.fetchLimit {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "rate limit", http.StatusTooManyRequests)
			return
		}
		f.fetches++
		it, ok := f.items[r.URL.Query().Get("id")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, extsdk.FetchItemResponse{Filename: it.filename, Content: it.content})
	case "/push":
		var step pushStep
		if len(f.pushSteps) > 0 {
			step, f.pushSteps = f.pushSteps[0], f.pushSteps[1:]
		}
		if step.status != 0 && step.kind != "" {
			http.Error(w, "kind="+step.kind, step.status)
			return
		}
		if step.status != 0 {
			http.Error(w, "push failed", step.status)
			return
		}
		if f.pushStatus != 0 && f.pushStatus != http.StatusOK {
			http.Error(w, "push refused", f.pushStatus)
			return
		}
		var req extsdk.PushTranslationsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.pushes = append(f.pushes, req)
		link := f.pushURL
		if link == "" {
			link = fmt.Sprintf("https://cms.example.com/pr/%d", len(f.pushes))
		}
		out := extsdk.PushTranslationsResponse{Ref: "openloc/project-" + req.Meta.ProjectID, URL: link}
		for _, file := range req.Files {
			if reason, ok := f.pushRefuse[file.ItemID]; ok {
				out.Refused = append(out.Refused, extsdk.RefusedFile{ItemID: file.ItemID, Reason: reason})
			} else if step.refuseAll != "" {
				out.Refused = append(out.Refused, extsdk.RefusedFile{ItemID: file.ItemID, Reason: step.refuseAll})
			}
		}
		if step.refuseID != "" {
			out.Refused = append(out.Refused, extsdk.RefusedFile{ItemID: step.refuseID, Reason: "gone"})
		}
		writeJSON(w, out)
	default:
		http.NotFound(w, r)
	}
}

// goodClientSecret is the secret the fake token server trades, for the
// client id "site", into goodToken.
const goodClientSecret = "client-secret-5678"

func (f *fakeCMS) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("client_id") != "site" || r.PostForm.Get("client_secret") != goodClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	writeJSON(w, map[string]any{"access_token": goodToken, "expires_in": 86400})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// fixture is one tenant with the mock connector installed, a template with a
// workflow, an owner, a manager and a linguist, and a fake content system.
type fixture struct {
	pool                *pgxpool.Pool
	q                   db.Querier
	store               file.BlobStore
	router              chi.Router
	svc                 *cms.Service
	limits              *testutil.PlanLimit // the service's plan; not reached
	cms                 *fakeCMS
	calls               *llmdebug.Ring // the connector calls the service made
	tenantID            int64
	owner, pm, linguist db.User
	templateID          int64

	mu      sync.Mutex
	notices []notification.Event // what the service's file handler sent
}

func (f *fixture) notify(_ context.Context, e notification.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notices = append(f.notices, e)
}

func (f *fixture) sent() []notification.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]notification.Event(nil), f.notices...)
}

func newFixture(t *testing.T, pool *pgxpool.Pool, q db.Querier, name string) *fixture {
	t.Helper()
	f := &fixture{pool: pool, q: q, store: file.NewMemoryStore(), cms: newFakeCMS(t), calls: llmdebug.NewRing(100)}
	f.router = apptest.NewTestRouterWithExtensions(pool, f.store, f.cms.srv.Client())
	tenant := testutil.SeedTenant(t, q, name)
	f.tenantID = tenant.ID
	f.owner = testutil.SeedUserWithRole(t, q, tenant.ID, "owner@"+name+".test", "pass", "owner")
	f.pm = testutil.SeedUserWithRole(t, q, tenant.ID, "pm@"+name+".test", "pass", "project_manager")
	f.linguist = testutil.SeedUserWithRole(t, q, tenant.ID, "ling@"+name+".test", "pass", "linguist")
	apptest.InstallMockConnector(t, q, f.store, tenant.ID)
	tmpl := testutil.SeedTemplate(t, q, tenant.ID, "Website")
	if _, err := settings.ApplyWorkflow(context.Background(), q, tenant.ID, testutil.LibraryWorkflow(t, q, tenant.ID), tmpl.SettingsProfileID); err != nil {
		t.Fatalf("give the template a workflow: %v", err)
	}
	f.templateID = tmpl.ID
	f.limits = &testutil.PlanLimit{}
	f.svc = f.service(t, nil)
	return f
}

// service is the fixture's content connector service; its uploads queue
// their pre-translation on enq, and on nothing when enq is nil.
func (f *fixture) service(t *testing.T, enq file.TaskEnqueuer) *cms.Service {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	files := file.NewWiredHandler(f.q, f.pool, f.store, enq, f.notify)
	files.SetPlanLimits(f.limits)
	return cms.New(cms.Deps{
		Queries: f.q, Pool: f.pool, Encryptor: enc,
		Extensions: extension.NewService(f.q, f.store, enc, extension.NewRuntime(f.cms.srv.Client(), f.calls)),
		Files:      files,
		Limits:     f.limits,
		Export:     pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store),
		BaseURL:    "https://app.example.com",
	})
}

// input is a valid connection for the fixture's fake content system.
func (f *fixture) input(name string) map[string]any {
	return map[string]any{
		"ext_id": apptest.MockConnectorID, "name": name, "token": goodToken, "base_url": f.cms.srv.URL,
		"config": map[string]string{"space": "site"}, "template_id": f.templateID,
		"source_language": "en", "target_languages": []string{"fr", "de"}, "sync_interval_minutes": 0,
	}
}

type connResp struct {
	ID        int64             `json:"id"`
	Name      string            `json:"name"`
	HasToken  bool              `json:"has_token"`
	KeyLast4  string            `json:"key_last4"`
	Config    map[string]string `json:"config"`
	Available bool              `json:"available"`
	LastError string            `json:"last_error"`
}

func (f *fixture) do(t *testing.T, method, path string, body any, user db.User, role string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, user.ID, f.tenantID, role)
}

// create saves a connection as the owner and returns it.
func (f *fixture) create(t *testing.T, name string) connResp {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", f.input(name), f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	return testutil.DecodeData[connResp](t, rec)
}

type runResp struct {
	ID           int64  `json:"id"`
	Kind         string `json:"kind"`
	Status       string `json:"status"`
	ItemsSeen    int32  `json:"items_seen"`
	ItemsChanged int32  `json:"items_changed"`
	Skipped      []struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
	} `json:"skipped"`
	ProjectID      *int64 `json:"project_id"`
	TargetLanguage string `json:"target_language"`
	ExternalURL    string `json:"external_url"`
	Error          string `json:"error"`
}

// runs lists a connection's runs, newest first.
func (f *fixture) runs(t *testing.T, connID int64) []runResp {
	t.Helper()
	rec := f.do(t, http.MethodGet, fmt.Sprintf("/api/integrations/connections/%d/runs", connID), nil, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	return testutil.DecodeData[[]runResp](t, rec)
}

// syncNow presses Sync now as the manager; with no queue it runs at once.
func (f *fixture) syncNow(t *testing.T, connID int64) runResp {
	t.Helper()
	return f.syncWith(t, connID, nil)
}

// syncAll picks Sync all files again as the manager.
func (f *fixture) syncAll(t *testing.T, connID int64) runResp {
	t.Helper()
	return f.syncWith(t, connID, map[string]any{"all": true})
}

func (f *fixture) syncWith(t *testing.T, connID int64, body any) runResp {
	t.Helper()
	rec := f.do(t, http.MethodPost, fmt.Sprintf("/api/integrations/connections/%d/sync", connID), body, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusAccepted)
	return f.runs(t, connID)[0]
}
