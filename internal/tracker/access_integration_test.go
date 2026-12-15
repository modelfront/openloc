package tracker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/internal/tracker/trackertest"
	"openloc/pkg/trackerapi"
)

// appConfigIssues is the issues flag of GET /api/config, as the app reads it
// to show or hide the report entry points and the issue pages.
func (f *fixture) appConfigIssues(t *testing.T) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	var body struct {
		Issues bool `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("config %d %s", rec.Code, rec.Body)
	}
	return body.Issues
}

func (f *fixture) access(t *testing.T) tracker.Access {
	t.Helper()
	a, err := f.svc.Access(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The tracker is on only with Store access: no connection, a key that ran
// out, or a key the tracker refused turns the feature off, and the report and
// the pass answer what to do instead of an error page.
func TestIntegrationTracker_OnlyWithStoreAccess(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if a := f.access(t); !a.On || !f.appConfigIssues(t) {
		t.Fatalf("connected: %+v", a)
	}

	off := func(t *testing.T, reason string) {
		t.Helper()
		if a := f.access(t); a.On || a.Reason != reason || a.Message == "" {
			t.Errorf("access = %+v, want off for %s", a, reason)
		}
		if f.appConfigIssues(t) {
			t.Error("the app still offers issues")
		}
		calls := len(f.fake.Calls())
		rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Off"))
		if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnavailable {
			t.Errorf("report = %d %s", rec.Code, rec.Body)
		}
		rec = f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.reporter.ID, f.tenant.ID, "linguist", map[string]any{})
		if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnavailable {
			t.Errorf("pass = %d %s", rec.Code, rec.Body)
		}
		if n := len(f.fake.Calls()) - calls; n != 0 {
			t.Errorf("the tracker got %d calls while off", n)
		}
	}

	t.Run("key ran out", func(t *testing.T) {
		trackertest.Connect(t, f.q, trackertest.Key, time.Now().Add(-time.Minute))
		off(t, tracker.OffRefused)
	})
	t.Run("not connected", func(t *testing.T) {
		if err := f.q.DeleteAppStoreConnection(ctx); err != nil {
			t.Fatal(err)
		}
		off(t, tracker.OffNotConnected)
	})
	t.Run("key refused", func(t *testing.T) {
		trackertest.Connect(t, f.q, trackertest.Key, time.Now().Add(time.Hour))
		f.fake.Refuse(trackerapi.ErrRevoked)
		rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Refused"))
		if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnavailable {
			t.Fatalf("report = %d %s", rec.Code, rec.Body)
		}
		// Recorded for every replica: no further call goes out with this key.
		off(t, tracker.OffRefused)
	})
	t.Run("the store allows it again", func(t *testing.T) {
		f.fake.Refuse("")
		// The sync asks again with the refused key, and a yes clears the refusal.
		if err := tracker.NewSyncer(f.svc, nil, tracker.NewPoolLocker(f.pool)).Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if a := f.access(t); !a.On {
			t.Errorf("access = %+v after the tracker took the key again", a)
		}
	})
	t.Run("a new key", func(t *testing.T) {
		f.fake.Refuse(trackerapi.ErrKeyExpired)
		f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Refused again"))
		if f.access(t).On {
			t.Fatal("the refusal was not recorded")
		}
		f.fake.Refuse("")
		// The daily report brings a renewed key: the refusal named the old one.
		trackertest.Connect(t, f.q, trackertest.Key+"-renewed", time.Now().Add(time.Hour))
		if a := f.access(t); !a.On {
			t.Errorf("access = %+v with a renewed key", a)
		}
	})
	t.Run("a tracker not set up for instances", func(t *testing.T) {
		trackertest.Connect(t, f.q, trackertest.Key, time.Now().Add(time.Hour))
		f.fake.FailWith(http.StatusServiceUnavailable, trackerapi.ErrNotConfigured)
		rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Not set up"))
		if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnavailable {
			t.Fatalf("report = %d %s", rec.Code, rec.Body)
		}
		off(t, tracker.OffRefused)
		f.fake.FailWith(0, "")
		if err := tracker.NewSyncer(f.svc, nil, tracker.NewPoolLocker(f.pool)).Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if a := f.access(t); !a.On {
			t.Errorf("access = %+v once the tracker takes instance calls", a)
		}
	})
}

// A server that names no tracker has none, whatever its store access.
func TestIntegrationTracker_NoTrackerURL(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router, svc, _ := apptest.NewTestRouterWithTracker(t, pool, nil, "", nil)
	trackertest.Connect(t, q, trackertest.Key, time.Now().Add(time.Hour))
	f := &fixture{router: router, svc: svc}
	if a := f.access(t); a.On || a.Reason != tracker.OffNoTracker {
		t.Errorf("access = %+v", a)
	}
	if f.appConfigIssues(t) {
		t.Error("the app offers issues without a tracker")
	}
}

// A tracker that does not answer leaves the feature on, and the form says to
// try again later.
func TestIntegrationTracker_TrackerDown(t *testing.T) {
	f := newFixture(t)
	f.fake.Fail(http.StatusServiceUnavailable)
	if !f.access(t).On || !f.appConfigIssues(t) {
		t.Fatal("a tracker that is down turned the feature off")
	}
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Down"))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnreachable {
		t.Errorf("report = %d %s", rec.Code, rec.Body)
	}
	// A report is never sent twice: a second try could file it twice.
	if n := len(f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)); n != 1 {
		t.Errorf("the report went %d times", n)
	}
	rec = f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.reporter.ID, f.tenant.ID, "linguist", map[string]any{})
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnreachable {
		t.Errorf("pass = %d %s", rec.Code, rec.Body)
	}
	// A pass is safe to ask for again: three tries.
	if n := len(f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses)); n != 3 {
		t.Errorf("the pass was asked %d times, want 3", n)
	}

	f.fake.Close()
	rec = f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("Gone"))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != tracker.CodeUnreachable {
		t.Errorf("report to a closed tracker = %d %s", rec.Code, rec.Body)
	}
}

// A tracker answer that is not a key refusal never reaches the browser as
// 401: the app would read it as its own session ending and sign the user out.
func TestIntegrationTracker_Tracker401IsNotASessionEnd(t *testing.T) {
	f := newFixture(t)
	f.fake.FailWith(http.StatusUnauthorized, "Unauthorized")
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("401"))
	if rec.Code == http.StatusUnauthorized || errorCode(t, rec) != tracker.CodeUnreachable {
		t.Errorf("report = %d %s", rec.Code, rec.Body)
	}
	if !f.access(t).On {
		t.Error("a 401 that is no key refusal turned the tracker off")
	}
}

// The page the browser frames is the configured tracker's: a pass address
// on another origin, or not https/http, is refused.
func TestIntegrationTracker_PassURLMustBeTheTrackers(t *testing.T) {
	f := newFixture(t)
	for _, u := range []string{"javascript:alert(1)//", "https://evil.example.com/embed/#/issues?pass=x", "data:text/html,hi"} {
		f.fake.SetEmbedURL(u)
		rec := f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.owner.ID, f.tenant.ID, "owner", map[string]any{})
		if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "evil") || strings.Contains(rec.Body.String(), "javascript") {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
}
