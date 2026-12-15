package analysis_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"openloc/internal/analysis"
	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/settings"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// storedFuzzyBands decodes the fuzzy bands a breakdown row stores.
func storedFuzzyBands(t *testing.T, row db.JobAnalysis) []analysisbands.Band {
	t.Helper()
	bands, err := analysisbands.Of(row)
	if err != nil {
		t.Fatal(err)
	}
	return bands
}

// setOrgBands stores an organization's analysis bands.
func setOrgBands(ctx context.Context, q db.Querier, tenantID int64, s analysisbands.Setup) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return q.UpdateTenantSettings(ctx, db.UpdateTenantSettingsParams{ID: tenantID, AnalysisBands: raw})
}

// withCuts is the default setup with fuzzy bands starting at cuts, each at 50%.
func withCuts(cuts ...int32) analysisbands.Setup {
	s := analysisbands.DefaultSetup
	s.Fuzzy = nil
	for _, c := range cuts {
		s.Fuzzy = append(s.Fuzzy, analysisbands.FuzzyWeight{Min: c, WeightPct: 50})
	}
	return s
}

// bandsFixture is a project with one job whose TM matches fall at 99, 92,
// 85, 72 and 64 percent, one segment of 5 words each.
type bandsFixture struct {
	tenantID, projectID, profileID, jobID int64
}

func seedBandsFixture(t *testing.T, ctx context.Context, q db.Querier, exec func(string, ...any) error, name string) bandsFixture {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, name)
	project := testutil.SeedProject(t, q, tenant.ID, name+"-project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, name+".txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	for i, pct := range []int16{99, 92, 85, 72, 64} {
		seg := testutil.SeedSegment(t, q, file.ID, fmt.Sprintf("segment number %d of five", i), int32(i))
		if err := exec(`UPDATE segments SET word_count = 5 WHERE id = $1`, seg.ID); err != nil {
			t.Fatalf("set word_count: %v", err)
		}
		if err := exec(`INSERT INTO translations (segment_id, target_language, status, origin, tm_match_percent)
			VALUES ($1, 'de', 'needs_review', 'tm', $2)`, seg.ID, pct); err != nil {
			t.Fatalf("seed translation: %v", err)
		}
	}
	return bandsFixture{tenantID: tenant.ID, projectID: project.ID, profileID: project.SettingsProfileID, jobID: job.ID}
}

// runAnalysis runs a new analysis of the fixture's job and returns its row.
func (f bandsFixture) runAnalysis(t *testing.T, ctx context.Context, svc *analysis.Service, q db.Querier, queryRow func(string, ...any) (int64, error)) (int64, db.JobAnalysis) {
	t.Helper()
	id, err := queryRow(`INSERT INTO analyses (tenant_id, project_id, name, source_language, job_ids)
		VALUES ($1, $2, 'bands', 'en', ARRAY[$3::bigint]) RETURNING id`, f.tenantID, f.projectID, f.jobID)
	if err != nil {
		t.Fatalf("seed analysis: %v", err)
	}
	if err := svc.Run(ctx, id, f.tenantID); err != nil {
		t.Fatalf("worker Run: %v", err)
	}
	rows, err := q.ListJobAnalysisByAnalysis(ctx, id)
	if err != nil || len(rows) != 1 {
		t.Fatalf("breakdowns: %v, %d rows", err, len(rows))
	}
	return id, rows[0]
}

// wantBands checks each fuzzy band's range and segment count, highest first.
func wantBands(t *testing.T, label string, got []analysisbands.Band, want [][3]int32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: want %d fuzzy bands, got %+v", label, len(want), got)
	}
	for i, w := range want {
		if got[i].Min != w[0] || got[i].Max != w[1] || got[i].Segments != w[2] || got[i].Words != 5*w[2] {
			t.Errorf("%s band %d: want %d–%d%% with %d segments, got %+v", label, i, w[0], w[1], w[2], got[i])
		}
	}
}

// A project follows its organization's bands until it sets its own; every
// saved analysis keeps the bands it ran with.
func TestAnalysisWorker_ConfiguredFuzzyBands(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) error { _, err := pool.Exec(ctx, sql, args...); return err }
	queryRow := func(sql string, args ...any) (int64, error) {
		var id int64
		err := pool.QueryRow(ctx, sql, args...).Scan(&id)
		return id, err
	}
	f := seedBandsFixture(t, ctx, q, exec, "ana-cfg-bands")
	svc := newService(pool, q)

	// The organization groups fuzzy matches as 90–99% and 70–89%; the
	// project follows. 64% is below the lowest cut: New.
	if err := setOrgBands(ctx, q, f.tenantID, withCuts(90, 70)); err != nil {
		t.Fatal(err)
	}
	firstID, first := f.runAnalysis(t, ctx, svc, q, queryRow)
	wantBands(t, "org bands", storedFuzzyBands(t, first), [][3]int32{{90, 99, 2}, {70, 89, 2}})
	if first.NewSegments != 1 {
		t.Errorf("org bands: want 1 new segment (64%%), got %d", first.NewSegments)
	}

	// The project sets its own bands; a change of the organization's no
	// longer reaches it.
	if err := setOwnBands(ctx, q, f.profileID, withCuts(95, 60)); err != nil {
		t.Fatal(err)
	}
	if err := setOrgBands(ctx, q, f.tenantID, withCuts(80)); err != nil {
		t.Fatal(err)
	}
	_, second := f.runAnalysis(t, ctx, svc, q, queryRow)
	wantBands(t, "project bands", storedFuzzyBands(t, second), [][3]int32{{95, 99, 1}, {60, 94, 4}})
	if second.NewSegments != 0 {
		t.Errorf("project bands: want no new segment, got %d", second.NewSegments)
	}

	// The first analysis still reads with the bands it ran with.
	rows, err := q.ListJobAnalysisByAnalysis(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	wantBands(t, "first analysis later", storedFuzzyBands(t, rows[0]), [][3]int32{{90, 99, 2}, {70, 89, 2}})
}

// The editor's live leverage uses the same bands as a new saved analysis.
func TestLoadJobLeverage_ProjectBands(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) error { _, err := pool.Exec(ctx, sql, args...); return err }
	f := seedBandsFixture(t, ctx, q, exec, "ana-lev-bands")
	if err := setOwnBands(ctx, q, f.profileID, withCuts(92, 70)); err != nil {
		t.Fatal(err)
	}

	lev, err := analysis.LoadJobLeverage(ctx, q, f.tenantID, f.projectID, f.jobID, "de")
	if err != nil {
		t.Fatal(err)
	}
	if len(lev.Fuzzy) != 2 || lev.Fuzzy[0].Min != 92 || lev.Fuzzy[0].Max != 99 || lev.Fuzzy[1].Min != 70 || lev.Fuzzy[1].Max != 91 {
		t.Fatalf("fuzzy bands: want 92–99%% and 70–91%%, got %+v", lev.Fuzzy)
	}
	if lev.Fuzzy[0].Segments != 2 || lev.Fuzzy[0].SegmentsNeedsReview != 2 || lev.Fuzzy[1].Segments != 2 {
		t.Errorf("fuzzy totals: want 2 and 2 segments, got %+v", lev.Fuzzy)
	}
	if lev.New.Segments != 1 {
		t.Errorf("new: want 1 segment (64%%), got %d", lev.New.Segments)
	}
}

// The live leverage reads the bands of the caller's own project only: another
// organization's job is not found, and its project's bands are not read.
func TestJobLeverage_OtherTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) error { _, err := pool.Exec(ctx, sql, args...); return err }
	f := seedBandsFixture(t, ctx, q, exec, "ana-lev-owner")
	other := testutil.SeedTenant(t, q, "ana-lev-other")
	stranger := testutil.SeedUser(t, q, other.ID, "stranger@ana-lev.test", "pass")
	router := apptest.NewTestRouter(pool)

	rec := testutil.DoRequest(t, router, http.MethodGet, fmt.Sprintf("/api/jobs/%d/leverage", f.jobID), nil, stranger.ID, other.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	if _, err := analysis.LoadJobLeverage(ctx, q, other.ID, f.projectID, f.jobID, "de"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("LoadJobLeverage for another tenant's project: err = %v, want no rows", err)
	}
}

// A saved analysis stores the weights it ran with and its weighted words: a
// band's words at its weight. The QE approved weight is not applied: the
// words QE approved in New count at New's weight. A later change of the
// weights leaves it as it was.
func TestAnalysisWorker_StoresWeights(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) error { _, err := pool.Exec(ctx, sql, args...); return err }
	queryRow := func(sql string, args ...any) (int64, error) {
		var id int64
		err := pool.QueryRow(ctx, sql, args...).Scan(&id)
		return id, err
	}
	f := seedBandsFixture(t, ctx, q, exec, "ana-weights")
	// More segments: a 100% match of 10 words, 5 words of MT that QE
	// approved, a 101% match of 10 words, and a repeat of the 99% segment.
	for i, tr := range []struct {
		source, status, origin string
		pct                    *int16
		words                  int
	}{
		{"extra segment 0", "needs_review", "tm", ptr.To(int16(100)), 10},
		{"extra segment 1", "auto_approved", "mt", nil, 5},
		{"extra segment 2", "needs_review", "tm", ptr.To(int16(101)), 10},
		{"segment number 0 of five", "needs_review", "tm", ptr.To(int16(99)), 5},
	} {
		var fileID int64
		if err := pool.QueryRow(ctx, `SELECT file_id FROM jobs WHERE id = $1`, f.jobID).Scan(&fileID); err != nil {
			t.Fatal(err)
		}
		seg := testutil.SeedSegment(t, q, fileID, tr.source, int32(10+i))
		if err := exec(`UPDATE segments SET word_count = $2 WHERE id = $1`, seg.ID, tr.words); err != nil {
			t.Fatal(err)
		}
		if err := exec(`INSERT INTO translations (segment_id, target_language, status, origin, tm_match_percent)
			VALUES ($1, 'de', $2, $3, $4)`, seg.ID, tr.status, tr.origin, tr.pct); err != nil {
			t.Fatal(err)
		}
	}
	org := analysisbands.Setup{
		Repetitions: 60, TM101: 20, TM100: 30,
		Fuzzy: []analysisbands.FuzzyWeight{{Min: 90, WeightPct: 40}, {Min: 70, WeightPct: 60}},
		New:   100, QE: 20,
	}
	if err := setOrgBands(ctx, q, f.tenantID, org); err != nil {
		t.Fatal(err)
	}
	svc := newService(pool, q)
	firstID, first := f.runAnalysis(t, ctx, svc, q, queryRow)

	check := func(label string, row db.JobAnalysis) {
		t.Helper()
		bands := storedFuzzyBands(t, row)
		// 99% + 92% = 10 words at 40%; 85% + 72% = 10 words at 60%.
		if bands[0].WeightPct != 40 || bands[0].WeightedWords != 4 || bands[1].WeightPct != 60 || bands[1].WeightedWords != 6 {
			t.Errorf("%s fuzzy: want 4 words at 40%% and 6 at 60%%, got %+v", label, bands)
		}
		// 10 words at 30%.
		if row.Tm100WeightedWords != 3 {
			t.Errorf("%s 100%%: want 3 weighted words, got %d", label, row.Tm100WeightedWords)
		}
		// 101%: 10 words at 20%; Repetitions: 5 words at 60%. Each other
		// fixed weight gives these words another number.
		if row.Tm101WeightedWords != 2 || row.RepetitionsWords != 5 || row.RepetitionsWeightedWords != 3 {
			t.Errorf("%s 101%%/repetitions: want 2 and 3 (of 5 words) weighted words, got %d and %d (of %d)",
				label, row.Tm101WeightedWords, row.RepetitionsWeightedWords, row.RepetitionsWords)
		}
		// New: the 64% match (5 words) and 5 QE-approved words, all at New's
		// 100%; the QE approved weight (20%) would give 6 and 1.
		if row.NewWords != 10 || row.NewWeightedWords != 10 || row.NewWeightedWordsAutoApproved != 5 {
			t.Errorf("%s new: want 10 words, 10 weighted, 5 of them QE approved; got %d, %d, %d",
				label, row.NewWords, row.NewWeightedWords, row.NewWeightedWordsAutoApproved)
		}
	}
	check("first run", first)
	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT analysis_bands FROM analyses WHERE id = $1`, firstID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got, err := analysisbands.Parse(stored); err != nil || !reflect.DeepEqual(got, org) {
		t.Errorf("stored setup: %+v (%v), want %+v", got, err, org)
	}

	// New weights reach the next analysis only.
	changed := org
	changed.TM100 = 100
	if err := setOrgBands(ctx, q, f.tenantID, changed); err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListJobAnalysisByAnalysis(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	check("first run later", rows[0])
	_, second := f.runAnalysis(t, ctx, svc, q, queryRow)
	if second.Tm100WeightedWords != 10 {
		t.Errorf("second run 100%%: want 10 weighted words, got %d", second.Tm100WeightedWords)
	}

	// A project with its own bands and weights analyses with them, not
	// the organization's.
	own := analysisbands.Setup{
		Repetitions: 0, TM101: 0, TM100: 50,
		Fuzzy: []analysisbands.FuzzyWeight{{Min: 95, WeightPct: 25}, {Min: 60, WeightPct: 80}},
		New:   100, QE: 0,
	}
	if err := setOwnBands(ctx, q, f.profileID, own); err != nil {
		t.Fatal(err)
	}
	thirdID, third := f.runAnalysis(t, ctx, svc, q, queryRow)
	bands := storedFuzzyBands(t, third)
	// 95–99%: the 99% match, 5 words at 25%; 60–94%: 92, 85, 72 and 64%,
	// 20 words at 80%; 100%: 10 words at 50%.
	if bands[0].WeightPct != 25 || bands[0].WeightedWords != 1 || bands[1].WeightPct != 80 || bands[1].WeightedWords != 16 || third.Tm100WeightedWords != 5 {
		t.Errorf("project bands: want 1 word at 25%%, 16 at 80%% and 5 at 100%%, got %+v and %d", bands, third.Tm100WeightedWords)
	}
	if err := pool.QueryRow(ctx, `SELECT analysis_bands FROM analyses WHERE id = $1`, thirdID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got, err := analysisbands.Parse(stored); err != nil || !reflect.DeepEqual(got, own) {
		t.Errorf("stored setup of the project's run: %+v (%v), want %+v", got, err, own)
	}
}

// setOwnBands gives a project's or template's settings row its own bands.
func setOwnBands(ctx context.Context, q db.Querier, profileID int64, s analysisbands.Setup) error {
	_, err := settings.SetAnalysisBands(ctx, q, profileID, &s)
	return err
}
