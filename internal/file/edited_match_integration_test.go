package file_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const editedMatchSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de-DE" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="fuzzy">
      <source>Close the lid.</source>
      <seg-source><mrk mtype="seg" mid="1">Close the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Schließen Sie den Deckel.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="81"/></sdl:seg></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="exact">
      <source>Open the lid.</source>
      <seg-source><mrk mtype="seg" mid="2">Open the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2">Öffnen Sie den Deckel.</mrk></target>
      <sdl:seg-defs><sdl:seg id="2" conf="Translated" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="100"><sdl:prev-origin origin="mt"/></sdl:prev-origin></sdl:seg></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="match">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="3">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">Drücken Sie Start.</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Draft" origin="tm" percent="100"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="match2">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="5">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="5">Drücken Sie Start.</mrk></target>
      <sdl:seg-defs><sdl:seg id="5" conf="Draft" origin="tm" percent="100"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tags">
      <source><x id="9"/></source>
      <seg-source><mrk mtype="seg" mid="6"><x id="9"/></mrk></seg-source>
      <target><mrk mtype="seg" mid="6"><x id="9"/></mrk></target>
      <sdl:seg-defs><sdl:seg id="6" conf="Draft"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="typed">
      <source>Wait.</source>
      <seg-source><mrk mtype="seg" mid="4">Wait.</mrk></seg-source>
      <target><mrk mtype="seg" mid="4">Warten.</mrk></target>
      <sdl:seg-defs><sdl:seg id="4" conf="Draft" origin="interactive"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// editedMatchFixture is editedMatchSDLXLIFF uploaded by an owner.
type editedMatchFixture struct {
	pool      *pgxpool.Pool
	q         db.Querier
	router    http.Handler
	userID    int64
	tenantID  int64
	projectID int64
	fileID    int64
}

type matchRow struct {
	id      int64
	segID   int64
	text    string
	status  string
	origin  string
	percent int
	edited  bool
	updated pgtype.Timestamptz
}

func uploadEditedMatch(t *testing.T, name string) editedMatchFixture {
	t.Helper()
	return uploadSDLXLIFF(t, name, editedMatchSDLXLIFF)
}

// uploadSDLXLIFF uploads content as an SDLXLIFF file of a new en → de project
// owned by a new tenant.
func uploadSDLXLIFF(t *testing.T, name, content string) editedMatchFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router := apptest.NewTestRouterWithStorage(pool, nil, file.NewMemoryStore())
	tenant := testutil.SeedTenant(t, q, name)
	user := testutil.SeedUser(t, q, tenant.ID, "owner@"+name+".test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, name, "en", []string{"de"})

	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "a.docx.sdlxliff", "application/octet-stream", content, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	return editedMatchFixture{pool: pool, q: q, router: router, userID: user.ID, tenantID: tenant.ID, projectID: project.ID, fileID: resp.Data.ID}
}

// rows reads the file's German translations by segment key.
func (f editedMatchFixture) rows(t *testing.T) map[string]matchRow {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT s.segment_key, t.id, s.id, coalesce(t.active_text, ''), t.status::text, coalesce(t.origin::text, ''),
		       coalesce(t.tm_match_percent, -1), t.origin_edited, t.updated_at
		FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.target_language = 'de'`, f.fileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]matchRow{}
	for rows.Next() {
		var key string
		var r matchRow
		if err := rows.Scan(&key, &r.id, &r.segID, &r.text, &r.status, &r.origin, &r.percent, &r.edited, &r.updated); err != nil {
			t.Fatal(err)
		}
		out[key] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// An SDLXLIFF segment a translator edited after a TM fill (origin
// interactive with an sdl:prev-origin) arrives with that match's origin and
// score, marked edited. An edited draft is a person's text: Predict and the
// TM refill leave it alone, and take the unedited matches.
func TestIntegrationUploadSDLXLIFFEditedMatch(t *testing.T) {
	f := uploadEditedMatch(t, "edited-match")
	ctx := context.Background()

	got := f.rows(t)
	want := map[string]matchRow{
		"fuzzy": {status: "needs_review", origin: "tm", percent: 81, edited: true},
		// The nearest prev-origin is the match; the nested one is older.
		"exact":  {status: "approved", origin: "tm", percent: 100, edited: true},
		"match":  {status: "needs_review", origin: "tm", percent: 100},
		"match2": {status: "needs_review", origin: "tm", percent: 100},
		"typed":  {status: "needs_review", origin: "", percent: -1},
	}
	for key, w := range want {
		g := got[key]
		if g.status != w.status || g.origin != w.origin || g.percent != w.percent || g.edited != w.edited {
			t.Errorf("%s: %+v, want status=%s origin=%q percent=%d edited=%v", key, g, w.status, w.origin, w.percent, w.edited)
		}
	}
	unedited := []int64{got["match"].id, got["match2"].id}
	slices.Sort(unedited)

	pre, err := f.q.ListPreTranslatedByFile(ctx, db.ListPreTranslatedByFileParams{FileID: f.fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	var preIDs []int64
	for _, r := range pre {
		preIDs = append(preIDs, r.ID)
	}
	slices.Sort(preIDs)
	if !slices.Equal(preIDs, unedited) {
		t.Errorf("Predict rows = %v, want the unedited matches %v", preIDs, unedited)
	}

	tm, err := f.q.ListTMTargetableByFile(ctx, db.ListTMTargetableByFileParams{FileID: f.fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	tmIDs := map[int64]bool{}
	for _, r := range tm {
		tmIDs[r.ID] = true
	}
	if tmIDs[got["fuzzy"].id] {
		t.Errorf("TM refill takes the edited draft %d", got["fuzzy"].id)
	}
	if !tmIDs[got["match"].id] || !tmIDs[got["match2"].id] {
		t.Errorf("TM refill rows = %v, want the unedited matches %v", tmIDs, unedited)
	}
}

// The Predict and TM writes re-check the row: an edited draft read as
// eligible a moment earlier is left as it is.
func TestIntegrationEditedMatchRefusesAutomationWrites(t *testing.T) {
	f := uploadEditedMatch(t, "edited-match-writes")
	ctx := context.Background()
	before := f.rows(t)["fuzzy"]

	text := "Maschinentext"
	_, err := f.q.UpdateTranslationPredict(ctx, db.UpdateTranslationPredictParams{
		PredictOutcome: db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApeApproved, Valid: true},
		ActiveText:     &text, Status: db.TranslationStatusAutoApproved, ID: before.id,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("Predict write on an edited draft: err=%v, want no row", err)
	}
	_, err = f.q.UpdateTranslationTMFuzzy(ctx, db.UpdateTranslationTMFuzzyParams{ID: before.id, ActiveText: &text})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("TM write on an edited draft: err=%v, want no row", err)
	}
	if after := f.rows(t)["fuzzy"]; after.text != before.text || after.status != before.status || after.percent != before.percent || !after.edited {
		t.Errorf("edited draft changed: %+v, was %+v", after, before)
	}
}

// A re-import whose new text a translator edited after a TM fill takes the
// file's match, marked edited.
func TestIntegrationReimportSDLXLIFFEditedMatch(t *testing.T) {
	f := uploadEditedMatch(t, "edited-match-reimport")
	edited := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="match">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="3">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">Drücken Sie auf Start.</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" percent="92"/></sdl:seg></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`
	rec := testutil.DoFileUploadWithRole(t, f.router, reimportPath(f.fileID, "de", "", ""),
		"a.docx.sdlxliff", edited, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	got := f.rows(t)["match"]
	if got.text != "Drücken Sie auf Start." || got.origin != "tm" || got.percent != 92 || !got.edited {
		t.Errorf("re-imported row = %+v, want the new text as an edited 92%% TM match", got)
	}
}

// In OpenLoc, every write that changes a match's text marks it edited, a
// write that keeps the text does not, and a new fill or a clear starts it
// unedited again.
func TestIntegrationOriginEditedFollowsEdits(t *testing.T) {
	f := uploadEditedMatch(t, "origin-edited")
	ctx := context.Background()
	by := f.userID
	str := func(s string) *string { return &s }
	p := int16(95)
	refill := func(t *testing.T, id int64) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = 'Drücken Sie Start.', status = 'needs_review' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		if err := f.q.UpdateTranslationActiveSource(ctx, db.UpdateTranslationActiveSourceParams{
			Origin: db.NullTranslationOrigin{TranslationOrigin: db.TranslationOriginTm, Valid: true}, TmMatchPercent: &p, ID: id,
		}); err != nil {
			t.Fatal(err)
		}
	}
	draft := func(t *testing.T, id int64, text string) {
		t.Helper()
		if _, err := f.q.SaveTranslationDraft(ctx, db.SaveTranslationDraftParams{HumanText: &text, EditedBy: &by, ID: id}); err != nil {
			t.Fatal(err)
		}
	}

	// Each write runs on "match" (propagation writes "match2") after a fresh,
	// unedited TM fill, and must leave the row edited as wanted.
	sets := []struct {
		name  string
		key   string
		write func(t *testing.T, r map[string]matchRow) error
		want  bool
	}{
		{"draft, same text", "match", func(t *testing.T, r map[string]matchRow) error {
			draft(t, r["match"].id, "Drücken Sie Start.")
			return nil
		}, false},
		{"draft, new text", "match", func(t *testing.T, r map[string]matchRow) error {
			draft(t, r["match"].id, "Drücken Sie auf Start.")
			return nil
		}, true},
		{"confirm", "match", func(t *testing.T, r map[string]matchRow) error {
			_, err := f.q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{HumanText: str("Start drücken."), EditedBy: &by, ID: r["match"].id})
			return err
		}, true},
		{"bulk confirm", "match", func(t *testing.T, r map[string]matchRow) error {
			_, err := f.q.ConfirmTranslationsHuman(ctx, db.ConfirmTranslationsHumanParams{
				EditedBy: by, Ids: []int64{r["match"].id}, Texts: []string{"Start drücken."}, RichTexts: []string{""},
				HasRich: []bool{false}, EditDistances: []int32{0}, ExpectedUpdatedAt: []pgtype.Timestamptz{r["match"].updated},
			})
			return err
		}, true},
		{"propagation", "match2", func(t *testing.T, r map[string]matchRow) error {
			_, err := f.q.PropagateTranslation(ctx, db.PropagateTranslationParams{
				HumanText: str("Start drücken."), FileIds: []int64{f.fileID}, SourceText: "Press start.",
				TargetLanguage: "de", ExcludeID: r["match"].id,
			})
			return err
		}, true},
		{"split or join move", "match", func(t *testing.T, r map[string]matchRow) error {
			_, err := f.q.MoveEditedTranslation(ctx, db.MoveEditedTranslationParams{
				SegmentID: r["match"].segID, ActiveText: str("Start drücken."), ActorID: &by, ID: r["match"].id, ExpectedUpdatedAt: r["match"].updated,
			})
			return err
		}, true},
	}
	for _, tc := range sets {
		t.Run(tc.name, func(t *testing.T) {
			before := f.rows(t)
			refill(t, before[tc.key].id)
			if f.rows(t)[tc.key].edited {
				t.Fatal("a new TM fill kept the edited mark")
			}
			if err := tc.write(t, f.rows(t)); err != nil {
				t.Fatal(err)
			}
			if got := f.rows(t)[tc.key].edited; got != tc.want {
				t.Errorf("edited = %v, want %v", got, tc.want)
			}
		})
	}

	// Each clear starts from an edited match and leaves it unedited.
	clears := []struct {
		name  string
		clear func(id int64) error
	}{
		{"clear", func(id int64) error {
			_, err := f.q.ClearTranslation(ctx, db.ClearTranslationParams{ID: id, ActorID: &by})
			return err
		}},
		{"clear job", func(int64) error {
			_, err := f.q.ClearTranslationsByJob(ctx, db.ClearTranslationsByJobParams{FileID: f.fileID, TargetLanguage: "de", ScopeAll: true, ActorID: &by})
			return err
		}},
		{"clear project", func(int64) error {
			_, err := f.q.ClearTranslationsByProject(ctx, db.ClearTranslationsByProjectParams{ProjectID: f.projectID, ScopeAll: true, ActorID: &by})
			return err
		}},
	}

	// The tag-only copy stamps a new file_import lineage, unedited.
	t.Run("tag-only copy", func(t *testing.T) {
		id := f.rows(t)["tags"].id
		if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = NULL, active_rich_text = NULL, origin_edited = true WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := f.q.CopyTagOnlyTargets(ctx, db.CopyTagOnlyTargetsParams{CreatedBy: &by, FileID: f.fileID, TargetLanguage: "de", ActorID: &by}); err != nil {
			t.Fatal(err)
		}
		if r := f.rows(t)["tags"]; r.edited || r.origin != "file_import" {
			t.Errorf("tag-only copy: %+v, want an unedited file_import row", r)
		}
	})
	for _, tc := range clears {
		t.Run(tc.name, func(t *testing.T) {
			id := f.rows(t)["match"].id
			refill(t, id)
			draft(t, id, "Drücken Sie auf Start.")
			if !f.rows(t)["match"].edited {
				t.Fatal("setup: the match is not edited")
			}
			if err := tc.clear(id); err != nil {
				t.Fatal(err)
			}
			if r := f.rows(t)["match"]; r.edited || r.text != "" {
				t.Errorf("after %s: %+v, want an empty, unedited row", tc.name, r)
			}
		})
	}
}

// A match a person edited in OpenLoc downloads as Trados records an edit: origin
// interactive, the match moved to sdl:prev-origin. An unedited match and one
// the file already records as edited keep their sdl:seg.
func TestIntegrationExportSDLXLIFFEditedMatch(t *testing.T) {
	f := uploadEditedMatch(t, "edited-match-export")
	ctx := context.Background()
	text := "Drücken Sie auf Start."
	if _, err := f.q.SaveTranslationDraft(ctx, db.SaveTranslationDraftParams{HumanText: &text, EditedBy: &f.userID, ID: f.rows(t)["match"].id}); err != nil {
		t.Fatal(err)
	}
	job, err := f.q.GetJobByFileAndLang(ctx, db.GetJobByFileAndLangParams{FileID: f.fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequest(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d/export", job.ID), nil, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	out := rec.Body.String()
	for _, want := range []string{
		`<sdl:seg id="3" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" percent="100"/></sdl:seg>`,
		`<sdl:seg id="5" conf="Draft" origin="tm" percent="100"/>`,
		`<sdl:seg id="1" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="81"/></sdl:seg>`,
		`Drücken Sie auf Start.`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s", want)
		}
	}
}
