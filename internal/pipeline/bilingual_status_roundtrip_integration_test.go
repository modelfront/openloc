package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type roundTripRow struct {
	status       string
	locked       bool
	text         string
	confirmedVia string
}

// assertNothingWritten checks an Import XLIFF response: want rows were matched
// and found unchanged, and nothing was written.
func assertNothingWritten(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	testutil.AssertStatus(t, rec, http.StatusOK)
	var res struct {
		Data struct {
			Updated           int  `json:"updated"`
			StatusChanged     int  `json:"status_changed"`
			Locked            int  `json:"locked"`
			UntouchedNoChange int  `json:"untouched_no_change"`
			Applied           bool `json:"applied"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if d := res.Data; d.Updated != 0 || d.StatusChanged != 0 || d.Locked != 0 || d.UntouchedNoChange != want || !d.Applied {
		t.Errorf("unchanged re-import: %+v, want all %d rows matched and nothing written", d, want)
	}
}

// A bilingual XLIFF keeps every status on the way back in: imported unchanged
// on the same task it changes nothing, and uploaded as a new file it brings
// Approved (from the file, or the assistant's), Auto-approved, locks and
// drafts along.
func TestIntegration_BilingualStatus_RoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupBilingualExportFixture(t, q, "statusrt", "en", []string{"fr"})
	seeded := map[string]struct {
		source string
		row    roundTripRow
	}{
		"line:1": {"Approved", roundTripRow{"approved", false, "Approuvé", "user"}},
		"line:2": {"Auto", roundTripRow{"auto_approved", false, "Auto fr", "user"}},
		"line:3": {"Locked", roundTripRow{"approved", true, "Verrouillé", "user"}},
		"line:4": {"Draft", roundTripRow{"needs_review", false, "Brouillon", "user"}},
		"line:5": {"Untranslated", roundTripRow{"needs_review", false, "", "user"}},
		"line:6": {"Assistant", roundTripRow{"approved", false, "Assistant fr", "assistant"}},
	}
	for i, key := range []string{"line:1", "line:2", "line:3", "line:4", "line:5", "line:6"} {
		s := seeded[key]
		seg := seedSegmentWithKey(t, q, fx.FileID, key, s.source, int32(i+1))
		tr := testutil.SeedTranslation(t, q, seg.ID, "fr", db.TranslationStatus(s.row.status))
		if s.row.text != "" {
			if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = $1, confirmed_via = $2 WHERE id = $3`, s.row.text, s.row.confirmedVia, tr.ID); err != nil {
				t.Fatal(err)
			}
		}
		if s.row.locked {
			if err := q.LockTranslation(ctx, tr.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	// uploaded: a new file's approvals are the file's, out of TM, except the
	// assistant's, which the file names.
	assertSeeded := func(t *testing.T, label string, fileID int64, uploaded bool) {
		t.Helper()
		got := testutil.TranslationsByKey(t, pool, fileID, "fr")
		for key, s := range seeded {
			want := s.row
			if uploaded && want.status != "needs_review" && want.confirmedVia == "user" {
				want.confirmedVia = "file_import"
			}
			g := got[key]
			if r := (roundTripRow{g.Status, g.Locked, g.Text, g.ConfirmedVia}); r != want {
				t.Errorf("%s %s: got %+v, want %+v", label, key, r, want)
			}
		}
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	data, _, err := svc.ExportBilingualXLIFF(ctx, fx.TenantID, fx.FileID, "en", "fr")
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	// Import XLIFF of the unchanged export: nothing to do.
	rec := testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=fr", fx.FileID),
		"statusrt_fr.xlf", string(data), fx.UserID, fx.TenantID, "owner")
	assertNothingWritten(t, rec, len(seeded))
	assertSeeded(t, "after re-import", fx.FileID, false)

	// The same file uploaded to another project arrives with the same statuses.
	project := testutil.SeedProject(t, q, fx.TenantID, "statusrt copy", "en", []string{"fr"})
	rec = testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID),
		"statusrt_fr.xlf", "application/octet-stream", string(data), fx.UserID, fx.TenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var up struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &up)
	assertSeeded(t, "after upload", up.Data.ID, true)
}

// A bilingual XLIFF whose approved segments carry `final` and no
// openloc:approval, as an older export writes them, imported by a manager:
// `final` is a review level, which confirms and does not lock, so nothing
// changes: Approved stays a person's approval and Auto-approved stays
// Auto-approved.
func TestIntegration_BilingualStatus_FinalWithoutApprovalType(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupBilingualExportFixture(t, q, "statusfinal", "en", []string{"fr"})
	for i, s := range []struct {
		key, source, text string
		status            db.TranslationStatus
	}{
		{"line:1", "Approved", "Approuvé", db.TranslationStatusApproved},
		{"line:2", "Auto", "Auto fr", db.TranslationStatusAutoApproved},
	} {
		seg := seedSegmentWithKey(t, q, fx.FileID, s.key, s.source, int32(i+1))
		tr := testutil.SeedTranslation(t, q, seg.ID, "fr", s.status)
		if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = $1 WHERE id = $2`, s.text, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	old := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="statusfinal.txt" source-language="en" target-language="fr" datatype="plaintext"><body>
    <trans-unit id="line:1"><source>Approved</source><target state="final">Approuvé</target></trans-unit>
    <trans-unit id="line:2"><source>Auto</source><target state="final">Auto fr</target></trans-unit>
  </body></file>
</xliff>`
	rec := testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=fr", fx.FileID),
		"statusfinal_fr.xlf", old, fx.UserID, fx.TenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for key, status := range map[string]string{"line:1": "approved", "line:2": "auto_approved"} {
		if r := got[key]; r.Status != status || r.Locked || r.ConfirmedVia != "user" || len(r.History) != 0 {
			t.Errorf("%s: %+v, want it unchanged: %s, unlocked, confirmed_via user, no history", key, r, status)
		}
	}
}

// An unchanged bilingual XLIFF imported back writes nothing: a TM fuzzy match,
// an approved TM exact match and an MT segment keep their status, origin, TM
// score and history.
func TestIntegration_BilingualStatus_UnchangedReimportKeepsTMMatch(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := setupBilingualExportFixture(t, q, "tmrt", "en", []string{"es"})
	tm := testutil.SeedTM(t, q, fx.TenantID, "Round-trip TM")
	unit := testutil.SeedTMEntry(t, q, tm.ID, "en", "es", "Double tap the left earbud.", "Toca dos veces el auricular izquierdo.")
	seed := func(pos int32, key, source, active string, kind db.TranslationHistoryKind, origin db.TranslationOrigin, percent *int16, status db.TranslationStatus) {
		t.Helper()
		seg := seedSegmentWithKey(t, q, fx.FileID, key, source, pos)
		tr := testutil.SeedTranslation(t, q, seg.ID, "es", db.TranslationStatusNeedsReview)
		opts := pipeline.AutomationEmitOpts{TranslationID: tr.ID, Kind: kind, Origin: origin, Text: &active, TmMatchPercent: percent}
		if kind == db.TranslationHistoryKindTm {
			opts.TmID, opts.TmEntryID = &unit.TmID, &unit.ID
		}
		if err := pipeline.EmitAutomationHistoryInTx(ctx, q, opts); err != nil {
			t.Fatalf("emit %s history: %v", key, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = $1, status = $2 WHERE id = $3`, active, status, tr.ID); err != nil {
			t.Fatalf("set target %s: %v", key, err)
		}
	}
	seed(1, "line:1", "Triple tap the right earbud.", "Toca tres veces el auricular derecho.",
		db.TranslationHistoryKindTm, db.TranslationOriginTm, ptr.To[int16](74), db.TranslationStatusNeedsReview)
	seed(2, "line:2", "Double tap the left earbud.", "Toca dos veces el auricular izquierdo.",
		db.TranslationHistoryKindTm, db.TranslationOriginTm, ptr.To[int16](100), db.TranslationStatusApproved)
	seed(3, "line:3", "Machine translated", "Traducido por máquina",
		db.TranslationHistoryKindMt, db.TranslationOriginMt, nil, db.TranslationStatusNeedsReview)

	before := testutil.TranslationsByKey(t, pool, fx.FileID, "es")
	if r := before["line:1"]; r.Origin != "tm" || r.MatchPercent != "74" {
		t.Fatalf("setup: line:1 = %+v, want a 74%% TM match", r)
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	data, _, err := svc.ExportBilingualXLIFF(ctx, fx.TenantID, fx.FileID, "en", "es")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if xml := string(data); !strings.Contains(xml, `state-qualifier="fuzzy-match"`) || !strings.Contains(xml, `<alt-trans`) ||
		!strings.Contains(xml, `>Toca tres veces el auricular derecho.</target>`) {
		t.Fatalf("setup: the export lacks the TM match or line:1's target:\n%s", data)
	}

	rec := testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=es", fx.FileID),
		"tmrt_es.xlf", string(data), fx.UserID, fx.TenantID, "owner")
	assertNothingWritten(t, rec, len(before))

	after := testutil.TranslationsByKey(t, pool, fx.FileID, "es")
	for key, b := range before {
		if a := after[key]; !reflect.DeepEqual(a, b) {
			t.Errorf("%s changed: before %+v, after %+v", key, b, a)
		}
	}
}
