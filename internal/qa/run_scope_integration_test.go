package qa_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/testutil"
)

// sentinelCheck is a finding no check writes: a run prunes it from every row
// it checks and leaves it on every row it skips.
const sentinelCheck = "sentinel"

// scopeRow is a translation of the QA scope fixture with the fields the scope
// reads.
type scopeRow struct {
	origin   *string
	match    *int16
	edited   bool
	locked   bool
	status   db.TranslationStatus
	untransl bool
}

// scopeRows covers every scope option once; "draft" is a plain human draft.
func scopeRows() map[string]scopeRow {
	s := func(v string) *string { return &v }
	m := func(v int16) *int16 { return &v }
	draft := db.TranslationStatusNeedsReview
	return map[string]scopeRow{
		"locked":       {locked: true, status: draft},
		"ice":          {origin: s("tm"), match: m(101), status: draft},
		"exact_tm":     {origin: s("tm"), match: m(100), status: draft},
		"fuzzy_tm":     {origin: s("tm"), match: m(85), status: draft},
		"mt":           {origin: s("mt"), status: draft},
		"ape":          {origin: s("ape"), status: draft},
		"mt_edited":    {origin: s("mt"), edited: true, status: draft},
		"file_import":  {origin: s("file_import"), status: draft},
		"human":        {status: draft},
		"confirmed":    {status: db.TranslationStatusApproved},
		"auto_approve": {origin: s("mt"), status: db.TranslationStatusAutoApproved},
		"untranslated": {status: draft, untransl: true},
	}
}

// scopeFixture is a qaScale job with one row per scopeRows entry, each target
// equal to its source (so target_identical_to_source fires) and each holding
// a sentinel finding; the untranslated row has no target.
type scopeFixture struct {
	qaScale
	rows map[string]int64
}

func newScopeFixture(t *testing.T, checks ...string) scopeFixture {
	t.Helper()
	f := scopeFixture{qaScale: newQAScale(t, checks...), rows: map[string]int64{}}
	pos := 0
	names := make([]string, 0)
	for name := range scopeRows() {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		r := scopeRows()[name]
		pos++
		id := f.addSegment(t, pos, "Row "+name, "Row "+name)
		var text *string
		if !r.untransl {
			v := "Row " + name
			text = &v
		}
		f.exec(t, `UPDATE translations SET origin = $2, tm_match_percent = $3, origin_edited = $4,
			locked = $5, status = $6, active_text = $7 WHERE id = $1`,
			id, r.origin, r.match, r.edited, r.locked, string(r.status), text)
		f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, $2, 'info', 'kept')`,
			id, sentinelCheck)
		f.rows[name] = id
	}
	return f
}

// reset puts the fixture back as newScopeFixture left it: each row holds only
// its sentinel finding, and the job has no one-off scope.
func (f scopeFixture) reset(t *testing.T) {
	t.Helper()
	ids := make([]int64, 0, len(f.rows))
	for _, id := range f.rows {
		ids = append(ids, id)
	}
	f.exec(t, `DELETE FROM qa_results WHERE translation_id = ANY($1::bigint[])`, ids)
	f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message)
		SELECT unnest($1::bigint[]), $2, 'info', 'kept'`, ids, sentinelCheck)
	f.exec(t, `UPDATE jobs SET qa_run_scope = NULL WHERE id = $1`, f.jobID)
}

func (f scopeFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// runQA runs QA on the job with body and returns the response data.
func (f scopeFixture) runQA(t *testing.T, body any) map[string]any {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID), body, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	return testutil.DecodeData[map[string]any](t, rec)
}

// hasSentinel reports whether the row still holds its sentinel finding.
func (f scopeFixture) hasSentinel(t *testing.T, id int64) bool {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM qa_results WHERE translation_id = $1 AND check_type = $2`, id, sentinelCheck).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// skipped is the names of the rows the last run did not check: those that
// still hold their sentinel.
func (f scopeFixture) skipped(t *testing.T) []string {
	t.Helper()
	var out []string
	for name, id := range f.rows {
		if f.hasSentinel(t, id) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// reportRows is the translation ids the job's QA report lists findings for.
func (f scopeFixture) reportRows(t *testing.T) map[int64]bool {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d/qa-report", f.jobID), nil, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	rep := testutil.DecodeData[qa.ReportDTO](t, rec)
	out := map[int64]bool{}
	for _, r := range rep.Results {
		out[r.TranslationID] = true
	}
	return out
}

// Each scope option leaves out exactly its rows: they are not checked, keep
// their findings, and the report hides them. A machine text a person edited
// counts as human, APE as MT, auto-approved as confirmed.
func TestIntegrationQARunScope_SkipsRowsByOption(t *testing.T) {
	cases := []struct {
		name  string
		scope map[string]any
		want  []string
	}{
		{"locked", map[string]any{"exclude_locked": true}, []string{"locked"}},
		{"ice", map[string]any{"exclude_origins": []string{"ice"}}, []string{"ice"}},
		{"exact_tm", map[string]any{"exclude_origins": []string{"exact_tm"}}, []string{"exact_tm"}},
		{"fuzzy_tm", map[string]any{"exclude_origins": []string{"fuzzy_tm"}}, []string{"fuzzy_tm"}},
		{"mt", map[string]any{"exclude_origins": []string{"mt"}}, []string{"ape", "auto_approve", "mt"}},
		{"human", map[string]any{"exclude_origins": []string{"human"}},
			[]string{"confirmed", "human", "locked", "mt_edited", "untranslated"}},
		{"file_import", map[string]any{"exclude_origins": []string{"file_import"}}, []string{"file_import"}},
		{"untranslated", map[string]any{"exclude_statuses": []string{"untranslated"}}, []string{"untranslated"}},
		{"draft", map[string]any{"exclude_statuses": []string{"draft"}},
			[]string{"ape", "exact_tm", "file_import", "fuzzy_tm", "human", "ice", "locked", "mt", "mt_edited"}},
		{"confirmed", map[string]any{"exclude_statuses": []string{"confirmed"}}, []string{"auto_approve", "confirmed"}},
		{"default", map[string]any{}, nil},
	}
	// Every row in scope has a finding: an identical target, or none.
	f := newScopeFixture(t, "target_identical_to_source", "empty_target")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f.reset(t)
			res := f.runQA(t, map[string]any{"scope": tc.scope})
			if got := f.skipped(t); !slices.Equal(got, tc.want) {
				t.Fatalf("skipped rows = %v, want %v", got, tc.want)
			}
			if int(res["excluded"].(float64)) != len(tc.want) {
				t.Errorf("excluded = %v, want %d", res["excluded"], len(tc.want))
			}
			shown := f.reportRows(t)
			for name, id := range f.rows {
				if shown[id] == slices.Contains(tc.want, name) {
					t.Errorf("row %s: shown in report = %v, want %v", name, shown[id], !slices.Contains(tc.want, name))
				}
			}
		})
	}
}

// A run in the profile's scope (no override) uses the profile's scope, and a
// run with no enabled rule clears only the rows in scope.
func TestIntegrationQARunScope_ProfileScopeAndNoRules(t *testing.T) {
	f := newScopeFixture(t)
	rec := testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/qa-profiles/%d/scope", f.profileID),
		map[string]any{"exclude_locked": true}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	res := f.runQA(t, nil)
	if res["message"] != "no enabled QA rules" {
		t.Fatalf("want the no-rules answer, got %v", res)
	}
	if got := f.skipped(t); !slices.Equal(got, []string{"locked"}) {
		t.Fatalf("a no-rules run must clear only rows in scope; kept %v", got)
	}
}

// A run on selected rows checks only those inside the job's shown scope: the
// profile's, or the last one-off run's.
func TestIntegrationQARunScope_SelectionKeepsShownScope(t *testing.T) {
	f := newScopeFixture(t, "target_identical_to_source")
	ids := []int64{f.rows["locked"], f.rows["ice"], f.rows["human"]}

	f.runQA(t, map[string]any{"scope": map[string]any{"exclude_origins": []string{"ice"}}})
	f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message)
		SELECT unnest($1::bigint[]), $2, 'info', 'kept' ON CONFLICT DO NOTHING`, ids, sentinelCheck)
	res := f.runQA(t, map[string]any{"translation_ids": ids})
	if res["excluded"].(float64) != 1 || !f.hasSentinel(t, f.rows["ice"]) || f.hasSentinel(t, f.rows["locked"]) {
		t.Fatalf("after a one-off run leaving out ICE, a selection must skip the ICE row only: %v", res)
	}

	rec := testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/qa-profiles/%d/scope", f.profileID),
		map[string]any{"exclude_locked": true}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	f.runQA(t, nil)
	f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message)
		SELECT unnest($1::bigint[]), $2, 'info', 'kept' ON CONFLICT DO NOTHING`, ids, sentinelCheck)
	res = f.runQA(t, map[string]any{"translation_ids": ids})
	if res["excluded"].(float64) != 1 || !f.hasSentinel(t, f.rows["locked"]) || f.hasSentinel(t, f.rows["ice"]) {
		t.Fatalf("in the profile's scope, a selection must skip the locked row only: %v", res)
	}
}

// An ignored finding on a row a run leaves out survives that run and is still
// ignored when a later run brings the row back into scope.
func TestIntegrationQARunScope_IgnoreSurvivesScopeRoundTrip(t *testing.T) {
	f := newScopeFixture(t, "target_identical_to_source")
	id := f.rows["locked"]
	f.runQA(t, nil)
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/qa/target_identical_to_source/ignore", id),
		nil, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	f.runQA(t, map[string]any{"scope": map[string]any{"exclude_locked": true}})
	if f.reportRows(t)[id] {
		t.Fatal("the locked row is out of scope: its findings must be hidden")
	}
	f.runQA(t, nil)
	var ignored bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT ignored FROM qa_results WHERE translation_id = $1 AND check_type = 'target_identical_to_source'`, id).Scan(&ignored); err != nil {
		t.Fatalf("finding of the round-tripped row: %v", err)
	}
	if !ignored {
		t.Fatal("the ignore must survive a run that left the row out")
	}
	if !f.reportRows(t)[id] {
		t.Fatal("back in scope, the row's finding must show again")
	}
}

// The consistency check compares a row in scope with rows of the same source
// that the scope leaves out.
func TestIntegrationQARunScope_ConsistencyReadsExcludedRows(t *testing.T) {
	f := newQAScale(t, "consistency")
	ctx := context.Background()
	inScope := f.addSegment(t, 1, "Save", "Speichern")
	locked := f.addSegment(t, 2, "Save", "Sichern")
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET locked = true WHERE id = $1`, locked); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID),
		map[string]any{"scope": map[string]any{"exclude_locked": true}}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := f.findings(t)
	want := fmt.Sprintf("%d|consistency|", inScope)
	if len(got) != 1 || !strings.HasPrefix(got[0], want) || !strings.Contains(got[0], "Sichern") {
		t.Fatalf("want one consistency finding on the row in scope quoting the locked row, got %v", got)
	}
}

// Confirm-time QA ignores the scope: an Error still blocks confirming a row
// the profile's scope leaves out.
func TestIntegrationQARunScope_ConfirmIgnoresScope(t *testing.T) {
	f := newQAScale(t)
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", f.profileID),
		map[string]any{"check_type": "number_consistency", "enabled": true, "severity": "error"}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/qa-profiles/%d/scope", f.profileID),
		map[string]any{"exclude_origins": []string{"human"}, "exclude_statuses": []string{"draft"}}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	id := f.addSegment(t, 1, "There are 42 items", "Es gibt Dinge")

	rec = testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, id),
		map[string]any{"human_text": "Es gibt Dinge", "editing_time_ms": 0}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusUnprocessableEntity)
}

// The editor's multi-file run takes the one-off scope too.
func TestIntegrationQARunScope_EditorRunOverride(t *testing.T) {
	f := newScopeQAFixture(t)
	f.withProfile(t)
	f.exec(t, `UPDATE translations SET locked = true WHERE id = $1`, f.tr["A:bad"])
	res := f.run(t, map[string]any{"scope": map[string]any{"exclude_locked": true}}, f.jobs["A"], f.jobs["B"])
	want := []qa.ScopeRunJob{
		{JobID: f.jobs["A"].ID, Outcome: qa.ScopeRunDone, Issues: 0, Excluded: 1},
		{JobID: f.jobs["B"].ID, Outcome: qa.ScopeRunDone, Issues: 1, Excluded: 0},
	}
	if !slices.Equal(res, want) {
		t.Fatalf("run = %+v, want %+v", res, want)
	}
	rec := f.do(t, f.owner, "owner", http.MethodPost, f.path("run-qa", f.jobs["A"]),
		map[string]any{"scope": map[string]any{"exclude_origins": []string{"nope"}}})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// A profile's scope is read, written, exported and imported; bad input is
// refused and another tenant cannot touch it.
func TestIntegrationQAProfileScope_API(t *testing.T) {
	f := newQAScale(t)
	path := fmt.Sprintf("/api/qa-profiles/%d", f.profileID)
	type profile struct {
		Scope qa.Scope `json:"scope"`
	}
	getScope := func(t *testing.T) qa.Scope {
		t.Helper()
		rec := testutil.DoRequest(t, f.router, "GET", path, nil, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		return testutil.DecodeData[struct {
			Profile profile `json:"profile"`
		}](t, rec).Profile.Scope
	}

	t.Run("DefaultIsEverything", func(t *testing.T) {
		if sc := getScope(t); !sc.IsDefault() {
			t.Fatalf("new profile scope = %+v, want the default", sc)
		}
	})

	t.Run("PutNormalizes", func(t *testing.T) {
		rec := testutil.DoRequest(t, f.router, "PUT", path+"/scope", map[string]any{
			"exclude_locked": true, "exclude_origins": []string{"mt", "ice", "mt"}, "exclude_statuses": []string{"untranslated"},
		}, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		sc := getScope(t)
		if !sc.ExcludeLocked || !slices.Equal(sc.ExcludeOrigins, []string{"ice", "mt"}) ||
			!slices.Equal(sc.ExcludeStatuses, []string{"untranslated"}) {
			t.Fatalf("stored scope = %+v", sc)
		}
	})

	t.Run("PatchWithoutScopeKeepsIt", func(t *testing.T) {
		rec := testutil.DoRequest(t, f.router, "PATCH", path, map[string]any{"name": "Renamed"}, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if sc := getScope(t); !sc.ExcludeLocked {
			t.Fatalf("a rename must keep the scope, got %+v", sc)
		}
	})

	t.Run("BadInputRefused", func(t *testing.T) {
		for _, body := range []any{
			map[string]any{"exclude_origins": []string{"robot"}},
			map[string]any{"exclude_statuses": []string{"untranslated", "draft", "confirmed"}},
			map[string]any{"exclude_origins": []string{"ice", "exact_tm", "fuzzy_tm", "mt", "human", "file_import"}},
			map[string]any{"exclude_locked": "yes"},
		} {
			rec := testutil.DoRequest(t, f.router, "PUT", path+"/scope", body, f.userID, f.tenantID)
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
		}
		rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID), map[string]any{
			"translation_ids": []int64{1}, "scope": map[string]any{"exclude_locked": true},
		}, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if sc := getScope(t); !sc.ExcludeLocked || len(sc.ExcludeOrigins) != 2 {
			t.Fatalf("refused input must not change the scope, got %+v", sc)
		}
	})

	t.Run("ExportImportCarriesScope", func(t *testing.T) {
		rec := testutil.DoRequest(t, f.router, "GET", path+"/export", nil, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), `"exclude_locked": true`) {
			t.Fatalf("export must carry the scope: %s", rec.Body.String())
		}
		rec = testutil.DoRequest(t, f.router, "POST", "/api/qa-profiles/import", json.RawMessage(rec.Body.Bytes()), f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		imported := testutil.DecodeData[struct {
			ID    int64    `json:"id"`
			Scope qa.Scope `json:"scope"`
		}](t, rec)
		if !imported.Scope.ExcludeLocked || !slices.Equal(imported.Scope.ExcludeOrigins, []string{"ice", "mt"}) {
			t.Fatalf("imported scope = %+v", imported.Scope)
		}
	})

	t.Run("OtherTenantCannotWrite", func(t *testing.T) {
		otherUser, otherTenant := testutil.RegisterUser(t, f.q, "qascope-other")
		rec := testutil.DoRequest(t, f.router, "PUT", path+"/scope", map[string]any{}, otherUser, otherTenant)
		testutil.AssertStatus(t, rec, http.StatusNotFound)
		if sc := getScope(t); !sc.ExcludeLocked {
			t.Fatalf("another tenant reset the scope: %+v", sc)
		}
	})
}

// The HTML report names the scope and how many rows it left out.
func TestIntegrationQARunScope_HTMLReportStatesScope(t *testing.T) {
	f := newScopeFixture(t, "target_identical_to_source")
	rec := testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/qa-profiles/%d/scope", f.profileID),
		map[string]any{"exclude_locked": true, "exclude_origins": []string{"ice"}}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/qa-report/export", f.jobID), nil, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	for _, want := range []string{
		"All segments except locked, ICE",
		fmt.Sprintf("%d segments checked, ", len(f.rows)-2),
		`2 excluded by scope (locked, ICE)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("report lacks %q", want)
		}
	}
}
