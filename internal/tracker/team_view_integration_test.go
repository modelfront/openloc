package tracker_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker/trackertest"
	"openloc/pkg/trackerapi"
)

const (
	teamPassPath = "/api/platform/issues/embed-pass"
	staffEmail   = "staff@test.com"
)

// teamFixture is a server whose only platform admin is staff, an owner of
// the fixture's org next to an owner who is no platform admin. teamView is
// the server's own setting.
func teamFixture(t *testing.T, teamView bool) (*fixture, db.User) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &fixture{fake: trackertest.New(t), pool: pool, q: q}
	f.router, f.svc, f.outbox = apptest.NewTestRouterWithTracker(t, pool, nil, f.fake.URL, []string{staffEmail})
	f.svc.WithTeamView(teamView)
	trackertest.Connect(t, q, trackertest.Key, time.Now().Add(24*time.Hour))
	f.tenant = testutil.SeedTenant(t, q, "Ops Org")
	staff := testutil.SeedUserWithRole(t, q, f.tenant.ID, staffEmail, "pw", "owner")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "own@test.com", "pw", "owner")
	return f, staff
}

func (f *fixture) teamPasses(t *testing.T) []trackerapi.EmbedPassRequest {
	t.Helper()
	var out []trackerapi.EmbedPassRequest
	for _, c := range f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses) {
		var req trackerapi.EmbedPassRequest
		if err := json.Unmarshal(c.Body, &req); err != nil {
			t.Fatal(err)
		}
		out = append(out, req)
	}
	return out
}

// A platform admin of a server that offers it opens the support team's view:
// the tracker is asked for a team pass as that admin, and the page gets the
// address. The member route never asks for one, whatever the body says.
func TestIntegrationTracker_TeamEmbedPass(t *testing.T) {
	f, staff := teamFixture(t, true)
	f.fake.SetTeam(staffEmail)
	rec := f.asJSON(t, http.MethodPost, teamPassPath, staff.ID, f.tenant.ID, "owner",
		map[string]any{"issue_id": 12, "theme": "dark", "palette": "nord-dark"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("team pass = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.Data.URL, f.fake.URL+"/embed/") ||
		!strings.Contains(out.Data.URL, "view=team") || !strings.Contains(out.Data.URL, "#/issues/12?pass=") {
		t.Fatalf("answer = %s", rec.Body)
	}
	calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses)
	reqs := f.teamPasses(t)
	if len(reqs) != 1 || !reqs[0].Team || reqs[0].Origin != apptest.TrackerBaseURL || reqs[0].IssueID != 12 ||
		reqs[0].Theme != "dark" || reqs[0].Palette != "nord-dark" {
		t.Fatalf("requests = %+v", reqs)
	}
	if a := calls[0].Actor; a == nil || a.User.ID != staff.ID || a.User.Email != staffEmail || a.Org.ID != f.tenant.ID {
		t.Errorf("actor = %+v", a)
	}

	if rec := f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", staff.ID, f.tenant.ID, "owner",
		map[string]any{"team": true}); rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "view=team") {
		t.Errorf("member pass = %d %s", rec.Code, rec.Body)
	}
	if reqs := f.teamPasses(t); len(reqs) != 2 || reqs[1].Team {
		t.Errorf("the member route asked for the team's view: %+v", reqs)
	}
}

// Nobody but a platform admin in their own session gets the team's view, and
// only on a server that offers it: the tracker is not even asked.
func TestIntegrationTracker_TeamEmbedPassGates(t *testing.T) {
	f, staff := teamFixture(t, true)
	f.fake.SetTeam(staffEmail, "own@test.com")
	if rec := f.asJSON(t, http.MethodPost, teamPassPath, f.owner.ID, f.tenant.ID, "owner", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("an owner who is no platform admin = %d %s", rec.Code, rec.Body)
	}
	other := testutil.SeedTenant(t, f.q, "Acme Org")
	testutil.SeedUserWithRole(t, f.q, other.ID, "acme@test.com", "pw", "owner")
	viewing, err := auth.GenerateImpersonationToken(auth.Session{At: time.Now()}, staff.ID, other.ID, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rec := testutil.DoRequestWithRawToken(t, f.router, http.MethodPost, teamPassPath, map[string]any{}, viewing); rec.Code != http.StatusForbidden {
		t.Errorf("a platform admin viewing an org = %d %s", rec.Code, rec.Body)
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("the tracker got %d calls", n)
	}

	off, offStaff := teamFixture(t, false)
	off.fake.SetTeam(staffEmail)
	if rec := off.asJSON(t, http.MethodPost, teamPassPath, offStaff.ID, off.tenant.ID, "owner", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("a server that does not offer the view = %d %s", rec.Code, rec.Body)
	}
	if n := len(off.fake.Calls()); n != 0 {
		t.Errorf("a server that does not offer the view asked the tracker %d times", n)
	}
}

// The tracker has the last word: its refusal reaches the page with its code,
// so the page can say what to do.
func TestIntegrationTracker_TeamEmbedPassRefusedByTheTracker(t *testing.T) {
	f, staff := teamFixture(t, true)
	rec := f.asJSON(t, http.MethodPost, teamPassPath, staff.ID, f.tenant.ID, "owner", map[string]any{})
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != trackerapi.ErrTeamRefused {
		t.Fatalf("refused team pass = %d %s", rec.Code, rec.Body)
	}
	// The refusal is about this user's team account, not the server's key:
	// the member's pages stay open.
	if rec := f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", staff.ID, f.tenant.ID, "owner", map[string]any{}); rec.Code != http.StatusCreated {
		t.Errorf("member pass after a refused team pass = %d %s", rec.Code, rec.Body)
	}
}

// A tracker that does not know the team's view answers with a pass for the
// member's: the page gets a refusal, never the member's view as the team's.
func TestIntegrationTracker_TeamEmbedPassFromATrackerWithoutTheView(t *testing.T) {
	f, staff := teamFixture(t, true)
	f.fake.IgnoreTeam()
	rec := f.asJSON(t, http.MethodPost, teamPassPath, staff.ID, f.tenant.ID, "owner", map[string]any{})
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != trackerapi.ErrTeamRefused || strings.Contains(rec.Body.String(), "pass=") {
		t.Fatalf("team pass from a tracker without the view = %d %s", rec.Code, rec.Body)
	}
	if reqs := f.teamPasses(t); len(reqs) != 1 || !reqs[0].Team {
		t.Errorf("requests = %+v", reqs)
	}
}

// The app tells its pages whether the server offers the team's view.
func TestIntegrationTracker_ConfigNamesTheTeamView(t *testing.T) {
	for _, on := range []bool{true, false} {
		f, _ := teamFixture(t, on)
		rec := testutil.DoRequestWithRawToken(t, f.router, http.MethodGet, "/api/config", nil, "")
		var cfg struct {
			IssuesTeam *bool `json:"issues_team"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil || cfg.IssuesTeam == nil || *cfg.IssuesTeam != on {
			t.Errorf("team view %v: config = %d %s", on, rec.Code, rec.Body)
		}
	}
}
