package auth_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// /api/auth/me counts the days of a running trial, so the app never counts
// them with the browser's clock. The end is the Store's, whose clock may be a
// little ahead of this server's: a trial that just started has its 14 days.
func TestIntegrationMe_TrialDaysLeft(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Trial Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@trial.test", "pass", "owner")
	testutil.Exec(t, pool, `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'trial')`, org.ID)

	// daysLeft is the answer's days_left as JSON, "" when it has none.
	daysLeft := func(state string, end *time.Time) string {
		t.Helper()
		testutil.Exec(t, pool, `UPDATE shared_org_access SET state = $2, access_ends_at = $3 WHERE tenant_id = $1`, org.ID, state, end)
		rec := testutil.DoRequest(t, router, "GET", "/api/auth/me", nil, owner.ID, org.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct {
			Data struct {
				SharedAccess struct {
					State    string          `json:"state"`
					DaysLeft json.RawMessage `json:"days_left"`
				} `json:"shared_access"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &body)
		if body.Data.SharedAccess.State != state {
			t.Fatalf("state = %q, want %q", body.Data.SharedAccess.State, state)
		}
		return string(body.Data.SharedAccess.DaysLeft)
	}

	justStarted := time.Now().Add(14*24*time.Hour + 33*time.Second)
	if n := daysLeft("trial", &justStarted); n != "14" {
		t.Errorf("a trial that just started: days_left = %q, want 14", n)
	}
	lastMinute := time.Now().Add(time.Minute)
	if n := daysLeft("trial", &lastMinute); n != "1" {
		t.Errorf("a trial's last minute: days_left = %q, want 1", n)
	}
	if n := daysLeft("trial", nil); n != "" {
		t.Errorf("a trial with no end: days_left = %s, want none", n)
	}
	if n := daysLeft("active", &justStarted); n != "" {
		t.Errorf("a bought org: days_left = %s, want none", n)
	}
}

// An organization whose trial or license access has ended is read-only on its
// end date, before the Store's next answer says so, and /api/auth/me says it
// ended instead of counting a last day.
func TestIntegrationMe_EndedAccessIsReadOnlyBeforeTheStoreSaysSo(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Ended Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@ended.test", "pass", "owner")
	testutil.Exec(t, pool, `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'trial')`, org.ID)

	set := func(state string, end time.Time) {
		t.Helper()
		testutil.Exec(t, pool, `UPDATE shared_org_access SET state = $2, access_ends_at = $3 WHERE tenant_id = $1`, org.ID, state, end)
	}
	write := func() int {
		t.Helper()
		return testutil.DoRequest(t, router, "POST", "/api/labels", map[string]any{"name": "L " + time.Now().Format(time.RFC3339Nano)}, owner.ID, org.ID).Code
	}
	me := func() (state, daysLeft string) {
		t.Helper()
		rec := testutil.DoRequest(t, router, "GET", "/api/auth/me", nil, owner.ID, org.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct {
			Data struct {
				SharedAccess struct {
					State    string          `json:"state"`
					DaysLeft json.RawMessage `json:"days_left"`
				} `json:"shared_access"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &body)
		return body.Data.SharedAccess.State, string(body.Data.SharedAccess.DaysLeft)
	}

	set("trial", time.Now().Add(time.Hour))
	if code := write(); code != http.StatusCreated {
		t.Fatalf("a running trial: write = %d, want 201", code)
	}
	for _, state := range []string{"trial", "active"} {
		set(state, time.Now().Add(-2*24*time.Hour))
		if code := write(); code != http.StatusForbidden {
			t.Errorf("%s ended two days ago: write = %d, want 403", state, code)
		}
		if got, days := me(); got != "expired" || days != "" {
			t.Errorf("%s ended two days ago: me says state %q, days_left %q; want expired and none", state, got, days)
		}
	}
}
