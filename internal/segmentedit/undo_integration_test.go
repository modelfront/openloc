package segmentedit_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// jobState is what a join's undo puts back in a job, read straight from the
// tables: every translation of the language as a whole row, and the segments
// it sits on.
type jobState struct {
	Translations []string
	Segments     []string
}

func (f *fixture) state(t *testing.T, lang string) jobState {
	t.Helper()
	q := func(sql string) []string {
		rows, err := f.pool.Query(context.Background(), sql, f.file.ID, lang)
		if err != nil {
			t.Fatalf("state: %v", err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	const ofJob = `FROM translations t JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1 AND t.target_language = $2`
	return jobState{
		Translations: q(`SELECT to_jsonb(t)::text ` + ofJob + ` ORDER BY t.id`),
		// Every segment of the file in the language or shared, so one left
		// behind with no translation shows too.
		Segments: q(`SELECT to_jsonb(s)::text FROM segments s
			WHERE s.file_id = $1 AND (s.target_language = $2 OR s.target_language IS NULL) ORDER BY s.id`),
	}
}

func (f *fixture) unjoin(t *testing.T, lang string, id int64) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, lang, "unjoin", map[string]any{"translation_id": id})
}

// An undo of a join across paragraphs gives back every row as it was: the
// translations whole, their segments and numbers; the exported file is the
// one before the join. A comment the join moved stays on the kept row; the
// removed rows' step statuses and QA results do not come back, and the kept
// row's QA, found on the joined source, goes.
func TestIntegrationUnjoin_PutsTheRowsBack(t *testing.T) {
	f, writes := newOCRFixture(t)
	de := f.trs["de"]
	f.exec(t, `INSERT INTO segment_comments (translation_id, user_id, content) VALUES ($1, $2, 'check this')`, de[2].ID, f.userID)
	step := testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, f.jobs["de"].ID, &f.userID)
	for _, id := range []int64{de[2].ID, de[3].ID} {
		f.exec(t, `INSERT INTO translation_step_statuses (tenant_id, translation_id, job_step_assignment_id, round, started_at, status)
			VALUES ($1, $2, $3, 1, now() - interval '1 hour', 'needs_review')`, f.tenantID, id, step)
		f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'spacing', 'warning', 'double space')`, id)
	}
	// TM fills that took placeables from their segments: the undo gives the
	// counts back with the rows.
	for _, id := range []int64{de[1].ID, de[2].ID} {
		f.exec(t, `UPDATE translations SET origin = 'tm', tm_match_percent = 90, tm_placeables_replaced = 2 WHERE id = $1`, id)
	}
	before := f.state(t, "de")
	f.export(t, "de")

	if rec := f.join(t, "de", de[1].ID, de[2].ID, de[3].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if after := f.state(t, "de"); reflect.DeepEqual(after, before) {
		t.Fatal("the join changed nothing")
	}
	f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'spacing', 'warning', 'on the joined source')`, de[1].ID)
	if rec := f.unjoin(t, "de", de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("unjoin: %d %s", rec.Code, rec.Body.String())
	}
	got := f.state(t, "de")
	for table, ids := range map[string][]int64{
		"qa_results": {de[1].ID, de[2].ID, de[3].ID}, "translation_step_statuses": {de[2].ID, de[3].ID},
	} {
		var n int
		if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table+` WHERE translation_id = ANY($1)`, ids).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s of the restored rows after the undo: %d, want 0", table, n)
		}
	}
	if !reflect.DeepEqual(got.Translations, before.Translations) {
		t.Errorf("translations after the undo:\n got  %v\n want %v", got.Translations, before.Translations)
	}
	if !reflect.DeepEqual(got.Segments, before.Segments) {
		t.Errorf("segments after the undo:\n got  %v\n want %v", got.Segments, before.Segments)
	}
	var on int64
	if err := f.pool.QueryRow(context.Background(), `SELECT translation_id FROM segment_comments WHERE content = 'check this'`).Scan(&on); err != nil {
		t.Fatal(err)
	}
	if on != de[1].ID {
		t.Errorf("the moved comment is on translation %d, want the kept row %d", on, de[1].ID)
	}
	if stored, counted := f.counts(t, "de"); stored != counted {
		t.Errorf("stats %v, rows %v", stored, counted)
	}
	f.export(t, "de")
	if w := *writes; len(w) != 2 || !reflect.DeepEqual(w[1], w[0]) {
		t.Errorf("export after the undo = %+v, want the one before the join %+v", w[len(w)-1], w[0])
	}
}

// The undo's own saved rows never reach the History list.
func TestIntegrationUnjoin_HistoryHidesTheSavedRows(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	rec := testutil.DoRequest(t, f.router, http.MethodGet, fmt.Sprintf("/api/translations/%d/history", de[0].ID), nil, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, `"undo"`) || strings.Contains(body, `"translations"`) || strings.Contains(body, `"numbering"`) {
		t.Errorf("history shows the join's saved rows: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "joined_segments") {
		t.Errorf("history lost the join's own details: %s", rec.Body.String())
	}
}

// Joins of one row undo one after the other while each is the row's last
// change.
func TestIntegrationUnjoin_StepByStep(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	before := f.state(t, "de")
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("first join: %d %s", rec.Code, rec.Body.String())
	}
	afterFirst := f.state(t, "de")
	if rec := f.join(t, "de", de[0].ID, de[2].ID); rec.Code != http.StatusOK {
		t.Fatalf("second join: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.unjoin(t, "de", de[0].ID); rec.Code != http.StatusOK {
		t.Fatalf("undo of the second join: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.state(t, "de"); !reflect.DeepEqual(got, afterFirst) {
		t.Errorf("after one undo:\n got  %+v\n want %+v", got, afterFirst)
	}
	if rec := f.unjoin(t, "de", de[0].ID); rec.Code != http.StatusOK {
		t.Fatalf("undo of the first join: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.state(t, "de"); !reflect.DeepEqual(got, before) {
		t.Errorf("after both undos:\n got  %+v\n want %+v", got, before)
	}
	if rec := f.unjoin(t, "de", de[0].ID); rec.Code != http.StatusConflict {
		t.Errorf("undo with no join left: %d %s, want 409", rec.Code, rec.Body.String())
	}
}

// Joining the pieces of a split gives back the imported row; its undo gives
// back the pieces.
func TestIntegrationUnjoin_SplitPieces(t *testing.T) {
	f := newFixture(t)
	de := f.trs["de"]
	res := f.split(t, "de", de[0].ID, len("Press the button"))
	before := f.state(t, "de")
	if rec := f.join(t, "de", res.TranslationIDs[0], res.TranslationIDs[1]); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.unjoin(t, "de", res.TranslationIDs[0]); rec.Code != http.StatusOK {
		t.Fatalf("unjoin: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.state(t, "de"); !reflect.DeepEqual(got, before) {
		t.Errorf("after the undo:\n got  %+v\n want %+v", got, before)
	}
}

// Once the joined row changes, its join can no longer be undone.
func TestIntegrationUnjoin_RefusedAfterAChange(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.newestUndoable(t, de[0].ID); !got {
		t.Error("history: the join, newest, is not undoable")
	}
	f.draft(t, de[0].ID, "geändert")
	if got := f.newestUndoable(t, de[0].ID); got {
		t.Error("history: the join is still undoable after the row changed")
	}
	wantStale(t, f.unjoin(t, "de", de[0].ID), "undo after a change")
	if rec := f.unjoin(t, "de", de[2].ID); rec.Code != http.StatusConflict {
		t.Errorf("undo of a row no join made: %d %s, want 409", rec.Code, rec.Body.String())
	}
}

// wantStale fails unless rec is the 409 of an undo that no longer holds.
func wantStale(t *testing.T, rec *httptest.ResponseRecorder, what string) {
	t.Helper()
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "join_undo_stale") {
		t.Errorf("%s: %d %s, want 409 join_undo_stale", what, rec.Code, rec.Body.String())
	}
}

// newestUndoable is the History list's undoable flag on the translation's
// newest event.
func (f *fixture) newestUndoable(t *testing.T, translationID int64) bool {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, http.MethodGet, fmt.Sprintf("/api/translations/%d/history", translationID), nil, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body.String())
	}
	events := testutil.DecodeData[[]struct {
		Kind     string `json:"kind"`
		Undoable bool   `json:"undoable"`
	}](t, rec)
	if len(events) == 0 {
		t.Fatal("history: no events")
	}
	return events[0].Kind == "joined" && events[0].Undoable
}

// draft saves a translation's text as the editor's draft save does.
func (f *fixture) draft(t *testing.T, translationID int64, text string) {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, http.MethodPut, fmt.Sprintf("/api/files/%d/translations/batch-draft", f.file.ID),
		map[string]any{"fixes": []map[string]any{{"translation_id": translationID, "human_text": text}}}, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("draft: %d %s", rec.Code, rec.Body.String())
	}
}

// Unjoin has the join's gates: another tenant cannot reach the job, a
// linguist only when assigned, and a row of another job is not this job's.
func TestIntegrationUnjoin_Access(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	body := map[string]any{"translation_id": de[0].ID}
	path := fmt.Sprintf("/api/jobs/%d/segments/unjoin", f.jobs["de"].ID)

	strangerID, strangerTenant := testutil.RegisterUser(t, f.q, "stranger")
	if rec := testutil.DoRequest(t, f.router, http.MethodPost, path, body, strangerID, strangerTenant); rec.Code != http.StatusNotFound {
		t.Errorf("another tenant: %d %s, want 404", rec.Code, rec.Body.String())
	}
	linguist := testutil.SeedUserWithRole(t, f.q, f.tenantID, "linguist@test.com", "pass", "linguist")
	if rec := testutil.DoRequestWithRole(t, f.router, http.MethodPost, path, body, linguist.ID, f.tenantID, "linguist"); rec.Code != http.StatusForbidden {
		t.Errorf("unassigned linguist: %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := f.post(t, "fr", "unjoin", body); rec.Code != http.StatusNotFound {
		t.Errorf("the row through another job: %d %s, want 404", rec.Code, rec.Body.String())
	}
	if !f.newestUndoable(t, de[0].ID) {
		t.Fatal("a refused undo touched the join")
	}
	testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, f.jobs["de"].ID, &linguist.ID)
	// The join was made with no step in progress; now one is.
	wantStale(t, testutil.DoRequestWithRole(t, f.router, http.MethodPost, path, body, linguist.ID, f.tenantID, "linguist"),
		"assigned linguist after a step started")
}

// A join belongs to the step it was made in: once another step is in
// progress, or a step round started on the row after it, it is not undone.
func TestIntegrationUnjoin_RefusedAfterAStepChange(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	step := testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, f.jobs["de"].ID, &f.userID)
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if !f.newestUndoable(t, de[0].ID) {
		t.Error("history: the join, newest, is not undoable")
	}
	f.exec(t, `INSERT INTO translation_step_statuses (tenant_id, translation_id, job_step_assignment_id, round, started_at)
		VALUES ($1, $2, $3, 2, now() + interval '1 second')`, f.tenantID, de[0].ID, step)
	if f.newestUndoable(t, de[0].ID) {
		t.Error("history: the join is still undoable after a step round started")
	}
	wantStale(t, f.unjoin(t, "de", de[0].ID), "undo after a step round started")

	g := newSentenceFixture(t)
	gde := g.trs["de"]
	firstStep := testutil.SeedJobStep(t, g.q, g.project.SettingsProfileID, g.jobs["de"].ID, &g.userID)
	if rec := g.join(t, "de", gde[0].ID, gde[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if !g.newestUndoable(t, gde[0].ID) {
		t.Fatal("history: the join, newest, is not undoable in its own step")
	}
	g.exec(t, `UPDATE job_step_assignments SET status = 'completed', completed_at = now() WHERE id = $1`, firstStep)
	testutil.SeedJobStep(t, g.q, g.project.SettingsProfileID, g.jobs["de"].ID, &g.userID) // the next step
	if g.newestUndoable(t, gde[0].ID) {
		t.Error("history: the join is still undoable in the next step")
	}
	wantStale(t, g.unjoin(t, "de", gde[0].ID), "undo in the next step")
}

// A neighbour split after the join keeps the numbers at its position unique.
func TestIntegrationUnjoin_NumbersStayUniqueAfterANeighbourSplit(t *testing.T) {
	f := newFixture(t)
	de := f.trs["de"]
	first := f.split(t, "de", de[0].ID, len("Press the button"))
	second := f.split(t, "de", first.TranslationIDs[1], len(" and wait"))
	pieces := []int64{first.TranslationIDs[0], second.TranslationIDs[0], second.TranslationIDs[1]}
	if rec := f.join(t, "de", pieces[0], pieces[1]); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	f.split(t, "de", pieces[2], len(" for"))
	if rec := f.unjoin(t, "de", pieces[0]); rec.Code != http.StatusOK {
		t.Fatalf("unjoin: %d %s", rec.Code, rec.Body.String())
	}
	idx := f.index(t, "de")
	seen := map[[2]int32]bool{}
	for i := range idx.Positions {
		key := [2]int32{idx.Positions[i], idx.SubPositions[i]}
		if seen[key] {
			t.Errorf("two rows numbered %d.%d: positions %v sub-positions %v", key[0], key[1], idx.Positions, idx.SubPositions)
		}
		seen[key] = true
	}
}

// A later join that takes in an earlier joined row as a removed row moves that
// row's history, the earlier join's entry with it: the later join undoes, the
// earlier one no longer does.
func TestIntegrationUnjoin_ChainThroughARemovedRowEndsThere(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	if rec := f.join(t, "de", de[1].ID, de[2].ID); rec.Code != http.StatusOK {
		t.Fatalf("join of 2 and 3: %d %s", rec.Code, rec.Body.String())
	}
	afterFirst := f.state(t, "de")
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join of 1 with 2-3: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.unjoin(t, "de", de[0].ID); rec.Code != http.StatusOK {
		t.Fatalf("undo of the second join: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.state(t, "de"); !reflect.DeepEqual(got, afterFirst) {
		t.Errorf("after the undo:\n got  %+v\n want %+v", got, afterFirst)
	}
	wantStale(t, f.unjoin(t, "de", de[1].ID), "undo of the first join, whose entry moved")
	var kept int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM translation_history
		WHERE translation_id = $1 AND details ? 'undo'`, de[0].ID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 0 {
		t.Errorf("join entries with their undo on de[0] after the undo: %d, want 0 (a moved entry drops it)", kept)
	}
	// The moved entry is de[0]'s newest now; it never undoes de[0].
	if f.newestUndoable(t, de[0].ID) {
		t.Error("history: the moved join entry offers an undo on the row it landed on")
	}
	wantStale(t, f.unjoin(t, "de", de[0].ID), "undo through the moved join entry")
}

// A join older than 30 days is not undone.
func TestIntegrationUnjoin_RefusedAfter30Days(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if !f.newestUndoable(t, de[0].ID) {
		t.Fatal("history: the join, newest, is not undoable")
	}
	f.exec(t, `UPDATE translation_history SET created_at = created_at - interval '31 days' WHERE translation_id = $1 AND kind = 'joined'`, de[0].ID)
	if f.newestUndoable(t, de[0].ID) {
		t.Error("history: a join older than 30 days is still undoable")
	}
	wantStale(t, f.unjoin(t, "de", de[0].ID), "undo older than 30 days")
}

// After an undo, a row's edit-distance baseline is its own newest text, never
// the text of a row whose history the join moved onto it.
func TestIntegrationUnjoin_BaselineIsTheRowsOwnText(t *testing.T) {
	f := newSentenceFixture(t)
	de := f.trs["de"]
	f.exec(t, `INSERT INTO translation_history (translation_id, kind, text, created_by) VALUES ($1, 'human', 'eigen', $2)`, de[0].ID, f.userID)
	f.exec(t, `INSERT INTO translation_history (translation_id, kind, text, created_by, created_at)
		VALUES ($1, 'human', 'fremd', $2, now() + interval '1 second')`, de[1].ID, f.userID)
	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.unjoin(t, "de", de[0].ID); rec.Code != http.StatusOK {
		t.Fatalf("unjoin: %d %s", rec.Code, rec.Body.String())
	}
	got, err := f.q.GetLatestHistoryTextForTranslation(context.Background(), de[0].ID)
	if err != nil || got == nil || *got != "eigen" {
		t.Errorf("baseline of the kept row = %v (%v), want its own text \"eigen\"", got, err)
	}
	rows, err := f.q.ListLatestHistoryTexts(context.Background(), []int64{de[0].ID})
	if err != nil || len(rows) != 1 || rows[0].Text != "eigen" {
		t.Errorf("batch baseline of the kept row = %+v (%v), want its own text \"eigen\"", rows, err)
	}
}
