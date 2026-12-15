package metrics_test

import (
	"context"
	"testing"
	"time"

	"openloc/internal/metrics"
	"openloc/internal/testutil"
)

// Words per hour counts each translation's words once and ALL of its editing
// time. Fixture tenant A, timed confirms only: t1 10 words over 60s + 30s, t2
// 7 words in 12s, t3 5 words in 18s (an unchanged confirm is still work).
// 22 words in 120s = 660 words per hour. Keeping only t1's first visit would
// read 880; counting t1's words per visit, 960. Tenant B's 99 words in 1000s
// would pull it down.
func TestIntegrationMetricsWordsPerHour(t *testing.T) {
	f := newMetricsFixture(t)

	res := f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_per_hour"})
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %+v", res.Rows)
	}
	row := res.Rows[0]
	if got := row["words_per_hour"].(float64); got != 660 {
		t.Errorf("words_per_hour = %v, want 660", got)
	}
	if got := asInt64(t, row["words"]); got != 22 {
		t.Errorf("words = %d, want 22", got)
	}
	if got := row["hours"].(float64); got != 0.03 {
		t.Errorf("hours = %v, want 0.03", got)
	}
	if res.Units["words_per_hour"] != "words per hour" || len(res.Averages) != 1 || res.Averages[0] != "words_per_hour" {
		t.Errorf("units %v, averages %v: words_per_hour is an average in words per hour", res.Units, res.Averages)
	}

	// Split by person: the per-group window sum keeps the same totals.
	byUser := f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_per_hour", Dimensions: []string{"user"}})
	if len(byUser.Rows) != 1 || byUser.Rows[0]["user"] != f.userA.Name || byUser.Rows[0]["words_per_hour"].(float64) != 660 {
		t.Errorf("by user = %+v, want one row for user A at 660", byUser.Rows)
	}

	// A confirm with no editing time (the selection bar's Confirm) adds no
	// words: they would have no hours against them.
	untimed := testutil.SeedSegment(t, f.q, f.fileA.ID, "untimed confirm", 60)
	setWords(t, f.pool, untimed.ID, 13)
	tr := testutil.SeedTranslation(t, f.q, untimed.ID, "de", "approved")
	history(t, f.q, tr.ID, "human", &f.userA.ID, nil, nil, dist(1))
	again := f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_per_hour"})
	if got := asInt64(t, again.Rows[0]["words"]); got != 22 || again.Rows[0]["words_per_hour"].(float64) != 660 {
		t.Errorf("after an untimed confirm: %+v, want 22 words at 660", again.Rows[0])
	}

	b := f.run(t, f.tenantB.ID, metrics.Request{Measure: "words_per_hour"})
	// 99 words in 999.999s.
	if len(b.Rows) != 1 || b.Rows[0]["words_per_hour"].(float64) != 356 {
		t.Errorf("tenant B = %+v, want 356 words per hour", b.Rows)
	}
}

// The edit rate is the edit distance as a percent of the segment's source
// characters. Tenant A's edits: distances 5, 3 and 2 on 18-character sources,
// so avg(5/18, 3/18, 2/18) = 18.5%. Tenant B's 50 on 16 characters would
// push it far up.
func TestIntegrationMetricsEditRate(t *testing.T) {
	f := newMetricsFixture(t)

	res := f.run(t, f.tenantA.ID, metrics.Request{Measure: "post_edit_effort"})
	if got := res.Rows[0]["edit_rate"].(float64); got != 18.5 {
		t.Errorf("edit_rate = %v, want 18.5", got)
	}
	if res.Units["edit_rate"] != "percent" {
		t.Errorf("edit_rate unit = %q, want percent", res.Units["edit_rate"])
	}
}

// Edits split by what the person was editing: the MT, TM or imported text
// written before the edit.
func TestIntegrationMetricsEditDistanceBySegmentType(t *testing.T) {
	f := newMetricsFixture(t)
	edit := func(pos int32, before string, distance int32) {
		t.Helper()
		seg := testutil.SeedSegment(t, f.q, f.fileA.ID, "type seg", pos)
		tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", "needs_review")
		history(t, f.q, tr.ID, before, nil, nil, nil, nil)
		history(t, f.q, tr.ID, "human", &f.userA.ID, nil, nil, dist(distance))
	}
	edit(700, "mt", 8)
	edit(701, "mt", 4)
	edit(702, "tm", 1)

	got := map[string]float64{}
	for _, r := range f.run(t, f.tenantA.ID, metrics.Request{Measure: "post_edit_effort", Dimensions: []string{"segment_type"}}).Rows {
		kind, _ := r["segment_type"].(string)
		got[kind] = r["avg_edit_distance"].(float64)
	}
	if got["mt"] != 6 || got["tm"] != 1 {
		t.Errorf("avg edit distance by segment type = %v, want mt 6 and tm 1", got)
	}
}

// TM leverage bands match the project analysis: by the translation's TM match,
// and only when the TM filled it. A 101 (context match) is 100%; an MT
// translation is "No match" whatever its TM score.
func TestIntegrationMetricsSourceVolumeByTMBand(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	set := func(fileID int64, words int, origin string, match int) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE translations t SET origin = $1::translation_origin, tm_match_percent = $2
			FROM segments s WHERE s.id = t.segment_id AND s.file_id = $3 AND s.word_count = $4`,
			origin, match, fileID, words); err != nil {
			t.Fatalf("set lineage: %v", err)
		}
	}
	set(f.fileA.ID, 10, "tm", 101)
	set(f.fileA.ID, 7, "tm", 90)
	set(f.fileA.ID, 5, "mt", 80)
	set(f.fileA.ID, 3, "tm", 40)
	set(f.fileB.ID, 99, "tm", 100)

	got := wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Dimensions: []string{"tm_band"}}), "tm_band")
	want := map[string]int64{"100%": 10, "85-94%": 7, "No match": 5, "Below 50%": 3}
	if len(got) != len(want) {
		t.Fatalf("by TM band = %v, want %v", got, want)
	}
	for band, words := range want {
		if got[band] != words {
			t.Errorf("by TM band = %v, want %v", got, want)
			break
		}
	}

	// A band is a filter too.
	exact := f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Filters: map[string]string{"tm_band": "100%"}})
	if len(exact.Rows) != 1 || asInt64(t, exact.Rows[0]["words"]) != 10 {
		t.Errorf("filtered to 100%% = %+v, want 10 words (tenant B's 99 stay out)", exact.Rows)
	}
}

// Step turnaround counts completed human steps, dated by completion: hours
// from active to done, and on time against the deadline. AI steps, open steps
// and another tenant's steps stay out.
func TestIntegrationMetricsStepTurnaround(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	type step struct {
		name, stepType, status string
		startedAgo, doneAgo    time.Duration
		deadlineAgo            *time.Duration
	}
	hoursAgo := func(h int) *time.Duration { d := time.Duration(h) * time.Hour; return &d }
	seed := func(fileID, settingsProfileID, userID int64, steps ...step) {
		t.Helper()
		job := testutil.SeedJob(t, f.q, fileID, "de")
		specs := make([]testutil.WorkflowStepSpec, len(steps))
		for i, s := range steps {
			specs[i] = testutil.WorkflowStepSpec{Name: s.name, StepType: s.stepType, Assignee: &userID}
		}
		ids := testutil.SeedWorkflow(t, f.q, settingsProfileID, job.ID, specs...)
		for i, s := range steps {
			var deadline *time.Time
			if s.deadlineAgo != nil {
				d := now.Add(-*s.deadlineAgo)
				deadline = &d
			}
			if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
				SET status = $2, started_at = $3, completed_at = $4, deadline = $5 WHERE id = $1`,
				ids[i], s.status, now.Add(-s.startedAgo), now.Add(-s.doneAgo), deadline); err != nil {
				t.Fatalf("set step %s: %v", s.name, err)
			}
		}
	}
	seed(f.fileA.ID, f.projectA.SettingsProfileID, f.userA.ID,
		step{name: "Translation", stepType: "human", status: "completed", startedAgo: 10 * time.Hour, doneAgo: 2 * time.Hour, deadlineAgo: hoursAgo(1)},
		step{name: "Review", stepType: "hybrid", status: "completed", startedAgo: 2 * time.Hour, doneAgo: time.Minute, deadlineAgo: hoursAgo(1)},
		step{name: "Proofread", stepType: "human", status: "completed", startedAgo: 4 * time.Hour, doneAgo: time.Minute},
		step{name: "AI check", stepType: "ai", status: "completed", startedAgo: 9 * time.Hour, doneAgo: time.Minute},
		step{name: "Pre-translation", stepType: "pretranslate", status: "completed", startedAgo: 6 * time.Hour, doneAgo: time.Minute},
	)
	// Open: started, not done.
	open := testutil.SeedJob(t, f.q, f.fileA.ID, "fr")
	testutil.SeedWorkflow(t, f.q, f.projectA.SettingsProfileID, open.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.userA.ID, Status: "in_progress"})
	seed(f.fileB.ID, f.projectB.SettingsProfileID, f.userB.ID,
		step{name: "Tenant B step", stepType: "human", status: "completed", startedAgo: 20 * time.Hour, doneAgo: time.Minute, deadlineAgo: hoursAgo(10)})

	total := f.run(t, f.tenantA.ID, metrics.Request{Measure: "step_turnaround"})
	if len(total.Rows) != 1 {
		t.Fatalf("rows = %+v", total.Rows)
	}
	r := total.Rows[0]
	// 1 on time (Translation), 1 late (Review), 1 without a deadline
	// (Proofread). The AI or the pre-translation step would add a second "no
	// deadline": neither is a person's work.
	if on, late, none := asInt64(t, r["on_time"]), asInt64(t, r["late"]), asInt64(t, r["no_deadline"]); on != 1 || late != 1 || none != 1 {
		t.Errorf("on time %d, late %d, no deadline %d; want 1, 1, 1", on, late, none)
	}
	// (8h + ~2h + ~4h) / 3; the AI step's 9h, pre-translation's 6h or tenant
	// B's 20h would move it.
	if got := r["avg_hours"].(float64); got != 4.7 {
		t.Errorf("avg_hours = %v, want 4.7", got)
	}

	byStep := map[string]float64{}
	for _, row := range f.run(t, f.tenantA.ID, metrics.Request{Measure: "step_turnaround", Dimensions: []string{"workflow_step"}}).Rows {
		byStep[row["workflow_step"].(string)] = row["avg_hours"].(float64)
	}
	if len(byStep) != 3 || byStep["Translation"] != 8 || byStep["Proofread"] != 4 {
		t.Errorf("hours by step = %v, want Translation 8, Review 2, Proofread 4 and nothing else", byStep)
	}

	byUser := f.run(t, f.tenantA.ID, metrics.Request{Measure: "step_turnaround", Dimensions: []string{"user"}})
	if len(byUser.Rows) != 1 || byUser.Rows[0]["user"] != f.userA.Name {
		t.Errorf("by user = %+v, want the assignee, user A", byUser.Rows)
	}

	b := f.run(t, f.tenantB.ID, metrics.Request{Measure: "step_turnaround"})
	if len(b.Rows) != 1 || asInt64(t, b.Rows[0]["late"]) != 1 || asInt64(t, b.Rows[0]["on_time"]) != 0 {
		t.Errorf("tenant B = %+v, want its one late step", b.Rows)
	}
}

// Each band starts where the project analysis starts it: 100, 95, 85, 75 and
// 50 fall in the higher band, one point less in the lower.
func TestIntegrationMetricsTMBandEdges(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	want := map[string]int64{}
	for i, c := range []struct {
		match int
		band  string
	}{
		{100, "100%"}, {99, "95-99%"}, {95, "95-99%"}, {94, "85-94%"}, {85, "85-94%"},
		{84, "75-84%"}, {75, "75-84%"}, {74, "50-74%"}, {50, "50-74%"}, {49, "Below 50%"},
	} {
		words := 1000 + i
		seg := testutil.SeedSegment(t, f.q, f.fileB.ID, "edge", int32(900+i))
		setWords(t, f.pool, seg.ID, words)
		tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", "needs_review")
		if _, err := f.pool.Exec(ctx, `UPDATE translations SET origin = 'tm', tm_match_percent = $1 WHERE id = $2`, c.match, tr.ID); err != nil {
			t.Fatal(err)
		}
		want[c.band] += int64(words)
	}
	got := wordsBy(t, f.run(t, f.tenantB.ID, metrics.Request{Measure: "source_volume", Dimensions: []string{"tm_band"}}), "tm_band")
	for band, words := range want {
		if got[band] != words {
			t.Errorf("%s = %d words, want %d (all: %v)", band, got[band], words, got)
		}
	}
}
