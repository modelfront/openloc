package file_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/parser"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// statusUnit is one trans-unit of a status-carrying XLIFF.
type statusUnit struct {
	key, source, target string
	state               string // "" = no state attribute
	approval            string // openloc:approval, "" = none
	locked              bool   // openloc:locked="yes", as OpenLoc's export writes a lock
}

func buildStatusXLIFF(units []statusUnit) string {
	body := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff" version="1.2">
  <file original="test.txt" source-language="en" target-language="fr" datatype="plaintext"><body>
`
	for _, u := range units {
		approval, state := "", ""
		if u.approval != "" {
			approval = fmt.Sprintf(` openloc:approval="%s"`, u.approval)
		}
		if u.locked {
			approval += ` openloc:locked="yes"`
		}
		if u.state != "" {
			state = fmt.Sprintf(` state="%s"`, u.state)
		}
		body += fmt.Sprintf("    <trans-unit id=%q%s><source>%s</source><target%s>%s</target></trans-unit>\n",
			u.key, approval, u.source, state, u.target)
	}
	return body + "  </body></file>\n</xliff>"
}

type statusReimportResult struct {
	Updated           int  `json:"updated"`
	StatusChanged     int  `json:"status_changed"`
	Locked            int  `json:"locked"`
	Unlocked          int  `json:"unlocked"`
	LocksNotApplied   int  `json:"locks_not_applied"`
	SkippedLocked     int  `json:"skipped_locked"`
	SkippedApproved   int  `json:"skipped_approved"`
	SkippedUnlock     int  `json:"skipped_unlock"`
	UntouchedNoChange int  `json:"untouched_no_change"`
	ForceRequired     bool `json:"force_required"`
	Applied           bool `json:"applied"`
}

func decodeStatusResult(t *testing.T, body []byte) statusReimportResult {
	t.Helper()
	var resp struct {
		Data statusReimportResult `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode: %v (body: %s)", err, body)
	}
	return resp.Data
}

// Import XLIFF applies the file's status: a confirmation raises an unchanged
// segment (to Auto-approved under the auto marker, keeping its editor), a
// review level confirms without locking, the file's lock adds a lock, also to
// a changed text, a changed text is an edit from outside OpenLoc (so Approved
// from the file even under an auto marker), a file without status leaves the
// segment alone, and a segment locked in OpenLoc that the file keeps locked is
// skipped. An approval from the file stays out of TM (file_import), but a
// person's approval the file only locks stays a person's. The project event
// carries the counts.
func TestIntegrationReimportXLIFF_AppliesFileStatus(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportStatus", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "raise", SourceText: "Raise", ActiveText: "Monter", Status: db.TranslationStatusNeedsReview},
		{Key: "auto", SourceText: "Auto", ActiveText: "Auto fr", Status: db.TranslationStatusAutoApproved},
		{Key: "lock", SourceText: "Lock", ActiveText: "Verrou", Status: db.TranslationStatusApproved},
		{Key: "edit", SourceText: "Edit", ActiveText: "Ancien", Status: db.TranslationStatusNeedsReview},
		{Key: "edit-auto", SourceText: "Edit auto", ActiveText: "Ancien auto", Status: db.TranslationStatusNeedsReview},
		{Key: "nostate", SourceText: "No state", ActiveText: "Sans état", Status: db.TranslationStatusNeedsReview},
		{Key: "locked-row", SourceText: "Locked", ActiveText: "Bloqué", Status: db.TranslationStatusApproved, Locked: true},
		{Key: "raise-auto", SourceText: "Raise auto", ActiveText: "Monter auto", Status: db.TranslationStatusNeedsReview},
		{Key: "edit-lock", SourceText: "Edit lock", ActiveText: "Ancien verrou", Status: db.TranslationStatusNeedsReview},
		{Key: "review", SourceText: "Review", ActiveText: "Revue", Status: db.TranslationStatusNeedsReview},
		{Key: "auto-lowered", SourceText: "Auto lowered", ActiveText: "Auto bas", Status: db.TranslationStatusAutoApproved},
	})
	xliff := buildStatusXLIFF([]statusUnit{
		{"raise", "Raise", "Monter", "translated", "", false},
		{"auto", "Auto", "Auto fr", "translated", "auto", false},
		{"lock", "Lock", "Verrou", "signed-off", "human", true},
		{"edit", "Edit", "Nouveau", "translated", "", false},
		{"edit-auto", "Edit auto", "Nouveau auto", "translated", "auto", false},
		{"nostate", "No state", "Sans état", "", "", false},
		{"locked-row", "Locked", "Bloqué revu", "signed-off", "", true},
		{"raise-auto", "Raise auto", "Monter auto", "translated", "auto", false},
		{"edit-lock", "Edit lock", "Nouveau verrou", "signed-off", "", true},
		{"review", "Review", "Revue", "signed-off", "", false},
		{"auto-lowered", "Auto lowered", "Auto bas", "needs-review-translation", "auto", false},
	})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	res := decodeStatusResult(t, rec.Body.Bytes())
	want := statusReimportResult{Updated: 3, StatusChanged: 5, Locked: 2, SkippedLocked: 1, UntouchedNoChange: 2, Applied: true}
	if res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}

	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for key, w := range map[string]struct {
		status  string
		locked  bool
		history []string
	}{
		"raise":      {"approved", false, []string{"approved"}},
		"auto":       {"auto_approved", false, []string{}},
		"lock":       {"approved", true, []string{"approved"}},
		"edit":       {"approved", false, []string{"file_import", "approved"}},
		"edit-auto":  {"approved", false, []string{"file_import", "approved"}},
		"nostate":    {"needs_review", false, []string{}},
		"locked-row": {"approved", true, []string{}},
		"raise-auto": {"auto_approved", false, []string{"auto_approved"}},
		"edit-lock":  {"approved", true, []string{"file_import", "approved"}},
		"review":     {"approved", false, []string{"approved"}},
		// The auto marker on an unconfirmed target never raises it.
		"auto-lowered": {"needs_review", false, []string{"unconfirmed"}},
	} {
		r := got[key]
		if r.Status != w.status || r.Locked != w.locked || !slices.Equal(r.History, w.history) {
			t.Errorf("%s: status=%s locked=%v history=%v, want %s locked=%v history=%v",
				key, r.Status, r.Locked, r.History, w.status, w.locked, w.history)
		}
	}
	for _, key := range []string{"raise", "edit", "edit-auto", "edit-lock", "review"} {
		if r := got[key]; r.EditedBy == nil || *r.EditedBy != fx.AdminID || r.ConfirmedVia != "file_import" {
			t.Errorf("%s: edited_by=%v confirmed_via=%s, want the importer and file_import", key, r.EditedBy, r.ConfirmedVia)
		}
	}
	if r := got["lock"]; r.ConfirmedVia != "user" {
		t.Errorf("lock: confirmed_via=%s, want a person's approval to stay user", r.ConfirmedVia)
	}
	if r := got["raise-auto"]; r.EditedBy != nil {
		t.Errorf("raise-auto: edited_by=%d, want none: the machine's approval keeps the row's editor", *r.EditedBy)
	}

	// Every history row keeps the file's own attributes. A lock change is on
	// one row: the file_import row of a new text, else the status row, which
	// is lock_only when the status stays.
	if got, want := importHistoryDetails(t, pool, fx.FileID), map[string]string{
		"raise/approved":           "state=translated locked=false unlocked=false lock_only=false",
		"lock/approved":            "state=signed-off locked=true unlocked=false lock_only=true",
		"edit/file_import":         "state=translated locked=false unlocked=false lock_only=",
		"edit/approved":            "state=translated locked=false unlocked=false lock_only=false",
		"edit-auto/file_import":    "state=translated locked=false unlocked=false lock_only=",
		"edit-auto/approved":       "state=translated locked=false unlocked=false lock_only=false",
		"raise-auto/auto_approved": "state=translated locked=false unlocked=false lock_only=false",
		"edit-lock/file_import":    "state=signed-off locked=true unlocked=false lock_only=",
		"edit-lock/approved":       "state=signed-off locked=false unlocked=false lock_only=false",
		"review/approved":          "state=signed-off locked=false unlocked=false lock_only=false",
		"auto-lowered/unconfirmed": "state=needs-review-translation locked=false unlocked=false lock_only=false",
	}; !maps.Equal(got, want) {
		t.Errorf("import history details:\n got %v\nwant %v", got, want)
	}

	var details struct {
		StatusChanged int `json:"status_changed"`
		Locked        int `json:"locked"`
	}
	_, raw := reimportEvent(t, pool, fx.FileID, &details)
	if details.StatusChanged != 5 || details.Locked != 2 {
		t.Errorf("event details = %s, want status_changed 5 and locked 2", raw)
	}
}

// importHistoryDetails reads the history rows Import XLIFF wrote on the
// file, keyed "segment/kind", with the details the History panel reads.
func importHistoryDetails(t *testing.T, pool *pgxpool.Pool, fileID int64) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT s.segment_key || '/' || h.kind,
		       format('state=%s locked=%s unlocked=%s lock_only=%s',
		              coalesce(h.details->'attributes'->>'state', ''), coalesce(h.details->>'locked', ''),
		              coalesce(h.details->>'unlocked', ''), coalesce(h.details->>'lock_only', ''))
		FROM translation_history h
		JOIN translations t ON t.id = h.translation_id
		JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND h.details->>'source' = 'xliff_reimport'`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]string, error) {
		var kv [2]string
		err := r.Scan(&kv[0], &kv[1])
		return kv, err
	})
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(got))
	for _, kv := range got {
		out[kv[0]] = kv[1]
	}
	return out
}

// A file that lowers an Approved segment asks first, like an overwrite, and
// lowers it once forced.
func TestIntegrationReimportXLIFF_LoweringApprovedNeedsForce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportLower", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusApproved},
	})
	xliff := buildStatusXLIFF([]statusUnit{{"u1", "Hello", "Bonjour", "needs-review-translation", "", false}})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); !res.ForceRequired || res.Applied || res.SkippedApproved != 1 {
		t.Fatalf("without force: %+v, want force required and nothing applied", res)
	}
	if r := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")["u1"]; r.Status != "approved" {
		t.Fatalf("without force the status changed to %s", r.Status)
	}

	rec = testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", "true"),
		"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); !res.Applied || res.StatusChanged != 1 {
		t.Fatalf("with force: %+v, want one status change applied", res)
	}
	r := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")["u1"]
	if r.Status != "needs_review" || !slices.Equal(r.History, []string{"unconfirmed"}) {
		t.Errorf("with force: status=%s history=%v, want needs_review [unconfirmed]", r.Status, r.History)
	}
}

// Locking is a manager's decision: a project manager's import applies the
// lock the file gives; a linguist's approves the segment but leaves it
// unlocked, and says so. Either way the status changed, so the history row
// is a status row, not lock_only, and carries the lock the import added.
func TestIntegrationReimportXLIFF_OnlyManagersLock(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	for i, tc := range []struct {
		role            string
		wantLocked      bool
		locked, notLock int
		history         string
	}{
		{"project_manager", true, 1, 0, "state=final locked=true unlocked=false lock_only=false"},
		{"linguist", false, 0, 1, "state=final locked=false unlocked=false lock_only=false"},
	} {
		t.Run(tc.role, func(t *testing.T) {
			fx := seedReimportFixture(t, pool, q, fmt.Sprintf("ReimportLock%d", i), "P", []string{"fr"}, "fr", []reimportFixtureRow{
				{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
			})
			user := testutil.SeedUserWithRole(t, q, fx.TenantID, fmt.Sprintf("lock%d@test.com", i), "pass", tc.role)
			job := testutil.SeedJob(t, q, fx.FileID, "fr")
			testutil.SeedJobStep(t, q, fx.SettingsProfileID, job.ID, &user.ID)
			xliff := buildStatusXLIFF([]statusUnit{{"u1", "Hello", "Bonjour", "final", "", true}})

			rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
				"reimport.xliff", xliff, user.ID, fx.TenantID, tc.role)
			testutil.AssertStatus(t, rec, http.StatusOK)
			res := decodeStatusResult(t, rec.Body.Bytes())
			if !res.Applied || res.StatusChanged != 1 || res.Locked != tc.locked || res.LocksNotApplied != tc.notLock {
				t.Errorf("result %+v, want one status change, locked %d, locks not applied %d", res, tc.locked, tc.notLock)
			}
			if r := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")["u1"]; r.Status != "approved" || r.Locked != tc.wantLocked {
				t.Errorf("status=%s locked=%v, want approved and locked=%v", r.Status, r.Locked, tc.wantLocked)
			}
			if got, want := importHistoryDetails(t, pool, fx.FileID), map[string]string{"u1/approved": tc.history}; !maps.Equal(got, want) {
				t.Errorf("import history details = %v, want %v", got, want)
			}
		})
	}
}

// A status-only change whose row another user opens between the diff and the
// write is skipped as held: no status, no lock, no history, and the counts
// move from status_changed and locked to skipped_held.
func TestIntegrationReimportXLIFF_HoldTakenBeforeStatusWrite(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := seedReimportFixture(t, pool, q, "ReimportStatusHeld", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusNeedsReview},
	})
	job := testutil.SeedJob(t, q, fx.FileID, "fr")
	req := fx.request(parser.Segment{Key: "u1", Text: "Hello", Target: "Bonjour", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true, Locked: true}})
	req.CanLock = true
	req.BeforeWrite = func(context.Context, pgx.Tx) error {
		holdRow(t, q, fx, job.ID, "u1", fx.MemberID)
		return nil
	}
	res, err := file.Reimport(ctx, pool, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusChanged != 0 || res.Locked != 0 || res.SkippedHeld != 1 || !res.Applied {
		t.Errorf("result %+v, want the held row counted as skipped_held only", res)
	}
	r := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")["u1"]
	if r.Status != "needs_review" || r.Locked || len(r.History) != 0 {
		t.Errorf("held row: status=%s locked=%v history=%v, want it untouched", r.Status, r.Locked, r.History)
	}
}

// The AI assistant's approval comes back as the assistant's, so it stays out
// of TM; a changed text is an approval from the file, and a person's approval
// stays a person's when the file only adds a lock.
func TestIntegrationReimportXLIFF_AssistantApproval(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportAssistant", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "same", SourceText: "Same", ActiveText: "Pareil", Status: db.TranslationStatusNeedsReview},
		{Key: "edited", SourceText: "Edited", ActiveText: "Avant", Status: db.TranslationStatusNeedsReview},
		{Key: "person-locked", SourceText: "Person", ActiveText: "Personne", Status: db.TranslationStatusApproved},
	})
	xliff := buildStatusXLIFF([]statusUnit{
		{"same", "Same", "Pareil", "translated", "assistant", false},
		{"edited", "Edited", "Après", "translated", "assistant", false},
		{"person-locked", "Person", "Personne", "signed-off", "assistant", true},
	})
	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)

	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	if r := got["same"]; r.Status != "approved" || r.ConfirmedVia != "assistant" {
		t.Errorf("same: status=%s confirmed_via=%s, want approved by the assistant", r.Status, r.ConfirmedVia)
	}
	if r := got["edited"]; r.Status != "approved" || r.ConfirmedVia != "file_import" {
		t.Errorf("edited: status=%s confirmed_via=%s, want approved from the file", r.Status, r.ConfirmedVia)
	}
	if r := got["person-locked"]; r.Status != "approved" || !r.Locked || r.ConfirmedVia != "user" {
		t.Errorf("person-locked: status=%s locked=%v confirmed_via=%s, want a person's approval, locked", r.Status, r.Locked, r.ConfirmedVia)
	}
}
