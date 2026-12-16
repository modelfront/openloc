package appstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// selfHostedCfg is a server we do not host: the Store never shares it.
var selfHostedCfg = appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}

// putFeatureUse sends the organization's feature use switch.
func putFeatureUse(t *testing.T, router chi.Router, body string, userID, tenantID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("PUT", "/api/app-store/feature-use", strings.NewReader(body))
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(userID, tenantID, role))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// getFeatureUse asks for the organization's feature use setting.
func getFeatureUse(t *testing.T, router chi.Router, userID, tenantID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, router, "GET", "/api/app-store/feature-use", userID, tenantID, role)
}

// featureUseFlags is the feature use setting's shared and send, for an owner of
// tenantID.
func featureUseFlags(t *testing.T, router chi.Router, userID, tenantID int64) (shared, send bool) {
	t.Helper()
	rec := getFeatureUse(t, router, userID, tenantID, "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("feature use: %d %s", rec.Code, rec.Body)
	}
	return decodeFeatureUse(t, rec)
}

func decodeFeatureUse(t *testing.T, rec *httptest.ResponseRecorder) (shared, send bool) {
	t.Helper()
	var body struct {
		Data appstore.FeatureUseState `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data.Shared, body.Data.Send
}

// keptFeatureRows is the number of feature use and active-user rows of an
// organization, or of every organization when tenantID is 0.
func keptFeatureRows(t *testing.T, pool *pgxpool.Pool, tenantID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM feature_use_daily WHERE $1 = 0 OR tenant_id = $1)
		      + (SELECT count(*) FROM feature_active_users WHERE $1 = 0 OR tenant_id = $1)`, tenantID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// orgCarries lists which of the feature use fields an organization in the
// report carries.
func orgCarries(t *testing.T, o storeapi.ReportOrganization) []string {
	t.Helper()
	body, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, key := range []string{"feature_uses", "active_users", "first_steps", "steps_last_day", "steps_total"} {
		if strings.Contains(string(body), `"`+key+`"`) {
			keys = append(keys, key)
		}
	}
	return keys
}

// A self-hosted server counts and sends every organization's feature use
// until its owner or admin turns it off.
func TestIntegrationFeatureUseSetting_SelfHostedSendsByDefault(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, _, _ := featureData(t, pool, q)
	owner := testutil.SeedUserWithRole(t, q, alpha.ID, "owner@alpha.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)

	if shared, send := featureUseFlags(t, router, owner.ID, alpha.ID); shared || !send {
		t.Fatalf("feature use shared = %v, send = %v; want false, true", shared, send)
	}
	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", featureNow)
	if err != nil {
		t.Fatal(err)
	}
	a := reportedOrg(t, r, alpha.ID)
	if want := map[string]int64{"editor": 5, "tm": 2, "mcp": 2}; !maps.Equal(a.FeatureUses, want) || a.ActiveUsers != 3 || a.FirstSteps == nil {
		t.Fatalf("alpha = uses %v, active %d, first steps %+v; want %v, 3 active, first steps", a.FeatureUses, a.ActiveUsers, a.FirstSteps, want)
	}
}

// One organization turned off: its counts go, its report entry carries none
// of the fields and its status says so. The other organization keeps its
// counts and fields. Turned on again, it counts anew and deletes nothing.
func TestIntegrationFeatureUseSetting_OffIsPerOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, bravo, _ := featureData(t, pool, q)
	owner := testutil.SeedUserWithRole(t, q, alpha.ID, "owner@alpha.example", "pw", "owner")
	bravoOwner := testutil.SeedUserWithRole(t, q, bravo.ID, "owner@bravo.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)
	bravoRows := keptFeatureRows(t, pool, bravo.ID)

	if rec := putFeatureUse(t, router, `{"send":false}`, owner.ID, alpha.ID, "owner"); rec.Code != http.StatusNoContent {
		t.Fatalf("turn off: %d %s", rec.Code, rec.Body)
	}
	if n := keptFeatureRows(t, pool, alpha.ID); n != 0 {
		t.Fatalf("alpha keeps %d feature use rows after turning it off, want none", n)
	}
	if n := keptFeatureRows(t, pool, bravo.ID); n != bravoRows || n == 0 {
		t.Fatalf("bravo has %d feature use rows after alpha turned off, want %d", n, bravoRows)
	}
	if _, send := featureUseFlags(t, router, owner.ID, alpha.ID); send {
		t.Fatal("alpha's send = true after turning it off")
	}
	if _, send := featureUseFlags(t, router, bravoOwner.ID, bravo.ID); !send {
		t.Fatal("bravo's send = false after alpha turned off")
	}
	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", featureNow)
	if err != nil {
		t.Fatal(err)
	}
	if keys := orgCarries(t, reportedOrg(t, r, alpha.ID)); len(keys) != 0 {
		t.Fatalf("alpha with its setting off carries %v", keys)
	}
	if b := reportedOrg(t, r, bravo.ID); b.FeatureUses == nil || b.ActiveUsers != 1 {
		t.Fatalf("bravo = uses %v, active %d; want its feature use", b.FeatureUses, b.ActiveUsers)
	}

	if rec := putFeatureUse(t, router, `{"send":true}`, owner.ID, alpha.ID, "owner"); rec.Code != http.StatusNoContent {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}
	if counts, err := svc.CountsFeatureUse(testutil.Ctx(), alpha.ID); err != nil || !counts {
		t.Fatalf("CountsFeatureUse(alpha) = %v, %v after turning it on", counts, err)
	}
	if n := keptFeatureRows(t, pool, bravo.ID); n != bravoRows {
		t.Fatalf("bravo has %d feature use rows after alpha turned on, want %d", n, bravoRows)
	}
}

// The switch is an owner's or admin's of the organization, for that
// organization only: a manager, a linguist and a platform admin with no such
// role are refused, and the organization comes from the session, never the
// client.
func TestIntegrationFeatureUseSetting_OwnerOrAdminOfTheOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, bravo, _ := featureData(t, pool, q)
	admin := testutil.SeedUserWithRole(t, q, alpha.ID, "admin@alpha.example", "pw", "admin")
	operator := testutil.SeedUserWithRole(t, q, alpha.ID, "ops@openloc.example", "pw", "linguist")
	bravoBefore := keptFeatureRows(t, pool, bravo.ID)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, []string{"ops@openloc.example"})

	for _, role := range []string{"project_manager", "linguist"} {
		u := testutil.SeedUserWithRole(t, q, alpha.ID, role+"@alpha.example", "pw", role)
		if rec := putFeatureUse(t, router, `{"send":false}`, u.ID, alpha.ID, role); rec.Code != http.StatusForbidden {
			t.Fatalf("%s turns it off: %d, want 403", role, rec.Code)
		}
		if rec := getFeatureUse(t, router, u.ID, alpha.ID, role); rec.Code != http.StatusForbidden {
			t.Fatalf("%s reads it: %d, want 403", role, rec.Code)
		}
	}
	if rec := putFeatureUse(t, router, `{"send":false}`, operator.ID, alpha.ID, "linguist"); rec.Code != http.StatusForbidden {
		t.Fatalf("platform admin who is a linguist here: %d, want 403", rec.Code)
	}
	// An admin who is not an instance admin (platform admins are named)
	// reads the setting.
	if rec := getFeatureUse(t, router, admin.ID, alpha.ID, "admin"); rec.Code != http.StatusOK {
		t.Fatalf("admin reads it: %d %s, want 200", rec.Code, rec.Body)
	} else if shared, send := decodeFeatureUse(t, rec); shared || !send {
		t.Fatalf("admin reads shared = %v, send = %v; want false, true", shared, send)
	}
	if rec := putFeatureUse(t, router, `{}`, admin.ID, alpha.ID, "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("no send: %d, want 400", rec.Code)
	}
	if counts, err := svc.CountsFeatureUse(testutil.Ctx(), alpha.ID); err != nil || !counts {
		t.Fatalf("CountsFeatureUse(alpha) = %v, %v after refused changes, want on", counts, err)
	}

	// A body naming another organization changes nothing there.
	if rec := putFeatureUse(t, router, `{"send":false,"tenant_id":`+strconv.FormatInt(bravo.ID, 10)+`}`, admin.ID, alpha.ID, "admin"); rec.Code != http.StatusNoContent {
		t.Fatalf("admin turns it off: %d %s", rec.Code, rec.Body)
	}
	if counts, err := svc.CountsFeatureUse(testutil.Ctx(), bravo.ID); err != nil || !counts {
		t.Fatalf("CountsFeatureUse(bravo) = %v, %v after alpha's admin turned off, want on", counts, err)
	}
	if n := keptFeatureRows(t, pool, bravo.ID); n != bravoBefore {
		t.Fatalf("bravo has %d feature use rows after alpha's change, want %d", n, bravoBefore)
	}
	if counts, err := svc.CountsFeatureUse(testutil.Ctx(), alpha.ID); err != nil || counts {
		t.Fatalf("CountsFeatureUse(alpha) = %v, %v after its admin turned off, want off", counts, err)
	}
	// Each organization reads its own setting, whatever the request names.
	if rec := getFeatureUse(t, router, admin.ID, alpha.ID, "admin"); rec.Code != http.StatusOK {
		t.Fatalf("admin reads it: %d %s", rec.Code, rec.Body)
	} else if _, send := decodeFeatureUse(t, rec); send {
		t.Fatal("alpha's admin reads send = true after turning it off")
	}
	bravoAdmin := testutil.SeedUserWithRole(t, q, bravo.ID, "admin@bravo.example", "pw", "admin")
	if _, send := decodeFeatureUse(t, getFeatureUse(t, router, bravoAdmin.ID, bravo.ID, "admin")); !send {
		t.Fatal("bravo's admin reads send = false after alpha's admin turned off")
	}
}

// A server the Store shares always counts and sends: it refuses the switch,
// keeps the counts, and ignores a setting left off from before.
func TestIntegrationFeatureUseSetting_SharedServerIgnoresIt(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, _, _ := featureData(t, pool, q)
	owner := testutil.SeedUserWithRole(t, q, alpha.ID, "owner@alpha.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL, Hosted: hosted}, nil)
	before := keptFeatureRows(t, pool, 0)

	if rec := putFeatureUse(t, router, `{"send":false}`, owner.ID, alpha.ID, "owner"); rec.Code != http.StatusBadRequest {
		t.Fatalf("turn off on a shared server: %d, want 400", rec.Code)
	}
	var ue *appstore.UserError
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, alpha.ID, false); !errors.As(err, &ue) {
		t.Fatalf("SetFeatureUse on a shared server = %v, want a UserError", err)
	}
	if n := keptFeatureRows(t, pool, 0); n != before {
		t.Fatalf("%d feature use rows after the refusal, want %d", n, before)
	}

	exec(t, pool, `INSERT INTO feature_use_settings (tenant_id, send) VALUES ($1, false)`, alpha.ID)
	if shared, send := featureUseFlags(t, router, owner.ID, alpha.ID); !shared || !send {
		t.Fatalf("feature use shared = %v, send = %v; want true, true", shared, send)
	}
	if counts, err := svc.CountsFeatureUse(testutil.Ctx(), alpha.ID); err != nil || !counts {
		t.Fatalf("CountsFeatureUse = %v, %v on a shared server, want on", counts, err)
	}
	r, err := svc.Report(testutil.Ctx(), "OpenLoc", "ops@openloc.example", featureNow)
	if err != nil {
		t.Fatal(err)
	}
	if a := reportedOrg(t, r, alpha.ID); a.FeatureUses == nil || a.ActiveUsers == 0 || a.FirstSteps == nil {
		t.Fatalf("alpha = uses %v, active %d, first steps %+v; want all three", a.FeatureUses, a.ActiveUsers, a.FirstSteps)
	}
}

// Rows written after an organization's switch went off (a flush that read
// the setting just before) go at the next daily run; another organization's
// rows stay.
func TestIntegrationFeatureUseSetting_DailyRunDeletesLateRows(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	bravo := testutil.SeedTenant(t, q, "Bravo")
	b1 := testutil.SeedUserWithRole(t, q, bravo.ID, "b1@bravo.example", "pw", "owner")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)
	svc.SetHeartbeatNow(func() time.Time { return featureNow })
	writeRows := func(tenantID, userID int64) {
		t.Helper()
		exec(t, pool, `INSERT INTO feature_use_daily (tenant_id, day, feature, uses) VALUES ($1, $2, 'editor', 3)
			ON CONFLICT DO NOTHING`, tenantID, featureDay)
		exec(t, pool, `INSERT INTO feature_active_users (tenant_id, day, user_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, tenantID, featureDay, userID)
	}

	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, false); err != nil {
		t.Fatal(err)
	}
	writeRows(acme.ID, owner.ID)
	writeRows(bravo.ID, b1.ID)
	_ = svc.Heartbeat(testutil.Ctx()) //nolint:errcheck // not connected; the cleanup is what this test checks
	if n := keptFeatureRows(t, pool, acme.ID); n != 0 {
		t.Fatalf("acme keeps %d rows written after its turn-off past the daily run, want none", n)
	}
	if n := keptFeatureRows(t, pool, bravo.ID); n != 2 {
		t.Fatalf("bravo keeps %d rows after the daily run, want 2", n)
	}
}

// A pod whose cached check still says on when an organization's switch goes
// off writes nothing for it at its flush: the writes read the stored setting
// per organization. Turned on again before any daily run, the report carries
// nothing from that window. Another organization's counts still land.
func TestIntegrationFeatureUseSetting_StalePodWritesNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	bravo := testutil.SeedTenant(t, q, "Bravo")
	b1 := testutil.SeedUserWithRole(t, q, bravo.ID, "b1@bravo.example", "pw", "owner")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)
	yes := func(context.Context, int64) (bool, error) { return true, nil }
	no := func(context.Context) (bool, error) { return false, nil }
	stale := featureuse.New(db.New(pool), yes, no)

	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, false); err != nil {
		t.Fatal(err)
	}
	stale.Add(acme.ID, owner.ID, featureuse.Editor)
	stale.Add(bravo.ID, b1.ID, featureuse.Editor)
	if err := stale.Flush(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if n := keptFeatureRows(t, pool, acme.ID); n != 0 {
		t.Fatalf("a pod with a stale setting wrote %d rows for acme after its switch went off, want none", n)
	}
	if n := keptFeatureRows(t, pool, bravo.ID); n != 2 {
		t.Fatalf("bravo has %d rows after the flush, want 2", n)
	}

	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, true); err != nil {
		t.Fatal(err)
	}
	// The report whose usage day is the day the counter counted on.
	y, m, d := time.Now().UTC().Date()
	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", time.Date(y, m, d+1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if a := reportedOrg(t, r, acme.ID); a.FeatureUses != nil || a.ActiveUsers != 0 {
		t.Fatalf("acme = uses %v, active %d after turning it on again; want none from the off window", a.FeatureUses, a.ActiveUsers)
	}
}
