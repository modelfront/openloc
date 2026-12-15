package translation_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// termConcept stores one concept in tb with an en source term and es target
// terms, each approved.
func (f *panelFixture) termConcept(t *testing.T, tb db.TermBasis, source string, targets ...string) {
	t.Helper()
	ctx := context.Background()
	c, err := f.q.CreateTermConcept(ctx, db.CreateTermConceptParams{TermBaseID: tb.ID})
	if err != nil {
		t.Fatalf("CreateTermConcept: %v", err)
	}
	add := func(lang, text string) {
		if _, err := f.q.CreateTerm(ctx, db.CreateTermParams{ConceptID: c.ID, Language: lang, Text: text, Status: "approved"}); err != nil {
			t.Fatalf("CreateTerm(%q): %v", text, err)
		}
	}
	add("en", source)
	for _, tgt := range targets {
		add("es", tgt)
	}
}

// assignedTermBase is a term base assigned to the fixture project's settings
// for en→es.
func (f *panelFixture) assignedTermBase(t *testing.T) db.TermBasis {
	t.Helper()
	tb := testutil.SeedTermBase(t, f.q, f.tenantID, "Panel terms", "en", "es")
	if _, err := f.q.CreateSettingsTermAssignment(context.Background(), db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TermBaseID: tb.ID,
		SourceLanguage: "en", TargetLanguage: "es", Mode: "read",
	}); err != nil {
		t.Fatalf("CreateSettingsTermAssignment: %v", err)
	}
	return tb
}

// A TM match whose source differs from the segment's only in a termbase term
// shows, and inserts, the new term's approved translation. When the new term
// has two approved translations the match keeps its own.
func TestIntegrationPanelInsert_TMMatchTakesSegmentTerms(t *testing.T) {
	f := newPanelFixture(t, "PanelInsertTerms")
	tm := f.assignedTM(t)
	tb := f.assignedTermBase(t)
	f.termConcept(t, tb, "printer", "impresora")
	f.termConcept(t, tb, "scanner", "escáner")
	f.termConcept(t, tb, "monitor", "monitor", "pantalla")
	f.tmEntry(t, tm, "Connect the printer to the network today.", "Conecte hoy la impresora a la red.")

	tr := f.segment(t, "Connect the scanner to the network today.", 1)
	m := f.tmMatches(t, "Connect the scanner to the network today.")[0]
	if m.TargetText != "Conecte hoy la escáner a la red." || m.PlaceablesReplaced != 1 {
		t.Fatalf("match target = %q (%d replaced), want the scanner's translation (1 replaced)", m.TargetText, m.PlaceablesReplaced)
	}
	code, saved, body := f.draft(t, tr, m.TargetText, m.InsertToken, tr.UpdatedAt.Time)
	if code != http.StatusOK {
		t.Fatalf("draft with TM token: %d %s", code, body)
	}
	if saved.Status == db.TranslationStatusApproved {
		t.Error("a fuzzy insert was approved")
	}

	two := f.tmMatches(t, "Connect the monitor to the network today.")[0]
	if two.TargetText != "Conecte hoy la impresora a la red." || two.PlaceablesReplaced != 0 {
		t.Errorf("match target = %q (%d replaced), want the entry's own target: the monitor has two translations",
			two.TargetText, two.PlaceablesReplaced)
	}
}
