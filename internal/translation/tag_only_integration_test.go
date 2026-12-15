package translation_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// tagOnlyJob is one German job of an SDLXLIFF holding two tag-only segments
// (tagA, tagB: no source text, an inline tag each) and two text segments with
// the same source (textA, textB).
type tagOnlyJob struct {
	pool                     *pgxpool.Pool
	q                        db.Querier
	user, tenantID           int64
	project                  db.Project
	job                      db.Job
	tagA, tagB, textA, textB db.Translation
}

func seedTagOnlyJob(t *testing.T, name string) tagOnlyJob {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	user, tenantID := testutil.RegisterUser(t, q, name)
	project := testutil.SeedProject(t, q, tenantID, name, "en", []string{"de"})
	f := testutil.SeedFile(t, q, project.ID, "guide.sdlxliff", db.FileFormatXliff)
	seg := func(pos int32, text, rich string) db.Translation {
		s := testutil.SeedSegment(t, q, f.ID, text, pos)
		if rich != "" {
			if _, err := pool.Exec(ctx, "UPDATE segments SET source_rich_text = $2 WHERE id = $1", s.ID, rich); err != nil {
				t.Fatal(err)
			}
		}
		return testutil.SeedTranslation(t, q, s.ID, "de", db.TranslationStatusNeedsReview)
	}
	j := tagOnlyJob{pool: pool, q: q, user: user, tenantID: tenantID, project: project}
	j.tagA = seg(1, "", `<x id="1"></x>`)
	j.textA = seg(2, "Page", "")
	j.tagB = seg(3, "", `<x id="2"></x>`)
	j.textB = seg(4, "Page", "")
	j.job = testutil.SeedJob(t, q, f.ID, "de")
	return j
}

func (j tagOnlyJob) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := j.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (j tagOnlyJob) write(t *testing.T, path string, body map[string]any) (int, string) {
	t.Helper()
	rec := testutil.DoRequest(t, apptest.NewTestRouter(j.pool), http.MethodPut,
		fmt.Sprintf("/api/files/%d/translations/%s", j.job.FileID, path), body, j.user, j.tenantID)
	return rec.Code, rec.Body.String()
}

func idsOf[T any](rows []T, id func(T) int64) map[int64]bool {
	out := map[int64]bool{}
	for _, r := range rows {
		out[id(r)] = true
	}
	return out
}

// A tag-only segment's target is its tags: it can be drafted, confirmed and
// locked with no text. Any other segment still needs text.
func TestIntegrationTranslation_TagOnlyTargetWrites(t *testing.T) {
	j := seedTagOnlyJob(t, "tagonly-writes")
	ctx := context.Background()
	tags := `<x id="1"></x>`

	if code, body := j.write(t, fmt.Sprintf("%d/draft", j.tagA.ID), map[string]any{"human_text": "", "human_rich_text": tags}); code != http.StatusOK {
		t.Fatalf("draft tags-only target: %d %s", code, body)
	}
	if code, body := j.write(t, fmt.Sprint(j.tagA.ID), map[string]any{"human_text": "", "human_rich_text": tags}); code != http.StatusOK {
		t.Fatalf("confirm tags-only target: %d %s", code, body)
	}
	got, err := j.q.GetTranslation(ctx, j.tagA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != db.TranslationStatusApproved || got.ActiveText == nil || *got.ActiveText != "" || got.ActiveRichText == nil || *got.ActiveRichText != tags {
		t.Fatalf("after confirm: status %s text %v rich %v", got.Status, got.ActiveText, got.ActiveRichText)
	}

	rec := testutil.DoRequest(t, apptest.NewTestRouter(j.pool), http.MethodPost,
		fmt.Sprintf("/api/files/%d/translations/%d/lock", j.job.FileID, j.tagA.ID), nil, j.user, j.tenantID)
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("lock tags-only target: %d %s", rec.Code, rec.Body.String())
	}
	if got, err = j.q.GetTranslation(ctx, j.tagA.ID); err != nil || !got.Locked {
		t.Fatalf("after lock: locked=%v err=%v", got.Locked, err)
	}

	// A tag-only segment with neither text nor tags has no target.
	// Nor does one whose rich text has no tag, or hides text the row would
	// not show.
	for _, body := range []map[string]any{
		{"human_text": ""},
		{"human_text": "  ", "human_rich_text": ""},
		{"human_text": "", "human_rich_text": "Hello"},
		{"human_text": "", "human_rich_text": `<x id="2"></x>Hello`},
		{"human_text": "", "human_rich_text": `<g id="2">Hello</g>`},
	} {
		if code, resp := j.write(t, fmt.Sprintf("%d/draft", j.tagB.ID), body); code != http.StatusBadRequest {
			t.Errorf("draft %v on a tag-only segment: %d %s, want 400", body, code, resp)
		}
	}
	// A segment with text never takes a tags-only target.
	for _, path := range []string{fmt.Sprintf("%d/draft", j.textA.ID), fmt.Sprint(j.textA.ID)} {
		if code, resp := j.write(t, path, map[string]any{"human_text": "", "human_rich_text": tags}); code != http.StatusBadRequest {
			t.Errorf("PUT %s tags-only on a text segment: %d %s, want 400", path, code, resp)
		}
	}
	rec = testutil.DoRequest(t, apptest.NewTestRouter(j.pool), http.MethodPost,
		fmt.Sprintf("/api/files/%d/translations/%d/lock", j.job.FileID, j.textA.ID), nil, j.user, j.tenantID)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusConflict {
		t.Errorf("lock an empty text segment: %d %s, want refused", rec.Code, rec.Body.String())
	}
	// The database refuses '' without tags whatever path writes it.
	if _, err := j.pool.Exec(ctx, "UPDATE translations SET active_text = '', active_rich_text = NULL WHERE id = $1", j.textA.ID); err == nil {
		t.Error("'' with no tags was stored as a target")
	}
}

// A tag-only segment never goes to MT, TM lookup, an AI step or the TM, and
// two of them are not repetitions of each other.
func TestIntegrationTranslation_TagOnlyKeptFromAutomation(t *testing.T) {
	j := seedTagOnlyJob(t, "tagonly-automation")
	ctx := context.Background()
	fileID := j.job.FileID

	untranslated, err := j.q.ListUntranslatedByFile(ctx, db.ListUntranslatedByFileParams{FileID: fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	got := idsOf(untranslated, func(r db.ListUntranslatedByFileRow) int64 { return r.ID })
	if got[j.tagA.ID] || got[j.tagB.ID] || !got[j.textA.ID] {
		t.Errorf("MT candidates %v: want the text segments only", got)
	}
	targetable, err := j.q.ListTMTargetableByFile(ctx, db.ListTMTargetableByFileParams{FileID: fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	got = idsOf(targetable, func(r db.ListTMTargetableByFileRow) int64 { return r.ID })
	if got[j.tagA.ID] || got[j.tagB.ID] || !got[j.textA.ID] {
		t.Errorf("TM lookup candidates %v: want the text segments only", got)
	}

	// Every row pre-translated (a tag-only one with its copied tags), then
	// confirmed by a user.
	j.exec(t, `UPDATE translations SET active_text = '', active_rich_text = '<x id="1"></x>', origin = 'file_import' WHERE id = $1`, j.tagA.ID)
	j.exec(t, `UPDATE translations SET active_text = '', active_rich_text = '<x id="2"></x>', origin = 'file_import' WHERE id = $1`, j.tagB.ID)
	j.exec(t, `UPDATE translations SET active_text = 'Seite', origin = 'mt' WHERE id = ANY($1)`, []int64{j.textA.ID, j.textB.ID})
	for _, p := range []db.ListPreTranslatedByFileParams{
		{FileID: fileID, TargetLanguage: "de"},
		{FileID: fileID, TargetLanguage: "de", ReviewAll: true},
		{FileID: fileID, TargetLanguage: "de", EveryTranslation: true},
	} {
		rows, err := j.q.ListPreTranslatedByFile(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		got = idsOf(rows, func(r db.ListPreTranslatedByFileRow) int64 { return r.ID })
		if got[j.tagA.ID] || got[j.tagB.ID] || !got[j.textA.ID] {
			t.Errorf("AI step candidates %+v → %v: want the text segments only", p, got)
		}
	}

	j.exec(t, `UPDATE translations SET status = 'approved', confirmed_via = 'user' WHERE segment_id IN (SELECT id FROM segments WHERE file_id = $1)`, fileID)
	forTM, err := j.q.ListApprovedForTM(ctx, db.ListApprovedForTMParams{FileID: fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	got = idsOf(forTM, func(r db.ListApprovedForTMRow) int64 { return r.ID })
	if got[j.tagA.ID] || !got[j.textA.ID] {
		t.Errorf("TM write-back rows %v: want the text segments only", got)
	}
	byIDs, err := j.q.ListApprovedForTMByIDs(ctx, db.ListApprovedForTMByIDsParams{Ids: []int64{j.tagA.ID, j.textA.ID}, TenantID: j.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	got = idsOf(byIDs, func(r db.ListApprovedForTMByIDsRow) int64 { return r.ID })
	if got[j.tagA.ID] || !got[j.textA.ID] {
		t.Errorf("TM write-back by id %v: want the text segment only", got)
	}

	bands, err := j.q.GetSavedAnalysisRepetitionBands(ctx, db.GetSavedAnalysisRepetitionBandsParams{FuzzyCuts: analysisbands.DefaultSetup.Cuts(), JobIds: []int64{j.job.ID}})
	if err != nil {
		t.Fatal(err)
	}
	repeated := int32(0)
	for _, b := range bands {
		if b.IsRepetition {
			repeated += b.Segments
		}
	}
	if repeated != 1 {
		t.Errorf("analysis repetitions = %d (%+v), want 1", repeated, bands)
	}
}

// A user's confirm of a tag-only segment writes nothing to the TM.
func TestIntegrationTranslation_TagOnlyConfirmSkipsTM(t *testing.T) {
	j := seedTagOnlyJob(t, "tagonly-tm")
	ctx := context.Background()
	tm := testutil.SeedTMWithLangs(t, j.q, j.tenantID, "Main", "en", []string{"de"})
	testutil.SeedTMAssignment(t, j.q, j.project.SettingsProfileID, tm.ID, "read_write", 0)

	if code, body := j.write(t, fmt.Sprint(j.tagA.ID), map[string]any{"human_text": "", "human_rich_text": `<x id="1"></x>`}); code != http.StatusOK {
		t.Fatalf("confirm tag-only: %d %s", code, body)
	}
	if code, body := j.write(t, fmt.Sprint(j.textA.ID), map[string]any{"human_text": "Seite"}); code != http.StatusOK {
		t.Fatalf("confirm text: %d %s", code, body)
	}
	var sources []string
	rows, err := j.pool.Query(ctx, "SELECT source_text FROM translation_memory WHERE tm_id = $1", tm.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, s)
	}
	if len(sources) != 1 || sources[0] != "Page" {
		t.Errorf("TM entries %q, want only the text segment's", sources)
	}
}

// The batch-draft route saves a target of tags alone on a tag-only segment
// and rejects one on a text segment, per row.
func TestIntegrationTranslation_BatchDraftTagsOnlyTarget(t *testing.T) {
	j := seedTagOnlyJob(t, "tagonly-batch")
	tags := `<x id="1"></x>`
	code, body := j.write(t, "batch-draft", map[string]any{"fixes": []map[string]any{
		{"translation_id": j.tagA.ID, "human_text": "", "human_rich_text": tags},
		{"translation_id": j.textA.ID, "human_text": "", "human_rich_text": tags},
		{"translation_id": j.textB.ID, "human_text": "  "},
	}})
	if code != http.StatusOK {
		t.Fatalf("batch draft: %d %s", code, body)
	}
	var resp struct {
		Data struct {
			Applied []struct {
				ID int64 `json:"id"`
			} `json:"applied"`
			Rejected []int64 `json:"rejected"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.Applied) != 1 || resp.Data.Applied[0].ID != j.tagA.ID || len(resp.Data.Rejected) != 2 {
		t.Fatalf("batch = %s, want the tag-only row applied and both text rows rejected", body)
	}
	got, err := j.q.GetTranslation(context.Background(), j.tagA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActiveText == nil || *got.ActiveText != "" || ptr.Deref(got.ActiveRichText) != tags {
		t.Errorf("stored %v / %v, want the tags", got.ActiveText, got.ActiveRichText)
	}
}
