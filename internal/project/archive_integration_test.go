package project_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// archiveResp is the project the archive and unarchive routes answer with.
type archiveResp struct {
	Data struct {
		ID         int64   `json:"id"`
		Status     string  `json:"status"`
		ArchivedAt *string `json:"archived_at"`
	} `json:"data"`
}

// archiveState is a project's archive stamp and status as stored.
type archiveState struct {
	ArchivedAt *time.Time
	Status     string
}

func (s archiveState) same(o archiveState) bool {
	if (s.ArchivedAt == nil) != (o.ArchivedAt == nil) || s.Status != o.Status {
		return false
	}
	return s.ArchivedAt == nil || s.ArchivedAt.Equal(*o.ArchivedAt)
}

func readArchiveState(t *testing.T, pool *pgxpool.Pool, projectID int64) archiveState {
	t.Helper()
	var s archiveState
	if err := pool.QueryRow(context.Background(),
		`SELECT archived_at, status::text FROM projects WHERE id = $1`, projectID).Scan(&s.ArchivedAt, &s.Status); err != nil {
		t.Fatalf("read project %d: %v", projectID, err)
	}
	return s
}

// archiveEvent is one project.archived or project.unarchived event.
type archiveEvent struct {
	Type    string
	ActorID int64
	Status  string
}

// readArchiveEvents lists the project's archive and unarchive events, oldest
// first.
func readArchiveEvents(t *testing.T, pool *pgxpool.Pool, projectID int64) []archiveEvent {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT event_type, coalesce(actor_id, 0), coalesce(details->>'status', '') FROM project_events
		WHERE project_id = $1 AND event_type IN ('project.archived', 'project.unarchived') ORDER BY id`, projectID)
	if err != nil {
		t.Fatalf("read events of project %d: %v", projectID, err)
	}
	defer rows.Close()
	out := []archiveEvent{}
	for rows.Next() {
		var e archiveEvent
		if err := rows.Scan(&e.Type, &e.ActorID, &e.Status); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func mustExecArchive(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// setArchived calls POST /api/projects/{id}/archive or /unarchive.
func setArchived(t *testing.T, router http.Handler, verb string, projectID, userID, tenantID int64) *archiveResp {
	t.Helper()
	rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/%s", projectID, verb), nil, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out archiveResp
	testutil.DecodeJSON(t, rec, &out)
	return &out
}

// An owner and a project manager archive and unarchive a project. Archiving
// stamps archived_at and keeps the status; unarchiving clears the stamp and
// the project has its status again. Each change records one event; a repeat
// call changes and records nothing.
func TestIntegrationProjectArchive_ArchiveAndUnarchive(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")

	for _, role := range []string{"owner", "project_manager"} {
		t.Run(role, func(t *testing.T) {
			user := testutil.SeedUserWithRole(t, q, tenant.ID, role+"@test.com", "pass", role)
			// On hold, not the default status, so a reset to in_progress shows.
			p := testutil.SeedProject(t, q, tenant.ID, "Archived by "+role, "en", []string{"de"})
			mustExecArchive(t, pool, `UPDATE projects SET status = 'on_hold' WHERE id = $1`, p.ID)
			archived := archiveEvent{Type: "project.archived", ActorID: user.ID, Status: "on_hold"}
			unarchived := archiveEvent{Type: "project.unarchived", ActorID: user.ID, Status: "on_hold"}

			got := setArchived(t, router, "archive", p.ID, user.ID, tenant.ID)
			if got.Data.ArchivedAt == nil || got.Data.Status != "on_hold" {
				t.Fatalf("archive answered archived_at=%v status=%q, want a stamp and on_hold", got.Data.ArchivedAt, got.Data.Status)
			}
			stored := readArchiveState(t, pool, p.ID)
			if stored.ArchivedAt == nil || stored.Status != "on_hold" {
				t.Fatalf("after archive: stored %+v, want a stamp and on_hold", stored)
			}
			if ev := readArchiveEvents(t, pool, p.ID); !slices.Equal(ev, []archiveEvent{archived}) {
				t.Fatalf("after archive: events %+v, want %+v", ev, []archiveEvent{archived})
			}

			again := setArchived(t, router, "archive", p.ID, user.ID, tenant.ID)
			if again.Data.ArchivedAt == nil || *again.Data.ArchivedAt != *got.Data.ArchivedAt {
				t.Errorf("second archive answered archived_at=%v, want the first stamp %s", again.Data.ArchivedAt, *got.Data.ArchivedAt)
			}
			if s := readArchiveState(t, pool, p.ID); !s.same(stored) {
				t.Errorf("second archive changed the project: %+v, want %+v", s, stored)
			}
			if ev := readArchiveEvents(t, pool, p.ID); !slices.Equal(ev, []archiveEvent{archived}) {
				t.Errorf("second archive: events %+v, want only the first", ev)
			}

			back := setArchived(t, router, "unarchive", p.ID, user.ID, tenant.ID)
			if back.Data.ArchivedAt != nil || back.Data.Status != "on_hold" {
				t.Fatalf("unarchive answered archived_at=%v status=%q, want no stamp and on_hold", back.Data.ArchivedAt, back.Data.Status)
			}
			if s := readArchiveState(t, pool, p.ID); s.ArchivedAt != nil || s.Status != "on_hold" {
				t.Fatalf("after unarchive: stored %+v, want no stamp and on_hold", s)
			}
			want := []archiveEvent{archived, unarchived}
			if ev := readArchiveEvents(t, pool, p.ID); !slices.Equal(ev, want) {
				t.Fatalf("after unarchive: events %+v, want %+v", ev, want)
			}

			setArchived(t, router, "unarchive", p.ID, user.ID, tenant.ID)
			if s := readArchiveState(t, pool, p.ID); s.ArchivedAt != nil || s.Status != "on_hold" {
				t.Errorf("second unarchive: stored %+v, want no stamp and on_hold", s)
			}
			if ev := readArchiveEvents(t, pool, p.ID); !slices.Equal(ev, want) {
				t.Errorf("second unarchive: events %+v, want %+v", ev, want)
			}
		})
	}
}

// A linguist and a customer may neither archive nor unarchive (403); another
// tenant's project and an unknown id are 404; a draft is 409. None of them
// changes the project or records an event.
func TestIntegrationProjectArchive_Refusals(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "linguist@test.com", "pass", "linguist")
	customer := testutil.SeedUserWithRole(t, q, tenant.ID, "customer@test.com", "pass", "requester")
	other := testutil.SeedTenant(t, q, "OtherCorp")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "other@test.com", "pass", "owner")

	active := testutil.SeedProject(t, q, tenant.ID, "Active", "en", []string{"de"})
	archived := testutil.SeedProject(t, q, tenant.ID, "Archived", "en", []string{"de"})
	setArchived(t, router, "archive", archived.ID, owner.ID, tenant.ID)
	draft := testutil.SeedProject(t, q, tenant.ID, "Draft", "en", []string{"de"})
	mustExecArchive(t, pool, `UPDATE projects SET status = 'draft' WHERE id = $1`, draft.ID)
	unknown := draft.ID + 1000

	type call struct {
		name      string
		userID    int64
		tenantID  int64
		verb      string
		projectID int64
		want      int
	}
	calls := []call{
		{"linguist archives", linguist.ID, tenant.ID, "archive", active.ID, http.StatusForbidden},
		{"linguist unarchives", linguist.ID, tenant.ID, "unarchive", archived.ID, http.StatusForbidden},
		{"customer archives", customer.ID, tenant.ID, "archive", active.ID, http.StatusForbidden},
		{"customer unarchives", customer.ID, tenant.ID, "unarchive", archived.ID, http.StatusForbidden},
		{"other tenant archives", otherOwner.ID, other.ID, "archive", active.ID, http.StatusNotFound},
		{"other tenant unarchives", otherOwner.ID, other.ID, "unarchive", archived.ID, http.StatusNotFound},
		{"unknown project", owner.ID, tenant.ID, "archive", unknown, http.StatusNotFound},
		{"draft", owner.ID, tenant.ID, "archive", draft.ID, http.StatusConflict},
	}
	for _, c := range calls {
		var before archiveState
		if c.projectID != unknown {
			before = readArchiveState(t, pool, c.projectID)
		}
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/%s", c.projectID, c.verb), nil, c.userID, c.tenantID)
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (body=%s)", c.name, rec.Code, c.want, rec.Body.String())
		}
		if c.projectID != unknown {
			if after := readArchiveState(t, pool, c.projectID); !after.same(before) {
				t.Errorf("%s: project changed from %+v to %+v", c.name, before, after)
			}
		}
	}

	if ev := readArchiveEvents(t, pool, active.ID); len(ev) != 0 {
		t.Errorf("active project: events %+v, want none", ev)
	}
	if ev := readArchiveEvents(t, pool, archived.ID); len(ev) != 1 {
		t.Errorf("archived project: events %+v, want only the owner's archive", ev)
	}
	if ev := readArchiveEvents(t, pool, draft.ID); len(ev) != 0 {
		t.Errorf("draft: events %+v, want none", ev)
	}
}

// Automation queued or running on one of the project's jobs makes archive
// wait (409). A run untouched for 30 minutes, a run at its last step, a
// failed job, and a running job of another project do not.
func TestIntegrationProjectArchive_WaitsForRunningAutomation(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")

	cases := []struct {
		name, status, step, age string
		archives                bool
	}{
		{"queued", "queued", "", "0", false},
		{"running MT", "in_progress", "mt", "0", false},
		{"run of a dead pod", "in_progress", "mt", "31 minutes", true},
		{"run at its last step", "in_progress", "mt_complete", "0", true},
		{"failed", "failed", "mt", "0", true},
	}
	// Every project gets its job first, so the running jobs of the first
	// cases exist while the others archive.
	projects := make([]int64, len(cases))
	for i, c := range cases {
		p := testutil.SeedProject(t, q, tenant.ID, c.name, "en", []string{"de", "fr"})
		file := testutil.SeedFile(t, q, p.ID, "a.txt", "txt")
		testutil.SeedJob(t, q, file.ID, "de")
		job := testutil.SeedJob(t, q, file.ID, "fr")
		mustExecArchive(t, pool, `UPDATE jobs SET status = $2, current_step = $3, updated_at = now() - $4::interval WHERE id = $1`,
			job.ID, c.status, c.step, c.age)
		projects[i] = p.ID
	}

	for i, c := range cases {
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/archive", projects[i]), nil, owner.ID, tenant.ID)
		state := readArchiveState(t, pool, projects[i])
		events := readArchiveEvents(t, pool, projects[i])
		if c.archives {
			if rec.Code != http.StatusOK || state.ArchivedAt == nil || len(events) != 1 {
				t.Errorf("%s: got %d, archived_at=%v, %d events; want 200, a stamp and one event (body=%s)",
					c.name, rec.Code, state.ArchivedAt, len(events), rec.Body.String())
			}
			continue
		}
		if rec.Code != http.StatusConflict || state.ArchivedAt != nil || len(events) != 0 {
			t.Errorf("%s: got %d, archived_at=%v, %d events; want 409, no stamp and no event (body=%s)",
				c.name, rec.Code, state.ArchivedAt, len(events), rec.Body.String())
		}
	}
}

// The project list shows only projects not archived by default and for a
// status filter; ?status=archived shows only the archived ones, whatever
// their status. Another tenant's archived project never shows.
func TestIntegrationProjectArchive_List(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	other := testutil.SeedTenant(t, q, "OtherCorp")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "other@test.com", "pass", "owner")

	project := func(tenantID, userID int64, name, status string, archive bool) {
		t.Helper()
		p := testutil.SeedProject(t, q, tenantID, name, "en", []string{"de"})
		mustExecArchive(t, pool, `UPDATE projects SET status = $2 WHERE id = $1`, p.ID, status)
		if archive {
			setArchived(t, router, "archive", p.ID, userID, tenantID)
		}
	}
	project(tenant.ID, owner.ID, "Open", "in_progress", false)
	project(tenant.ID, owner.ID, "Done", "completed", false)
	project(tenant.ID, owner.ID, "Open archived", "in_progress", true)
	project(tenant.ID, owner.ID, "Done archived", "completed", true)
	project(other.ID, otherOwner.ID, "Other archived", "in_progress", true)
	project(other.ID, otherOwner.ID, "Other open", "in_progress", false)

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"Done", "Open"}},
		{"?status=archived", []string{"Done archived", "Open archived"}},
		{"?status=in_progress", []string{"Open"}},
		{"?status=completed", []string{"Done"}},
		{"?status=on_hold", []string{}},
	} {
		rec := testutil.DoRequest(t, router, "GET", "/api/projects"+tc.query, nil, owner.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var page listResp
		testutil.DecodeJSON(t, rec, &page)
		got := []string{}
		for _, p := range page.Data {
			got = append(got, p.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("GET /api/projects%s: got %v, want %v", tc.query, got, tc.want)
		}
	}
}
