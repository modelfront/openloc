package pipeline_test

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// The editor's writes find their entry by origin alone: an editor entry that
// names its real creator is updated in place, with its old target in the
// history, and keeps its creator. An imported entry with the same source is
// left as it is: the editor writes its own entry beside it.
func TestIntegrationTMWriteBack_FindsEditorEntryByOrigin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "OriginCorp")
	tmID, projectID := setupTMWriteBackFixtureForTenant(t, q, tenant.ID)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{})

	// A new confirm with no person in scope writes no creator and origin 'editor'.
	if _, err := svc.SaveSegmentToTM(ctx, tenant.ID, "New", "Nuevo", "en", "es", "", "", projectID, nil, "cat_confirm"); err != nil {
		t.Fatalf("save new: %v", err)
	}
	if e := lookupSingleTM(t, ctx, q, tmID, "New"); e.CreatedBy != "" || e.Origin != db.TmEntryOriginEditor {
		t.Errorf("new entry: created_by %q, origin %q; want empty, editor", e.CreatedBy, e.Origin)
	}

	const creator = "Anna Miller <anna@example.com>"
	seedEditorEntry(t, ctx, pool, tmID, "Hello", "Hola", creator, db.TmEntryOriginEditor)
	seedEditorEntry(t, ctx, pool, tmID, "Bye", "Adiós", "translator01", db.TmEntryOriginImport)

	// One confirm at a time.
	if _, err := svc.SaveSegmentToTM(ctx, tenant.ID, "Hello", "Hola amigo", "en", "es", "", "", projectID, nil, "cat_confirm"); err != nil {
		t.Fatalf("save over the entry with a creator: %v", err)
	}
	hello := lookupSingleTM(t, ctx, q, tmID, "Hello")
	if hello.TargetText != "Hola amigo" || hello.CreatedBy != creator {
		t.Errorf("entry with a creator: target %q, created_by %q; want Hola amigo, %q", hello.TargetText, hello.CreatedBy, creator)
	}
	assertHistoryTargets(t, ctx, q, hello.ID, "Hola")

	// Many confirms in one statement (job completion, Save to TM).
	if _, err := q.UpsertTMPipelineEntries(ctx, db.UpsertTMPipelineEntriesParams{
		SourceTexts: []string{"Hello", "Bye"}, TargetTexts: []string{"Hola de nuevo", "Hasta luego"},
		SourceRichTexts: []string{"", ""}, TargetRichTexts: []string{"", ""},
		PrevSourceHashes: []string{"", ""}, NextSourceHashes: []string{"", ""},
		TmID: tmID, SourceLanguage: "en", TargetLanguage: "es", Status: db.TmEntryStatusConfirmed,
		ProjectID: &projectID, UpdatedBy: "", ChangeReason: "feedback_bulk",
	}); err != nil {
		t.Fatalf("batch save: %v", err)
	}
	hello = lookupSingleTM(t, ctx, q, tmID, "Hello")
	if hello.TargetText != "Hola de nuevo" || hello.CreatedBy != creator {
		t.Errorf("batch over the entry with a creator: target %q, created_by %q", hello.TargetText, hello.CreatedBy)
	}
	assertHistoryTargets(t, ctx, q, hello.ID, "Hola amigo", "Hola")
	byeRows, err := pool.Query(ctx, `SELECT origin, target_text, created_by FROM translation_memory
		WHERE tm_id = $1 AND source_text = 'Bye' ORDER BY origin`, tmID)
	if err != nil {
		t.Fatalf("read the Bye entries: %v", err)
	}
	var bye []string
	for byeRows.Next() {
		var origin, target, createdBy string
		if err := byeRows.Scan(&origin, &target, &createdBy); err != nil {
			t.Fatalf("scan a Bye entry: %v", err)
		}
		bye = append(bye, origin+"|"+target+"|"+createdBy)
	}
	if err := byeRows.Err(); err != nil {
		t.Fatalf("read the Bye entries: %v", err)
	}
	if want := []string{"editor|Hasta luego|", "import|Adiós|translator01"}; len(bye) != 2 || bye[0] != want[0] || bye[1] != want[1] {
		t.Errorf("Bye entries = %q, want the editor's own entry beside the untouched import %q", bye, want)
	}

	// Save to TM's "already up to date" check reads the entry with a creator.
	got, err := q.ListConfirmedTMEntryHashes(ctx, db.ListConfirmedTMEntryHashesParams{
		TmIds: []int64{tmID}, SourceLanguage: "en", TargetLanguage: "es", SourceHashes: []string{md5Hex("Hello")},
	})
	if err != nil {
		t.Fatalf("ListConfirmedTMEntryHashes: %v", err)
	}
	if len(got) != 1 || got[0].TargetHash != md5Hex("Hola de nuevo") {
		t.Errorf("confirmed entry hashes = %+v, want the entry with a creator", got)
	}
}

// seedEditorEntry inserts a confirmed entry with the given creator and origin.
func seedEditorEntry(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tmID int64, source, target, createdBy string, origin db.TmEntryOrigin) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
	                                                            source_hash, target_hash, created_by, updated_by, tu_id, origin)
		VALUES ($1, 'en', 'es', $2, $3, md5($2), md5($3), $4, $4, '', $5)`, tmID, source, target, createdBy, origin); err != nil {
		t.Fatalf("seed editor entry %q: %v", source, err)
	}
}

// assertHistoryTargets checks an entry's history, newest first.
func assertHistoryTargets(t *testing.T, ctx context.Context, q db.Querier, entryID int64, want ...string) {
	t.Helper()
	history, err := q.ListTMEntryHistory(ctx, entryID)
	if err != nil {
		t.Fatalf("ListTMEntryHistory: %v", err)
	}
	got := make([]string, len(history))
	for i, h := range history {
		got[i] = h.TargetText
	}
	if len(got) != len(want) {
		t.Fatalf("history targets = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("history targets = %q, want %q", got, want)
		}
	}
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
