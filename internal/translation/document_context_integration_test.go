package translation_test

import (
	"context"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// ListJobDocumentContext feeds a whole file to an outside LLM, so another
// tenant's id must read nothing; the owner reads its job in document order,
// with the current translations.
func TestIntegrationListJobDocumentContext_TenantScopedAndOrdered(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	owner := testutil.SeedTenant(t, q, "DocOwner")
	other := testutil.SeedTenant(t, q, "DocOther")
	project := testutil.SeedProject(t, q, owner.ID, "Doc project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)

	// Seeded out of order, so the query's ORDER BY is what puts them right.
	var ids []int64
	for _, s := range []struct {
		text string
		pos  int32
	}{{"Third", 2}, {"First", 0}, {"Second", 1}} {
		seg := testutil.SeedSegment(t, q, file.ID, s.text, s.pos)
		tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
		ids = append(ids, tr.ID)
	}
	if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = 'Erstens' WHERE id = $1`, ids[1]); err != nil {
		t.Fatal(err)
	}

	foreign, err := q.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{FileID: file.ID, TargetLanguage: "de", TenantID: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(foreign) != 0 {
		t.Fatalf("another tenant read %d rows of this file", len(foreign))
	}

	rows, err := q.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{FileID: file.ID, TargetLanguage: "de", TenantID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.SourceText)
	}
	if len(rows) != 3 || got[0] != "First" || got[1] != "Second" || got[2] != "Third" {
		t.Fatalf("rows %v, want First, Second, Third", got)
	}
	if rows[0].TranslationID != ids[1] || rows[0].ActiveText == nil || *rows[0].ActiveText != "Erstens" {
		t.Errorf("first row = %+v, want translation %d with its text", rows[0], ids[1])
	}
	if rows[1].ActiveText != nil {
		t.Errorf("an untranslated row carries text: %+v", rows[1])
	}

	// Another target language of the same file is another job.
	fr, err := q.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{FileID: file.ID, TargetLanguage: "fr", TenantID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(fr) != 0 {
		t.Errorf("the fr job read %d rows of the de job", len(fr))
	}
}

// text_from_origin says whether a row's text is still what its latest
// pre-translation wrote: an ICE match confirmed as is keeps it, one a person
// rewrote loses it, a later human save back to the match text has it again,
// and only the newest pre-translation counts, the later row on a tie.
func TestIntegrationListJobDocumentContext_TextFromOrigin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	owner := testutil.SeedTenant(t, q, "OriginOwner")
	project := testutil.SeedProject(t, q, owner.ID, "Origin project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// event is one history row; at, when set, pins its created_at so two
	// events can share one.
	type event struct{ kind, text, at string }
	// seed writes a row with the given history, oldest first, and current text.
	seed := func(pos int32, current string, events ...event) {
		t.Helper()
		seg := testutil.SeedSegment(t, q, file.ID, "src", pos)
		tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
		for i, e := range events {
			at := e.at
			if at == "" {
				at = fmt.Sprintf("2026-01-01T00:00:%02dZ", i)
			}
			exec(`INSERT INTO translation_history (translation_id, kind, text, created_at) VALUES ($1, $2, $3, $4)`, tr.ID, e.kind, e.text, at)
		}
		exec(`UPDATE translations SET active_text = $2, origin = 'tm', tm_match_percent = 101 WHERE id = $1`, tr.ID, current)
	}
	const same = "2026-01-01T00:01:00Z"
	seed(0, "Hallo", event{kind: "tm", text: "Hallo"})                                                                       // confirmed as is
	seed(1, "Erde", event{kind: "tm", text: "Welt"}, event{kind: "human", text: "Erde"})                                     // rewritten
	seed(2, "Welt", event{kind: "tm", text: "Welt"}, event{kind: "human", text: "Erde"}, event{kind: "human", text: "Welt"}) // saved back to the match
	seed(3, "Neu", event{kind: "tm", text: "Alt"}, event{kind: "file_import", text: "Neu"})                                  // re-imported
	seed(4, "Alt", event{kind: "tm", text: "Alt"}, event{kind: "file_import", text: "Neu"})                                  // only the newest counts
	seed(5, "Zwei", event{kind: "tm", text: "Eins", at: same}, event{kind: "mt", text: "Zwei", at: same})                    // a tie: the later row wins
	untranslated := testutil.SeedSegment(t, q, file.ID, "Leer", 6)
	testutil.SeedTranslation(t, q, untranslated.ID, "de", db.TranslationStatusNeedsReview)

	rows, err := q.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{FileID: file.ID, TargetLanguage: "de", TenantID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	want := []bool{true, false, true, true, false, true, false}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(rows), len(want))
	}
	for i, w := range want {
		if rows[i].TextFromOrigin != w {
			t.Errorf("row %d: text_from_origin = %v, want %v", i, rows[i].TextFromOrigin, w)
		}
	}
}

// A target a translator edited after its fill, in OpenLoc or in the CAT tool
// that wrote an imported file (origin_edited), is not that fill's output, even
// when its imported text is the newest automation text.
func TestIntegrationListJobDocumentContext_EditedMatchIsNotFromOrigin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	owner := testutil.SeedTenant(t, q, "EditedOrigin")
	project := testutil.SeedProject(t, q, owner.ID, "Edited origin", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "doc.sdlxliff", db.FileFormatXliff)
	for pos, edited := range []bool{false, true} {
		seg := testutil.SeedSegment(t, q, file.ID, "src", int32(pos))
		tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
		if _, err := pool.Exec(ctx, `INSERT INTO translation_history (translation_id, kind, text) VALUES ($1, 'file_import', 'Schließen')`, tr.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = 'Schließen', origin = 'tm', tm_match_percent = 81, origin_edited = $2 WHERE id = $1`, tr.ID, edited); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := q.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{FileID: file.ID, TargetLanguage: "de", TenantID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows[0].TextFromOrigin || rows[1].TextFromOrigin {
		t.Errorf("text_from_origin = %+v, want the imported match true and the edited one false", rows)
	}
}
