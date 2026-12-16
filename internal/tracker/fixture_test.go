package tracker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/internal/tracker/trackertest"
)

// fixture: a server whose tracker is a fake, connected to the Store, with
// a linguist reporter and an owner in one org and an owner in another.
type fixture struct {
	router   chi.Router
	svc      *tracker.Service
	outbox   *notification.Outbox
	fake     *trackertest.Fake
	pool     *pgxpool.Pool
	q        db.Querier
	tenant   db.Tenant
	reporter db.User
	owner    db.User
	other    db.Tenant
	outsider db.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &fixture{fake: trackertest.New(t), pool: pool, q: q}
	f.router, f.svc, f.outbox = apptest.NewTestRouterWithTracker(t, pool, nil, f.fake.URL, nil)
	trackertest.Connect(t, q, trackertest.Key, time.Now().Add(24*time.Hour))
	f.tenant = testutil.SeedTenant(t, q, "Acme Org")
	f.reporter = testutil.SeedUserWithRole(t, q, f.tenant.ID, "rep@test.com", "pw", "linguist")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "own@test.com", "pw", "owner")
	f.other = testutil.SeedTenant(t, q, "Other Org")
	f.outsider = testutil.SeedUserWithRole(t, q, f.other.ID, "out@test.com", "pw", "owner")
	return f
}

// member is the reporter as the tracker service takes them.
func (f *fixture) member() tracker.Member {
	return tracker.Member{TenantID: f.tenant.ID, UserID: f.reporter.ID, Role: "linguist"}
}

type upload struct {
	name string
	data []byte
}

// report posts the report form as a member.
func (f *fixture) report(t *testing.T, userID, tenantID int64, role string, fields map[string]string, files ...upload) *httptest.ResponseRecorder {
	t.Helper()
	return f.reportAs(t, testutil.AuthHeaderWithRole(userID, tenantID, role), fields, files...)
}

// reportAs posts the report form with an Authorization header.
func (f *fixture) reportAs(t *testing.T, authorization string, fields map[string]string, files ...upload) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range files {
		part, err := mw.CreateFormFile("files", u.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(u.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/issues", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", authorization)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// asJSON sends a JSON request as a member.
func (f *fixture) asJSON(t *testing.T, method, path string, userID, tenantID int64, role string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(userID, tenantID, role))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func bug(title string) map[string]string {
	return map[string]string{"kind": "bug", "severity": "major", "reported_priority": "high", "area": "editor", "title": title,
		"description": "The export button does nothing."}
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("error body %s: %v", rec.Body.String(), err)
	}
	return env.Error.Code
}

// bell is one notification row.
type bell struct {
	UserID, TenantID, IssueID int64
	Type                      string
}

func (f *fixture) bells(t *testing.T) []bell {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT user_id, tenant_id, reference_id, event_type FROM notifications WHERE reference_type = 'issue' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []bell
	for rows.Next() {
		var b bell
		if err := rows.Scan(&b.UserID, &b.TenantID, &b.IssueID, &b.Type); err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}
