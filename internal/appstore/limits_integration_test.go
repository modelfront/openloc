package appstore_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// usageDay adds words of tenantID to a day daysAgo days back; a report may
// have recorded that day already.
func usageDay(t *testing.T, pool *pgxpool.Pool, tenantID int64, daysAgo int, newHuman, processed int64) {
	t.Helper()
	testutil.Exec(t, pool, `INSERT INTO app_store_usage_daily AS d (day, tenant_id, new_human_words, processed_words)
		VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (day, tenant_id) DO UPDATE SET new_human_words = d.new_human_words + EXCLUDED.new_human_words,
			processed_words = d.processed_words + EXCLUDED.processed_words`,
		time.Now().UTC().AddDate(0, 0, -daysAgo).Format(time.DateOnly), tenantID, newHuman, processed)
}

// refused: the answer is the plan's refusal and names what.
func refused(rec *httptest.ResponseRecorder, what string) bool {
	return rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), planlimit.Code) && strings.Contains(rec.Body.String(), what)
}

func upload(t *testing.T, router http.Handler, projectID, userID, tenantID int64, content string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/projects/%d/files", projectID), "notes.txt", content, userID, tenantID, "owner")
}

// On a server we host and share, an organization's own storage counts its
// own files. A file that does not fit is refused, for its vendor organization
// too; another organization is not touched. Words past the plan's numbers
// refuse nothing, a storage of 0 is no limit, and a new number from the Store
// works with the next report.
func TestIntegrationPlanLimits_OrganizationOnASharedServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, acme.ID, "P", "en", []string{"de"})
	testutil.Exec(t, pool, `UPDATE files SET size_bytes = 30 WHERE id = $1`, testutil.SeedFile(t, q, p.ID, "old.txt", db.FileFormatTxt).ID)
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Acme Vendor")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.example", "pw", "owner")
	otherProject := testutil.SeedProject(t, q, other.ID, "O", "en", []string{"de"})
	testutil.Exec(t, pool, `UPDATE files SET size_bytes = 1000 WHERE id = $1`, testutil.SeedFile(t, q, otherProject.ID, "big.txt", db.FileFormatTxt).ID)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)

	since := time.Now().UTC().AddDate(0, 0, -20)
	limits := func(l storeapi.Limits) {
		t.Helper()
		l.Period = storeapi.LimitsPerYear
		store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(acme.ID, 10), Plan: storeapi.PlanTrial,
			Access: storeapi.Access{State: storeapi.StateTrial, Since: &since, Limits: &l}}}
		if err := svc.Heartbeat(testutil.Ctx()); err != nil {
			t.Fatal(err)
		}
	}
	limits(storeapi.Limits{ProcessedWords: 1000, NewHumanWords: 10, StorageBytes: 50})
	usageDay(t, pool, acme.ID, 3, 500, 5000) // far past both word numbers
	usageDay(t, pool, acme.ID, 30, 0, 7000)  // before the plan began
	usageDay(t, pool, other.ID, 3, 0, 9000)  // another organization

	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "Twenty bytes, it fits"[:20]); rec.Code != http.StatusCreated {
		t.Fatalf("a file that fits, with the words past their numbers: %d %s", rec.Code, rec.Body)
	}
	files := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID)
	rec := upload(t, router, p.ID, owner.ID, acme.ID, "x")
	if !refused(rec, "storage") || !strings.Contains(rec.Body.String(), "This organization") {
		t.Fatalf("a file after the storage is full: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != files {
		t.Fatalf("files after a refused upload = %d, want %d", n, files)
	}
	// A vendor organization follows its client.
	if _, ok := planlimit.Message(svc.NewFile(testutil.Ctx(), vendor.ID, 1)); !ok {
		t.Fatal("the vendor organization of a client with full storage is not refused")
	}
	// Everything else goes on.
	if rec := request(t, router, "GET", fmt.Sprintf("/api/projects/%d", p.ID), owner.ID, acme.ID, "owner"); rec.Code != http.StatusOK {
		t.Fatalf("reading with the storage full: %d %s", rec.Code, rec.Body)
	}
	if rec := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/projects/%d", p.ID), map[string]any{"name": "Renamed"}, owner.ID, acme.ID, "owner"); rec.Code != http.StatusOK {
		t.Fatalf("a rename with the storage full: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, router, otherProject.ID, otherOwner.ID, other.ID, "Another organization."); rec.Code != http.StatusCreated {
		t.Fatalf("upload in an organization with no plan of its own: %d %s", rec.Code, rec.Body)
	}

	// The Usage page shows what counts: the organization's own words since
	// its plan began, and its own files.
	urec := request(t, router, "GET", "/api/org/usage", owner.ID, acme.ID, "owner")
	var page struct{ Data appstore.Usage }
	if urec.Code != http.StatusOK || json.Unmarshal(urec.Body.Bytes(), &page) != nil {
		t.Fatalf("usage: %d %s", urec.Code, urec.Body)
	}
	if u := page.Data; u.Used == nil || *u.Used != (appstore.PlanUsed{NewHumanWords: 500, ProcessedWords: 5000, StorageBytes: 50}) ||
		u.PeriodStart != since.Format(time.DateOnly) || u.LimitsScope != appstore.ScopeOrganization {
		t.Fatalf("usage page = %+v, used %+v", u, u.Used)
	}

	// The Store gives more storage: the next report opens uploads again.
	limits(storeapi.Limits{StorageBytes: 100})
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "Under the new storage."); rec.Code != http.StatusCreated {
		t.Fatalf("upload after the Store gave more storage: %d %s", rec.Code, rec.Body)
	}
	// A storage of 0 is no limit, whatever the word numbers.
	limits(storeapi.Limits{ProcessedWords: 1000})
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, strings.Repeat("No storage number. ", 20)); rec.Code != http.StatusCreated {
		t.Fatalf("upload with a storage of 0: %d %s", rec.Code, rec.Body)
	}
}

// On a server that shares no organizations the server's plan counts all its
// organizations together. Storage refuses only a file that does not fit.
func TestIntegrationPlanLimits_WholeServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, acme.ID, "P", "en", []string{"de"})
	other := testutil.SeedTenant(t, q, "Other")
	otherProject := testutil.SeedProject(t, q, other.ID, "O", "en", []string{"de"})
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)

	since := time.Now().UTC().AddDate(-1, 0, -10) // the second plan year began 10 days ago
	limits := func(l storeapi.Limits) {
		t.Helper()
		l.Period = storeapi.LimitsPerYear
		store.access = &storeapi.Access{State: storeapi.StateActive, Since: &since, Limits: &l}
		if err := svc.Heartbeat(testutil.Ctx()); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily`)
	}

	// Storage: 30 bytes are stored in the other organization; 50 are allowed.
	limits(storeapi.Limits{StorageBytes: 50})
	usageDay(t, pool, acme.ID, 2, 0, 60)
	usageDay(t, pool, other.ID, 2, 0, 40)
	usageDay(t, pool, other.ID, 20, 0, 5000) // the plan year before
	testutil.Exec(t, pool, `UPDATE files SET size_bytes = 30 WHERE id = $1`, testutil.SeedFile(t, q, otherProject.ID, "big.txt", db.FileFormatTxt).ID)
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "Twenty-one bytes long"); !refused(rec, "storage") || !strings.Contains(rec.Body.String(), "This server") {
		t.Fatalf("a file that does not fit: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "Twenty bytes, it fits"[:20]); rec.Code != http.StatusCreated {
		t.Fatalf("a file that fits: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "x"); !refused(rec, "storage") {
		t.Fatalf("a file after the storage is full: %d %s", rec.Code, rec.Body)
	}
	// Deleting a project frees its storage.
	testutil.Exec(t, pool, `UPDATE projects SET deleted_at = now() WHERE id = $1`, otherProject.ID)
	if rec := upload(t, router, p.ID, owner.ID, acme.ID, "x"); rec.Code != http.StatusCreated {
		t.Fatalf("a file after a project was deleted: %d %s", rec.Code, rec.Body)
	}

	// The Usage page says the numbers are the server's: both organizations'
	// words since the plan year began.
	urec := request(t, router, "GET", "/api/org/usage", owner.ID, acme.ID, "owner")
	var page struct{ Data appstore.Usage }
	if urec.Code != http.StatusOK || json.Unmarshal(urec.Body.Bytes(), &page) != nil {
		t.Fatalf("usage: %d %s", urec.Code, urec.Body)
	}
	if u := page.Data; u.Used == nil || u.Used.StorageBytes != 21 || u.Used.ProcessedWords != 100 || u.LimitsScope != appstore.ScopeServer ||
		u.PeriodStart != since.AddDate(1, 0, 0).Format(time.DateOnly) {
		t.Fatalf("usage page = %+v, used %+v", u, u.Used)
	}
}

// A server that never connected to the Store has no limits.
func TestIntegrationPlanLimits_NotConnected(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	usageDay(t, pool, acme.ID, 2, 1_000_000, 1_000_000)
	if err := svc.NewFile(testutil.Ctx(), acme.ID, 1<<40); err != nil {
		t.Fatalf("a new file on a server with no Store connection: %v", err)
	}
}
