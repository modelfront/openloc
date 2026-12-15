package qa_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func jobExportPath(j db.Job) string {
	return fmt.Sprintf("/api/jobs/%d/qa-report/export", j.ID)
}

// export posts an export as the owner and returns the page, checking it is an
// HTML download.
func (f *scopeQAFixture) export(t *testing.T, path string) string {
	t.Helper()
	rec := f.do(t, f.owner, "owner", http.MethodPost, path, nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, ".html") {
		t.Errorf("Content-Disposition = %q, want an .html attachment", cd)
	}
	return rec.Body.String()
}

func mustContain(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("report lacks %q", p)
		}
	}
}

func mustNotContain(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(body, p) {
			t.Errorf("report contains %q", p)
		}
	}
}

// The export runs QA before it reads: a problem fixed since the last run is
// gone from the report, and one never checked is in it.
func TestIntegrationQAReportExport_RunsQAFirst(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	f.run(t, nil, f.jobs["A"])
	if n := f.findings(t, f.tr["A:bad"]); n != 1 {
		t.Fatalf("A:bad has %d findings before the fix, want 1", n)
	}
	f.exec(t, `UPDATE translations SET active_text = 'Es gibt 42 Dinge' WHERE id = $1`, f.tr["A:bad"])

	body := f.export(t, jobExportPath(f.jobs["A"]))
	mustNotContain(t, body, `data-status=`)
	mustContain(t, body, "2 segments checked, 2 with no open issues", `data-stat="error">0<`)
	if n := f.findings(t, f.tr["A:bad"]); n != 0 {
		t.Errorf("A:bad has %d findings after the export, want 0: the export did not run QA", n)
	}

	// B was never run; its export finds its problem.
	body = f.export(t, jobExportPath(f.jobs["B"]))
	mustContain(t, body, `data-status="active"`, `data-check="number_consistency"`, `data-stat="error">1<`,
		"2 segments checked, 1 with no open issues")
}

// Each finding says whether it is active or ignored; an ignored one counts as
// ignored and names nobody. A scope export shows the stored findings, one
// section per file, in scope order.
func TestIntegrationQAReportExport_ActiveAndIgnored(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	f.run(t, nil, f.jobs["A"], f.jobs["B"])
	f.exec(t, `UPDATE qa_results SET ignored = true, ignored_by = $2, ignored_at = now() WHERE translation_id = $1`,
		f.tr["A:bad"], f.owner)
	var ownerName string
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT name FROM users WHERE id = $1`, f.owner).Scan(&ownerName); err != nil || ownerName == "" {
		t.Fatalf("owner name = %q, %v: the no-name check needs a name", ownerName, err)
	}

	body := f.export(t, f.path("qa-report/export", f.jobs["A"], f.jobs["B"]))
	// The job export runs QA again; the ignore outlives the run.
	mustContain(t, f.export(t, jobExportPath(f.jobs["A"])), `data-status="ignored"`)
	a, b := strings.Index(body, `data-file="A"`), strings.Index(body, `data-file="B"`)
	if a < 0 || b < 0 || a > b {
		t.Fatalf("file sections at A=%d B=%d, want A before B", a, b)
	}
	mustContain(t, body[a:b], `data-status="ignored"`, ">Ignored<")
	mustNotContain(t, body[a:b], `data-status="active"`)
	mustContain(t, body[b:], `data-status="active"`, ">Active<")
	mustNotContain(t, body[b:], `data-status="ignored"`)
	mustContain(t, body, `data-stat="error">1<`, `data-stat="ignored">1<`, "4 segments checked, 3 with no open issues")
	mustNotContain(t, body, ownerName)
}

// Segment text is escaped, and the page forbids scripts on its own, so a
// report opened from disk runs nothing a segment carries.
func TestIntegrationQAReportExport_EscapesSegmentText(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	f.exec(t, `UPDATE translations SET active_text = '<script>alert(1)</script> Es gibt Dinge' WHERE id = $1`, f.tr["A:bad"])

	body := f.export(t, jobExportPath(f.jobs["A"]))
	mustNotContain(t, body, "<script")
	mustContain(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;", `http-equiv="Content-Security-Policy"`, "default-src 'none'")
}

// The job export has the job routes' gate, and a refused export runs nothing.
// Without a QA profile it answers 409, as Run QA does.
func TestIntegrationQAReportExport_Gates(t *testing.T) {
	f := newScopeQAFixture(t)
	otherUser, otherTenant := testutil.RegisterUser(t, f.q, "qa-export-other")

	rec := f.do(t, f.owner, "owner", http.MethodPost, jobExportPath(f.jobs["A"]), nil)
	testutil.AssertStatus(t, rec, http.StatusConflict)

	f.withProfile(t)
	for _, tc := range []struct {
		name   string
		user   int64
		tenant int64
		role   string
		job    db.Job
		want   int
	}{
		{"another tenant", otherUser, otherTenant, "owner", f.jobs["A"], http.StatusNotFound},
		{"a linguist on a job not theirs", f.linguist.ID, f.tenant, "linguist", f.jobs["B"], http.StatusForbidden},
		{"a linguist's own job", f.linguist.ID, f.tenant, "linguist", f.jobs["A"], http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := testutil.DoRequestWithRole(t, f.router, http.MethodPost, jobExportPath(tc.job), nil, tc.user, tc.tenant, tc.role)
			testutil.AssertStatus(t, rec, tc.want)
		})
	}
	if n := f.findings(t, f.tr["B:bad"]); n != 0 {
		t.Errorf("B:bad has %d findings after refused exports, want 0", n)
	}

	scope := newScopeQAFixture(t)
	rec = scope.do(t, scope.owner, "owner", http.MethodPost, scope.path("qa-report/export", scope.jobs["A"]), nil)
	testutil.AssertStatus(t, rec, http.StatusConflict)

	// A profile with every check off would give an empty report that reads
	// as a clean one: refused on both routes.
	scope.withProfile(t)
	scope.exec(t, `UPDATE qa_rules SET enabled = false`)
	for _, path := range []string{scope.path("qa-report/export", scope.jobs["A"]), jobExportPath(scope.jobs["A"])} {
		rec = scope.do(t, scope.owner, "owner", http.MethodPost, path, nil)
		testutil.AssertStatus(t, rec, http.StatusConflict)
		mustContain(t, rec.Body.String(), qa.ErrNoQARules.Error())
	}
}

// The findings are read a page of segments at a time; every segment is one
// row, and no finding is lost or repeated across pages.
func TestIntegrationQAReportExport_PagesKeepSegmentsWhole(t *testing.T) {
	defer qa.SetReportPageSize(3)()
	f := newScopeQAFixture(t)
	f.withProfile(t)
	f.addRule(t, "whitespace")
	// Five more rows in A, each with a dropped number and a double space.
	for i := 2; i < 7; i++ {
		seg := testutil.SeedSegment(t, f.q, f.jobs["A"].FileID, fmt.Sprintf("Row %d has 5 items", i), int32(i))
		tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
		f.exec(t, `UPDATE translations SET active_text = 'Zeile  hat Dinge' WHERE id = $1`, tr.ID)
	}

	body := f.export(t, jobExportPath(f.jobs["A"]))
	for n := 1; n <= 7; n++ {
		want := 1
		if n == 2 {
			want = 0 // "Nothing numeric" → "Nichts" is clean
		}
		if got := strings.Count(body, fmt.Sprintf(`data-segment="%d"`, n)); got != want {
			t.Errorf("segment %d appears %d times, want %d", n, got, want)
		}
	}
	var stored int
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT count(*) FROM qa_results qr JOIN translations t ON t.id = qr.translation_id
		JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1`, f.jobs["A"].FileID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(body, `data-check=`); got != stored || stored != 11 {
		t.Errorf("report shows %d findings, %d stored, want 11 (1 + 5×2)", got, stored)
	}
}

// A read that fails after the page has started aborts the connection: the
// client sees a failed download, never a cut page that looks finished.
func TestIntegrationQAReportExport_LateErrorAbortsTheDownload(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	router := apptest.NewTestRouter(testutil.FailingPool(t, "ListQAReportRowsPage"))

	var rec *httptest.ResponseRecorder
	recovered := func() (p any) {
		defer func() { p = recover() }()
		rec = testutil.DoRequestWithRole(t, router, http.MethodPost, jobExportPath(f.jobs["A"]), nil, f.owner, f.tenant, "owner")
		return nil
	}()
	if recovered != http.ErrAbortHandler {
		answer := "none"
		if rec != nil {
			answer = fmt.Sprintf("%d with %d bytes", rec.Code, rec.Body.Len())
		}
		t.Fatalf("recovered %v, want http.ErrAbortHandler; the answer was %s", recovered, answer)
	}
}

// cancelOnWrite cancels the request at the page's first byte: the client
// leaves once the download has started.
type cancelOnWrite struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w cancelOnWrite) Write(b []byte) (int, error) {
	w.cancel()
	return w.ResponseRecorder.Write(b)
}

// A client that leaves mid-download ends the response quietly: no abort
// panic (error tracking would report it), and the page stays unfinished.
func TestIntegrationQAReportExport_ClientThatLeftEndsQuietly(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	ctx, cancel := context.WithCancel(testutil.Ctx())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, jobExportPath(f.jobs["A"]), nil).WithContext(ctx)
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(f.owner, f.tenant, "owner"))
	rec := httptest.NewRecorder()

	recovered := func() (p any) {
		defer func() { p = recover() }()
		f.router.ServeHTTP(cancelOnWrite{rec, cancel}, req)
		return nil
	}()
	if recovered != nil {
		t.Fatalf("recovered %v; a client that left must end the response without a panic", recovered)
	}
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.HasPrefix(body, "<!doctype html>") || strings.Contains(body, "</html>") {
		t.Errorf("answer %d with %d bytes, want 200 and a page cut after its head", rec.Code, len(body))
	}
}

// addRule turns on one more check on the fixture's profile, at warning.
func (f *scopeQAFixture) addRule(t *testing.T, checkType string) {
	t.Helper()
	var profileID int64
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT sp.qa_profile_id FROM settings_profiles sp
		JOIN projects p ON p.settings_profile_id = sp.id WHERE p.id = $1`, f.project.ID).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", profileID),
		map[string]any{"check_type": checkType, "enabled": true, "severity": "warning"}, f.owner, f.tenant)
	testutil.AssertStatus(t, rec, http.StatusOK)
}
