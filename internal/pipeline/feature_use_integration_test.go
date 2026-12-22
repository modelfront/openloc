package pipeline_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// featureUses flushes the counter and returns the organization's uses by
// feature and its number of active people.
func featureUses(t *testing.T, pool *pgxpool.Pool, c *featureuse.Counter, tenantID int64) (map[string]int64, int) {
	t.Helper()
	ctx := context.Background()
	if err := c.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT feature, uses FROM feature_use_daily WHERE tenant_id = $1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	uses := map[string]int64{}
	for rows.Next() {
		var f string
		var n int64
		if err := rows.Scan(&f, &n); err != nil {
			t.Fatal(err)
		}
		uses[f] += n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var people int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM feature_active_users WHERE tenant_id = $1`, tenantID).Scan(&people); err != nil {
		t.Fatal(err)
	}
	return uses, people
}

func newUseCounter(pool *pgxpool.Pool, on bool) *featureuse.Counter {
	return featureuse.New(db.New(pool),
		func(context.Context, int64) (bool, error) { return on, nil },
		func(context.Context) (bool, error) { return true, nil })
}

// A run counts one use of each engine that filled a segment, however many it
// filled and with nobody active; a run that fills nothing counts nothing.
func TestIntegrationTranslateFile_CountsFeatureUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenantID, fileID, tmID := seedTranslateContext(t, q, []string{"Hello", "Open the file", "Save the file"})
	testutil.SeedTMEntry(t, q, tmID, "en", "fr", "Hello", "Bonjour")
	counter := newUseCounter(pool, true)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{}).
		SetTMSearch(tmSearchForPipeline(t, pool)).SetFeatureUse(counter)

	want := map[string]int64{featureuse.TM: 1, featureuse.MT: 1}
	for _, run := range []struct {
		name   string
		phases pipeline.TranslatePhases
	}{
		{"a run that fills three segments", pipeline.FullPipeline},
		{"a second MT run, with nothing left to fill", pipeline.TranslatePhases{UseMT: true}},
	} {
		if _, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, run.phases); err != nil {
			t.Fatalf("%s: %v", run.name, err)
		}
		if got, people := featureUses(t, pool, counter, tenantID); fmt.Sprint(got) != fmt.Sprint(want) || people != 0 {
			t.Fatalf("after %s: uses %v, %d active people; want %v and nobody", run.name, got, people, want)
		}
	}
}

// An organization that is not counted has no runs counted either.
func TestIntegrationTranslateFile_CountsNothingWhileOff(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenantID, fileID, _ := seedTranslateContext(t, q, []string{"Hello"})
	counter := newUseCounter(pool, false)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{}).SetFeatureUse(counter)
	res, err := svc.TranslateFile(context.Background(), tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
	if err != nil || res.MTTranslated != 1 {
		t.Fatalf("run = %+v, %v; want one segment translated", res, err)
	}
	if got, _ := featureUses(t, pool, counter, tenantID); len(got) != 0 {
		t.Fatalf("uses = %v, want none", got)
	}
}

// An AI step that reviews segments counts one use, also when it sends them in
// several batches; with the day's allowance used it sends nothing and counts
// nothing.
func TestIntegrationRunAIStep_CountsFeatureUse(t *testing.T) {
	c, _ := commentJob(t)
	ctx := context.Background()
	// One request takes at most 30 segments.
	for i := range 30 {
		tr := testutil.SeedTranslation(t, c.q, testutil.SeedSegment(t, c.q, c.file.ID, fmt.Sprintf("Open file %d", i), int32(i+3)).ID, "fr", db.TranslationStatusApproved)
		if _, err := c.pool.Exec(ctx, `UPDATE translations SET active_text = 'Texte' WHERE id = $1`, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	counter := newUseCounter(c.pool, true)
	c.svc.SetFeatureUse(counter).SetAllowance(oneDay{&dayLeft{}})
	if _, err := c.svc.RunAIStep(ctx, c.tenant.ID, c.jobID, nil); err == nil {
		t.Fatal("with the day's allowance used the run ended, want it to wait")
	}
	if got, _ := featureUses(t, c.pool, counter, c.tenant.ID); len(got) != 0 {
		t.Fatalf("a run that waits: uses = %v, want none", got)
	}
	c.svc.SetAllowance(nil)
	if _, err := c.svc.RunAIStep(ctx, c.tenant.ID, c.jobID, nil); err != nil {
		t.Fatal(err)
	}
	if got, people := featureUses(t, c.pool, counter, c.tenant.ID); fmt.Sprint(got) != fmt.Sprint(map[string]int64{featureuse.AISteps: 1}) || people != 0 {
		t.Fatalf("uses = %v, %d active people; want ai_steps 1 and nobody", got, people)
	}
}

// A text translation counts tm when a TM match translated a segment and mt
// when the engine translated one, once per text, with nobody active.
func TestIntegrationTranslateText_CountsFeatureUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenantID, fileID, tmID := seedTranslateContext(t, q, []string{"Unused"})
	testutil.SeedTMEntry(t, q, tmID, "en", "fr", "Hello.", "Bonjour.")
	var profileID int64
	if err := pool.QueryRow(ctx, `SELECT p.settings_profile_id FROM files f JOIN projects p ON p.id = f.project_id WHERE f.id = $1`, fileID).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	counter := newUseCounter(pool, true)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{}).SetFeatureUse(counter)
	in := pipeline.TextInput{TenantID: tenantID, SettingsProfileID: profileID, SourceLang: "en", TargetLang: "fr"}

	want := map[string]int64{}
	for _, text := range []struct {
		text   string
		counts []string
	}{
		{"Hello.", []string{featureuse.TM}},
		{"Open the file.", []string{featureuse.MT}},
		{"Hello. Open the file. Save the file.", []string{featureuse.TM, featureuse.MT}},
	} {
		in.Text = text.text
		if _, err := svc.TranslateText(ctx, in); err != nil {
			t.Fatalf("%q: %v", text.text, err)
		}
		for _, f := range text.counts {
			want[f]++
		}
		if got, people := featureUses(t, pool, counter, tenantID); fmt.Sprint(got) != fmt.Sprint(want) || people != 0 {
			t.Fatalf("after %q: uses %v, %d active people; want %v and nobody", text.text, got, people, want)
		}
	}
}
