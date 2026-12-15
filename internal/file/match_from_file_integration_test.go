package file_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A Trados repetition: the later occurrence of a source, filled by
// auto-propagation with the match Trados recorded, then edited by a translator.
const propagatedSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de-DE" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="first">
      <source>Close the lid.</source>
      <seg-source><mrk mtype="seg" mid="1">Close the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Schließen Sie den Deckel.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Translated" origin="tm" origin-system="Example TM" percent="78"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="propagated">
      <source>Close the lid.</source>
      <seg-source><mrk mtype="seg" mid="2">Close the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2">Schließen Sie bitte den Deckel.</mrk></target>
      <sdl:seg-defs><sdl:seg id="2" conf="Translated" origin="interactive"><sdl:prev-origin origin="auto-propagated" origin-system="Example propagation" percent="78"/></sdl:seg></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="copied">
      <source>Close the lid.</source>
      <seg-source><mrk mtype="seg" mid="3">Close the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">Schließen Sie den Deckel.</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Translated" origin="auto-propagated"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// fromFile reads match_from_file of the file's German translations by segment key.
func (f editedMatchFixture) fromFile(t *testing.T) map[string]bool {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT s.segment_key, t.match_from_file
		FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.target_language = 'de'`, f.fileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var v bool
		if err := rows.Scan(&key, &v); err != nil {
			t.Fatal(err)
		}
		out[key] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func checkFromFile(t *testing.T, got, want map[string]bool) {
	t.Helper()
	for key, w := range want {
		if got[key] != w {
			t.Errorf("%s: match_from_file = %v, want %v", key, got[key], w)
		}
	}
}

// A match percent the file records is marked as the file's: plain, edited,
// on a repetition and on an auto-propagated fill. A row with no percent is not.
func TestIntegrationUploadMarksMatchFromFile(t *testing.T) {
	f := uploadEditedMatch(t, "match-from-file")
	checkFromFile(t, f.fromFile(t), map[string]bool{
		"match": true, "match2": true, "fuzzy": true, "exact": true,
		"typed": false, "tags": false,
	})

	p := uploadSDLXLIFF(t, "match-from-file-propagated", propagatedSDLXLIFF)
	got := p.rows(t)
	if r := got["propagated"]; r.origin != "tm" || r.percent != 78 || !r.edited {
		t.Errorf("propagated: %+v, want an edited 78%% TM match", r)
	}
	if r := got["copied"]; r.origin != "" || r.percent != -1 {
		t.Errorf("copied: %+v, want a translator's text with no match", r)
	}
	checkFromFile(t, p.fromFile(t), map[string]bool{"first": true, "propagated": true, "copied": false})
}

// OpenLoc's own fill replaces the file's match; a person's edit and
// propagation keep the mark with the match they keep; a re-import sets it
// from the new file.
func TestIntegrationMatchFromFileFollowsWrites(t *testing.T) {
	f := uploadEditedMatch(t, "match-from-file-writes")
	ctx := context.Background()
	rows := f.rows(t)
	by := f.userID

	text := "Drücken Sie auf Start."
	if _, err := f.q.SaveTranslationDraft(ctx, db.SaveTranslationDraftParams{HumanText: &text, EditedBy: &by, ID: rows["match"].id}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.PropagateTranslation(ctx, db.PropagateTranslationParams{
		HumanText: &text, FileIds: []int64{f.fileID}, SourceText: "Press start.", TargetLanguage: "de", ExcludeID: rows["match"].id,
	}); err != nil {
		t.Fatal(err)
	}
	checkFromFile(t, f.fromFile(t), map[string]bool{"match": true, "match2": true})

	pct := int16(95)
	if err := f.q.UpdateTranslationActiveSource(ctx, db.UpdateTranslationActiveSourceParams{
		Origin: db.NullTranslationOrigin{TranslationOrigin: db.TranslationOriginTm, Valid: true}, TmMatchPercent: &pct, ID: rows["match"].id,
	}); err != nil {
		t.Fatal(err)
	}
	checkFromFile(t, f.fromFile(t), map[string]bool{"match": false, "match2": true})

	reimport := func(t *testing.T, seg string) {
		t.Helper()
		doc := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="match">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="3">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">` + seg + `</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Draft" origin="tm" percent="88"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="match2">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="5">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="5">` + seg + `</mrk></target>
      <sdl:seg-defs><sdl:seg id="5" conf="Draft" origin="interactive"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`
		rec := testutil.DoFileUploadWithRole(t, f.router, reimportPath(f.fileID, "de", "", "true"),
			"a.docx.sdlxliff", doc, f.userID, f.tenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	reimport(t, "Start drücken.")
	checkFromFile(t, f.fromFile(t), map[string]bool{"match": true, "match2": false})
}

// A split or join move, every clear and the tag-only copy reset the mark,
// with the match it described, and the count of placeables that match took
// from the segment. The move keeps the origin, so a kept mark
// would show a repetition chip with no percentage.
func TestIntegrationMatchFromFileResets(t *testing.T) {
	f := uploadEditedMatch(t, "match-from-file-resets")
	ctx := context.Background()
	by := f.userID
	str := func(s string) *string { return &s }
	mark := func(t *testing.T, key string) int64 {
		t.Helper()
		// A tag-only row is marked untranslated, the rows the copy fills.
		text := str("Drücken Sie Start.")
		if key == "tags" {
			text = nil
		}
		r := f.rows(t)[key]
		if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = $2, active_rich_text = NULL, origin = 'tm', tm_match_percent = 100, tm_placeables_replaced = 2, match_from_file = true WHERE id = $1`, r.id, text); err != nil {
			t.Fatal(err)
		}
		return r.id
	}
	resets := []struct {
		name  string
		key   string
		reset func(id int64) error
	}{
		{"split or join move", "match", func(id int64) error {
			r := f.rows(t)["match"]
			_, err := f.q.MoveEditedTranslation(ctx, db.MoveEditedTranslationParams{
				SegmentID: r.segID, ActiveText: str("Start drücken."), ActorID: &by, ID: id, ExpectedUpdatedAt: r.updated,
			})
			return err
		}},
		{"clear", "match", func(id int64) error {
			_, err := f.q.ClearTranslation(ctx, db.ClearTranslationParams{ID: id, ActorID: &by})
			return err
		}},
		{"clear job", "match", func(int64) error {
			_, err := f.q.ClearTranslationsByJob(ctx, db.ClearTranslationsByJobParams{FileID: f.fileID, TargetLanguage: "de", ScopeAll: true, ActorID: &by})
			return err
		}},
		{"clear project", "match", func(int64) error {
			_, err := f.q.ClearTranslationsByProject(ctx, db.ClearTranslationsByProjectParams{ProjectID: f.projectID, ScopeAll: true, ActorID: &by})
			return err
		}},
		{"tag-only copy", "tags", func(int64) error {
			_, err := f.q.CopyTagOnlyTargets(ctx, db.CopyTagOnlyTargetsParams{CreatedBy: &by, FileID: f.fileID, TargetLanguage: "de", ActorID: &by})
			return err
		}},
	}
	for _, tc := range resets {
		t.Run(tc.name, func(t *testing.T) {
			id := mark(t, tc.key)
			if !f.fromFile(t)[tc.key] {
				t.Fatal("setup: the row is not marked")
			}
			if err := tc.reset(id); err != nil {
				t.Fatal(err)
			}
			if f.fromFile(t)[tc.key] {
				t.Errorf("after %s: match_from_file is still set", tc.name)
			}
			var replaced *int16
			if err := f.pool.QueryRow(ctx, `SELECT tm_placeables_replaced FROM translations WHERE id = $1`, id).Scan(&replaced); err != nil {
				t.Fatal(err)
			}
			if replaced != nil {
				t.Errorf("after %s: tm_placeables_replaced = %d, want NULL", tc.name, *replaced)
			}
		})
	}
}
