package translationmemory_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tmsearch"
	"openloc/internal/translationmemory"

	"github.com/jackc/pgx/v5/pgxpool"
)

// pendingReads is one TM shared by two projects. It holds the confirmed
// entry "Hello world" → "Hallo Welt" (written by project A) and each
// project's pending entry for the same source.
type pendingReads struct {
	q        db.Querier
	pool     *pgxpool.Pool
	router   http.Handler
	tenantID int64
	ownerID  int64
	tm       db.TmCollection
	projects [2]db.Project
	jobs     [2]db.Job
	template db.Template
}

func newPendingReads(t *testing.T) (pendingReads, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	f := pendingReads{q: q, pool: pool}
	tenant := testutil.SeedTenant(t, q, "PendingReadsCo")
	f.tenantID = tenant.ID
	f.ownerID = testutil.SeedUserWithRole(t, q, tenant.ID, "owner@reads.test", "pass", "owner").ID
	f.tm = testutil.SeedTM(t, q, tenant.ID, "Shared TM")
	for i := range f.projects {
		f.projects[i] = testutil.SeedProject(t, q, tenant.ID, fmt.Sprintf("Project %c", 'A'+i), "en", []string{"de"})
		testutil.SeedTMAssignment(t, q, f.projects[i].SettingsProfileID, f.tm.ID, "read_write", 1)
		file := testutil.SeedFile(t, q, f.projects[i].ID, "doc.txt", db.FileFormatTxt)
		f.jobs[i] = testutil.SeedJob(t, q, file.ID, "de")
	}
	f.template = testutil.SeedTemplate(t, q, tenant.ID, "Template")
	testutil.SeedTMAssignment(t, q, f.template.SettingsProfileID, f.tm.ID, "read_write", 1)

	insert := func(target, status string, projectID int64) {
		testutil.Exec(t, pool, `
			INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
			                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
			VALUES ($1, 'en', 'de', 'Hello world', $2, md5('Hello world'), md5($2), '', '', '', $3::tm_entry_status, $4, 'editor')`,
			f.tm.ID, target, status, projectID)
	}
	insert("Hallo Welt", "confirmed", f.projects[0].ID)
	insert("Hallo Welt A", "pending", f.projects[0].ID)
	insert("Hallo Welt B", "pending", f.projects[1].ID)
	// The match panel's fuzzy candidates come from the search index, filled
	// here from the rows above.
	f.router = apptest.NewTestRouterWithTMSearch(pool, nil, apptest.SetupTMSearch(t, pool))
	return f, cleanup
}

func (f pendingReads) get(t *testing.T, path string, want int) *httptest.ResponseRecorder {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", path, nil, f.ownerID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, want)
	return rec
}

// marked lists hits as "target" or "target (pending)", sorted.
func marked[T any](hits []T, target func(T) string, pending func(T) bool) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = target(h)
		if pending(h) {
			out[i] += " (pending)"
		}
	}
	sort.Strings(out)
	return out
}

// The editor's match panel and concordance search offer a project its own
// pending entries, marked, and never another project's. Concordance from a
// template has no project, so it offers confirmed entries only.
func TestIntegrationTMPending_PanelAndConcordanceScopeToTheProject(t *testing.T) {
	f, cleanup := newPendingReads(t)
	defer cleanup()

	type match struct {
		TargetText string `json:"target_text"`
		Pending    bool   `json:"pending"`
	}
	type concordanceHit struct {
		TargetText string `json:"target_text"`
		Status     string `json:"status"`
	}
	for i, own := range []string{"Hallo Welt A (pending)", "Hallo Welt B (pending)"} {
		want := fmt.Sprint([]string{"Hallo Welt", own})

		var panel struct {
			Matches []match `json:"matches"`
		}
		testutil.DecodeJSON(t, f.get(t, fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=%s", f.jobs[i].ID, url.QueryEscape("Hello world")), http.StatusOK), &panel)
		if got := marked(panel.Matches, func(m match) string { return m.TargetText }, func(m match) bool { return m.Pending }); fmt.Sprint(got) != want {
			t.Errorf("project %d match panel = %v, want %v", i, got, want)
		}

		var conc struct {
			TMMatches []concordanceHit `json:"tm_matches"`
		}
		testutil.DecodeJSON(t, f.get(t, fmt.Sprintf("/api/tms/concordance?project_id=%d&q=Hello&source_language=en&target_language=de", f.projects[i].ID), http.StatusOK), &conc)
		if got := marked(conc.TMMatches, func(h concordanceHit) string { return h.TargetText }, func(h concordanceHit) bool { return h.Status == "pending" }); fmt.Sprint(got) != want {
			t.Errorf("project %d concordance = %v, want %v", i, got, want)
		}
	}

	var conc struct {
		TMMatches []concordanceHit `json:"tm_matches"`
	}
	testutil.DecodeJSON(t, f.get(t, fmt.Sprintf("/api/tms/concordance?template_id=%d&q=Hello&source_language=en&target_language=de", f.template.ID), http.StatusOK), &conc)
	if got := marked(conc.TMMatches, func(h concordanceHit) string { return h.TargetText }, func(h concordanceHit) bool { return h.Status == "pending" }); fmt.Sprint(got) != fmt.Sprint([]string{"Hallo Welt"}) {
		t.Errorf("template concordance = %v, want the confirmed entry only", got)
	}
}

// The TM browser lists pending entries next to confirmed ones, each with its
// status and project, and filters by status. The TM's size and its TMX export
// hold the confirmed entries only.
func TestIntegrationTMPending_BrowserListsPendingExportSkipsIt(t *testing.T) {
	f, cleanup := newPendingReads(t)
	defer cleanup()

	type entry struct {
		TargetText  string  `json:"target_text"`
		Status      string  `json:"status"`
		ProjectName *string `json:"project_name"`
	}
	list := func(query string) []string {
		var page struct {
			Data []entry `json:"data"`
		}
		testutil.DecodeJSON(t, f.get(t, fmt.Sprintf("/api/tms/%d/entries%s", f.tm.ID, query), http.StatusOK), &page)
		out := make([]string, len(page.Data))
		for i, e := range page.Data {
			name := "-"
			if e.ProjectName != nil {
				name = *e.ProjectName
			}
			out[i] = fmt.Sprintf("%s/%s/%s", e.Status, name, e.TargetText)
		}
		sort.Strings(out)
		return out
	}
	all := []string{"confirmed/Project A/Hallo Welt", "pending/Project A/Hallo Welt A", "pending/Project B/Hallo Welt B"}
	if got := list(""); fmt.Sprint(got) != fmt.Sprint(all) {
		t.Errorf("entries = %v, want %v", got, all)
	}
	if got := list("?status=pending"); fmt.Sprint(got) != fmt.Sprint(all[1:]) {
		t.Errorf("pending entries = %v, want %v", got, all[1:])
	}
	if got := list("?status=pending&q=Welt"); fmt.Sprint(got) != fmt.Sprint(all[1:]) {
		t.Errorf("pending search hits = %v, want %v", got, all[1:])
	}
	f.get(t, fmt.Sprintf("/api/tms/%d/entries?status=final", f.tm.ID), http.StatusBadRequest)

	var tms struct {
		Data []struct {
			ID           int64 `json:"id"`
			EntryCount   int64 `json:"entry_count"`
			PendingCount int64 `json:"pending_count"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, f.get(t, "/api/tms", http.StatusOK), &tms)
	if len(tms.Data) != 1 || tms.Data[0].EntryCount != 1 || tms.Data[0].PendingCount != 2 {
		t.Errorf("TM list = %+v, want one TM counting its 1 confirmed entry and 2 pending ones", tms.Data)
	}

	tmx := f.get(t, fmt.Sprintf("/api/tms/%d/export", f.tm.ID), http.StatusOK).Body.String()
	if !strings.Contains(tmx, "<seg>Hallo Welt</seg>") || strings.Contains(tmx, "Hallo Welt A") || strings.Contains(tmx, "Hallo Welt B") {
		t.Errorf("TMX export should hold the confirmed entry only:\n%s", tmx)
	}
}

// TMX export takes a status: confirmed entries by default, every entry with
// `all`, pending entries alone with `pending`. Any other value is refused,
// and a choice with nothing in it is a 404.
func TestIntegrationTMPending_ExportByStatus(t *testing.T) {
	f, cleanup := newPendingReads(t)
	defer cleanup()

	targets := func(query string) []string {
		body := f.get(t, fmt.Sprintf("/api/tms/%d/export%s", f.tm.ID, query), http.StatusOK).Body.String()
		var out []string
		for _, want := range []string{"Hallo Welt", "Hallo Welt A", "Hallo Welt B"} {
			if strings.Contains(body, "<seg>"+want+"</seg>") {
				out = append(out, want)
			}
		}
		return out
	}
	for query, want := range map[string][]string{
		"":                  {"Hallo Welt"},
		"?status=confirmed": {"Hallo Welt"},
		"?status=all":       {"Hallo Welt", "Hallo Welt A", "Hallo Welt B"},
		"?status=pending":   {"Hallo Welt A", "Hallo Welt B"},
	} {
		if got := targets(query); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("export%s holds %v, want %v", query, got, want)
		}
	}
	f.get(t, fmt.Sprintf("/api/tms/%d/export?status=final", f.tm.ID), http.StatusBadRequest)

	// A memory whose entries are all confirmed has no pending export.
	other := testutil.SeedTM(t, f.q, f.tenantID, "Confirmed only")
	testutil.SeedTMEntry(t, f.q, other.ID, "en", "de", "Good morning", "Guten Morgen")
	f.get(t, fmt.Sprintf("/api/tms/%d/export?status=pending", other.ID), http.StatusNotFound)
}

// everyEntry is an index that answers every lookup with all the given ids,
// as an index that lags behind a status change, or one built before the
// status field, does.
type everyEntry []int64

func (e everyEntry) Find(_ context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	out := make([][]tmsearch.Hit, len(lookups))
	for i := range out {
		for _, id := range e {
			out[i] = append(out[i], tmsearch.Hit{EntryID: id})
		}
	}
	return out, nil
}

// The read-back keeps the rule even when the index does not: another
// project's pending entry is never a candidate, the own one is, and a lookup
// with no project gets the confirmed entry only.
func TestIntegrationFindCandidates_DropsAnotherProjectsPendingHit(t *testing.T) {
	f, cleanup := newPendingReads(t)
	defer cleanup()
	ctx := context.Background()
	entries, err := f.q.ListTMEntries(ctx, db.ListTMEntriesParams{TmID: f.tm.ID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	find := func(projectID int64) []string {
		got, err := translationmemory.FindCandidates(ctx, f.q, everyEntry(ids), f.tenantID,
			[]translationmemory.CandidateLookup{{TMID: f.tm.ID, SourceLang: "en", TargetLang: "de", Query: "Hello world", ProjectID: projectID}}, 30)
		if err != nil {
			t.Fatal(err)
		}
		return marked(got[0], func(c translationmemory.Candidate) string { return c.TargetText }, func(c translationmemory.Candidate) bool { return c.Status == db.TmEntryStatusPending })
	}
	if got, want := fmt.Sprint(find(f.projects[1].ID)), fmt.Sprint([]string{"Hallo Welt", "Hallo Welt B (pending)"}); got != want {
		t.Errorf("project B's candidates = %v, want %v", got, want)
	}
	if got, want := fmt.Sprint(find(0)), fmt.Sprint([]string{"Hallo Welt"}); got != want {
		t.Errorf("candidates with no project = %v, want %v", got, want)
	}
}

// The status filter combines with the last editor filter in the list, the
// count and the search, the pending-only list included.
func TestIntegrationTMPending_StatusFilterCombinesWithEditor(t *testing.T) {
	f, cleanup := newPendingReads(t)
	defer cleanup()
	const ana = "Ana <ana@test.com>"
	testutil.Exec(t, f.pool, `UPDATE translation_memory SET updated_by = $1
		WHERE tm_id = $2 AND target_text IN ('Hallo Welt', 'Hallo Welt B')`, ana, f.tm.ID)

	cases := []struct{ query, want string }{
		{"?status=pending", "[Hallo Welt A Hallo Welt B] total 2"},
		{"?status=pending&updated_by=" + url.QueryEscape(ana), "[Hallo Welt B] total 1"},
		{"?status=confirmed&updated_by=" + url.QueryEscape(ana), "[Hallo Welt] total 1"},
		{"?status=pending&updated_by=" + url.QueryEscape(ana) + "&q=Welt", "[Hallo Welt B] total 1"},
	}
	for _, c := range cases {
		var page struct {
			Data []struct {
				TargetText string `json:"target_text"`
			} `json:"data"`
			Total int64 `json:"total"`
		}
		testutil.DecodeJSON(t, f.get(t, fmt.Sprintf("/api/tms/%d/entries%s", f.tm.ID, c.query), http.StatusOK), &page)
		got := make([]string, len(page.Data))
		for i, e := range page.Data {
			got[i] = e.TargetText
		}
		sort.Strings(got)
		if s := fmt.Sprintf("%v total %d", got, page.Total); s != c.want {
			t.Errorf("%s: got %s, want %s", c.query, s, c.want)
		}
	}
}
