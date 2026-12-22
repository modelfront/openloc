package appstore_test

import (
	"archive/zip"
	"bytes"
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
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// flareZip is the smallest MadCap Flare project: a project file and a topic.
func flareZip(t *testing.T, topic string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"Help/Help.flprj": `<?xml version="1.0" encoding="utf-8"?><CatapultProject Version="1" xml:lang="en-us"></CatapultProject>`,
		"Help/Content/Topic.htm": `<?xml version="1.0" encoding="utf-8"?><html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd">` +
			`<body><p>` + topic + `</p></body></html>`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// seedFlareZip records a stored Flare package of size bytes in projectID;
// deleted is one a newer upload replaced.
func seedFlareZip(t *testing.T, pool *pgxpool.Pool, tenantID, projectID, size int64, deleted bool) {
	t.Helper()
	testutil.Exec(t, pool, `INSERT INTO flare_packages (tenant_id, project_id, name, storage_path, size_bytes, project_file, deleted_at)
		VALUES ($1, $2::bigint, 'Help.zip', 'flare/' || $2::bigint::text, $3, 'Help/Help.flprj', CASE WHEN $4::bool THEN now() END)`,
		tenantID, projectID, size, deleted)
}

// A MadCap Flare project zip stays stored, so it is storage like a file: one
// that does not fit is refused and not stored, a stored one counts, and a zip
// that replaces one still waiting for Import needs room only for the
// difference.
func TestIntegrationPlanLimits_FlareProjectZip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fake := newFakeStore(t)
	fake.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	first := testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"})
	second := testutil.SeedProject(t, q, acme.ID, "Second", "en", []string{"de"})
	// Another organization's zip is not Acme's storage.
	other := testutil.SeedTenant(t, q, "Other")
	seedFlareZip(t, pool, other.ID, testutil.SeedProject(t, q, other.ID, "Theirs", "en", []string{"de"}).ID, 1<<20, false)
	blobs := file.NewMemoryStore()
	router, svc := apptest.NewTestRouterWithAppStoreStorage(t, pool, blobs, appstore.Config{StoreURL: fake.srv.URL, BaseURL: baseURL, Hosted: hosted})

	small, bigger := flareZip(t, "Hello."), flareZip(t, "Hello, world. Hello again.")
	if len(bigger) <= len(small) {
		t.Fatalf("test zips: %d bytes is not bigger than %d", len(bigger), len(small))
	}
	// Room for the bigger zip alone: not for two zips, nor a zip and a file.
	room := int64(len(bigger))
	since := time.Now().UTC().AddDate(0, 0, -5)
	l := storeapi.Limits{Period: storeapi.LimitsPerYear, StorageBytes: room}
	fake.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(acme.ID, 10), Plan: storeapi.PlanTrial,
		Access: storeapi.Access{State: storeapi.StateTrial, Since: &since, Limits: &l}}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	uploadZip := func(projectID int64, content []byte) *httptest.ResponseRecorder {
		t.Helper()
		return testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/flare-packages", projectID), "Help.zip", content, nil, owner.ID, acme.ID, "owner")
	}

	if rec := uploadZip(first.ID, small); rec.Code != http.StatusCreated {
		t.Fatalf("a zip that fits: %d %s", rec.Code, rec.Body)
	}
	stored := blobs.Len()

	// The stored zip counts: a second one, and a file, no longer fit.
	if rec := uploadZip(second.ID, small); !refused(rec, "storage") {
		t.Fatalf("a second zip with the storage full: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, router, second.ID, owner.ID, acme.ID, strings.Repeat("x", int(room))); !refused(rec, "storage") {
		t.Fatalf("a file with the storage full: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM flare_packages WHERE project_id = $1`, second.ID); n != 0 || blobs.Len() != stored {
		t.Fatalf("after a refused zip: %d packages, %d stored objects (want 0, %d)", n, blobs.Len(), stored)
	}

	// The bigger zip replaces the waiting one: only the difference must fit.
	if rec := uploadZip(first.ID, bigger); rec.Code != http.StatusCreated {
		t.Fatalf("a zip that replaces the waiting one: %d %s", rec.Code, rec.Body)
	}

	urec := request(t, router, "GET", "/api/org/usage", owner.ID, acme.ID, "owner")
	var page struct{ Data appstore.Usage }
	if urec.Code != http.StatusOK || json.Unmarshal(urec.Body.Bytes(), &page) != nil {
		t.Fatalf("usage: %d %s", urec.Code, urec.Body)
	}
	if u := page.Data.Used; u == nil || u.StorageBytes != room {
		t.Fatalf("usage = %+v, want the live zip's %d bytes", u, room)
	}
}
