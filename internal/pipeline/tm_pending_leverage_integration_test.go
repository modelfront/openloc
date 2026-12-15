package pipeline_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// Pre-translation leverages a pending entry inside the project that wrote
// it, exact and fuzzy alike, and approves a pending exact match as it does a
// confirmed one. Another project on the same TM gets nothing from it, and
// neither does the writing project from a TM it only writes to.
func TestIntegrationTMPending_PretranslationLeveragesOnlyItsProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "LeverageCorp")
	tm := testutil.SeedTM(t, q, tenant.ID, "Shared TM")
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetTMSearch(tmSearchForPipeline(t, pool))

	newProject := func(name, mode string) db.Project {
		p := testutil.SeedProject(t, q, tenant.ID, name, "en", []string{"fr"})
		testutil.SeedTMAssignment(t, q, p.SettingsProfileID, tm.ID, mode, 1)
		return p
	}
	confirmIn := func(p db.Project) {
		_, trIDs := seedDoc(t, q, p.ID, "first.json", []string{"The red car is fast."})
		confirm(t, q, trIDs[0], "La voiture rouge est rapide.")
		if _, err := svc.SaveToTM(ctx, tenant.ID, trIDs[0]); err != nil {
			t.Fatalf("SaveToTM: %v", err)
		}
	}
	pretranslate := func(p db.Project) (exact, fuzzy db.Translation) {
		fileID, trIDs := seedDoc(t, q, p.ID, "second.json", []string{"The red car is fast.", "The red car is very fast."})
		if _, err := svc.TranslateFile(ctx, tenant.ID, fileID, "en", "fr", nil, pipeline.FullPipeline); err != nil {
			t.Fatalf("TranslateFile: %v", err)
		}
		return trByID(t, q, fileID, trIDs[0]), trByID(t, q, fileID, trIDs[1])
	}

	writer := newProject("Writer", "read_write")
	confirmIn(writer)
	exact, fuzzy := pretranslate(writer)
	if exact.ActiveText == nil || *exact.ActiveText != "La voiture rouge est rapide." || exact.Status != db.TranslationStatusApproved {
		t.Errorf("own project, exact: text %q status %s; want the pending entry's text, approved", ptr.Deref(exact.ActiveText), exact.Status)
	}
	if fuzzy.TmMatchPercent == nil || *fuzzy.TmMatchPercent >= 100 || fuzzy.ActiveText == nil {
		t.Errorf("own project, fuzzy: percent %d text %q; want a fuzzy fill from the pending entry", ptr.Deref(fuzzy.TmMatchPercent), ptr.Deref(fuzzy.ActiveText))
	}

	other := newProject("Other", "read_write")
	exact, fuzzy = pretranslate(other)
	if exact.TmMatchPercent != nil || fuzzy.TmMatchPercent != nil {
		t.Errorf("another project matched the pending entry: exact %d%%, fuzzy %d%%; want no TM match", ptr.Deref(exact.TmMatchPercent), ptr.Deref(fuzzy.TmMatchPercent))
	}

	writeOnly := newProject("Write only", "write")
	confirmIn(writeOnly)
	exact, _ = pretranslate(writeOnly)
	if exact.TmMatchPercent != nil {
		t.Errorf("a write-only TM gave its own pending entry back: %d%%; want no TM match", ptr.Deref(exact.TmMatchPercent))
	}
}
