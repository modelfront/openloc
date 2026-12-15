package file_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/parser"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A file that states a segment's status without locking it unlocks the
// segment, for anyone who may edit the file, as the editor's Unlock does, and
// its new text and status apply in the same import. Unlocking waits for the
// same confirmation as an overwrite: without force nothing is imported and
// the locked segments the file would unlock are counted. A segment the file
// keeps locked, or says nothing about, stays locked and untouched: a
// linguist's import, which may not lock, never turns a file's lock into an
// unlock.
func TestIntegrationReimportXLIFF_FileUnlocksLockedSegments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	for i, role := range []string{"project_manager", "linguist"} {
		t.Run(role, func(t *testing.T) {
			fx := seedReimportFixture(t, pool, q, fmt.Sprintf("ReimportUnlock%d", i), "P", []string{"fr"}, "fr", []reimportFixtureRow{
				{Key: "unlock-edit", SourceText: "Hi", ActiveText: "Salut", Status: db.TranslationStatusAutoApproved, Locked: true},
				{Key: "unlock-only", SourceText: "Thanks", ActiveText: "Merci", Status: db.TranslationStatusApproved, Locked: true},
				{Key: "keep-locked", SourceText: "Yes", ActiveText: "Oui", Status: db.TranslationStatusApproved, Locked: true},
				{Key: "no-state", SourceText: "No", ActiveText: "Non", Status: db.TranslationStatusApproved, Locked: true},
			})
			user := testutil.SeedUserWithRole(t, q, fx.TenantID, fmt.Sprintf("unlock%d@test.com", i), "pass", role)
			job := testutil.SeedJob(t, q, fx.FileID, "fr")
			testutil.SeedJobStep(t, q, fx.SettingsProfileID, job.ID, &user.ID)
			xliff := buildStatusXLIFF([]statusUnit{
				{"unlock-edit", "Hi", "Salut à tous", "translated", "", false},
				{"unlock-only", "Thanks", "Merci", "translated", "", false},
				{"keep-locked", "Yes", "Oui, bien sûr", "signed-off", "", true},
				{"no-state", "No", "Non, merci", "", "", false},
			})
			post := func(force string) statusReimportResult {
				t.Helper()
				rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", force),
					"reimport.xliff", xliff, user.ID, fx.TenantID, role)
				testutil.AssertStatus(t, rec, http.StatusOK)
				return decodeStatusResult(t, rec.Body.Bytes())
			}

			before := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
			if res := post(""); res.Applied || !res.ForceRequired || res.SkippedUnlock != 2 || res.Unlocked != 0 {
				t.Errorf("without force: %+v, want nothing applied, force required, 2 locked segments waiting to be unlocked", res)
			}
			if after := testutil.TranslationsByKey(t, pool, fx.FileID, "fr"); !reflect.DeepEqual(after, before) {
				t.Errorf("without force the import changed rows: before %+v, after %+v", before, after)
			}

			if res := post("true"); !res.Applied || res.Updated != 1 || res.StatusChanged != 1 || res.Unlocked != 2 || res.SkippedLocked != 2 || res.SkippedUnlock != 0 {
				t.Errorf("with force: %+v, want applied: 1 updated, 1 status change, 2 unlocked, 2 skipped as locked", res)
			}
			got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
			for key, w := range map[string]struct {
				status, text string
				locked       bool
				history      []string
			}{
				"unlock-edit": {"approved", "Salut à tous", false, []string{"file_import", "approved"}},
				"unlock-only": {"approved", "Merci", false, []string{"approved"}},
				"keep-locked": {"approved", "Oui", true, []string{}},
				"no-state":    {"approved", "Non", true, []string{}},
			} {
				r := got[key]
				if r.Status != w.status || r.Text != w.text || r.Locked != w.locked || !slices.Equal(r.History, w.history) {
					t.Errorf("%s: status=%s text=%q locked=%v history=%v, want %s %q locked=%v history=%v",
						key, r.Status, r.Text, r.Locked, r.History, w.status, w.text, w.locked, w.history)
				}
			}

			// The history says the import unlocked the segment, once: on the
			// new text's file_import row, or on a lock_only status row when the
			// text and the status stay.
			if got, want := importHistoryDetails(t, pool, fx.FileID), map[string]string{
				"unlock-edit/file_import": "state=translated locked=false unlocked=true lock_only=",
				"unlock-edit/approved":    "state=translated locked=false unlocked=false lock_only=false",
				"unlock-only/approved":    "state=translated locked=false unlocked=true lock_only=true",
			}; !reflect.DeepEqual(got, want) {
				t.Errorf("import history details:\n got %v\nwant %v", got, want)
			}

			// The project's history counts the unlocks.
			var details struct {
				Unlocked      int `json:"unlocked"`
				SkippedLocked int `json:"skipped_locked"`
			}
			_, raw := reimportEvent(t, pool, fx.FileID, &details)
			if details.Unlocked != 2 || details.SkippedLocked != 2 {
				t.Errorf("event details = %s, want unlocked 2 and skipped_locked 2", raw)
			}
		})
	}
}

// A segment the file would unlock, which another user opens between the diff
// and the write, is skipped as held: it stays locked, gets no history, and
// the counts move from unlocked to skipped_held.
func TestIntegrationReimportXLIFF_HoldTakenBeforeUnlock(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := seedReimportFixture(t, pool, q, "ReimportUnlockHeld", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusApproved, Locked: true},
	})
	job := testutil.SeedJob(t, q, fx.FileID, "fr")
	req := fx.request(parser.Segment{Key: "u1", Text: "Hello", Target: "Bonjour", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true}})
	req.CanLock, req.Force = true, true
	req.BeforeWrite = func(context.Context, pgx.Tx) error {
		holdRow(t, q, fx, job.ID, "u1", fx.MemberID)
		return nil
	}
	res, err := file.Reimport(ctx, pool, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Unlocked != 0 || res.StatusChanged != 0 || res.SkippedHeld != 1 || !res.Applied {
		t.Errorf("result %+v, want the held row counted as skipped_held only", res)
	}
	r := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")["u1"]
	if r.Status != "approved" || !r.Locked || len(r.History) != 0 {
		t.Errorf("held row: status=%s locked=%v history=%v, want it locked and untouched", r.Status, r.Locked, r.History)
	}
}

// keep_locks applies the rest of the file without force and leaves the locked
// segments it would unlock locked and untouched; the unforced report lists the
// keys waiting to be unlocked.
func TestIntegrationReimportXLIFF_KeepLocks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportKeepLocks", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "locked", SourceText: "Hi", ActiveText: "Salut", Status: db.TranslationStatusApproved, Locked: true},
		{Key: "open", SourceText: "Thanks", ActiveText: "Merci", Status: db.TranslationStatusNeedsReview},
	})
	xliff := buildStatusXLIFF([]statusUnit{
		{"locked", "Hi", "Salut à tous", "translated", "", false},
		{"open", "Thanks", "Merci beaucoup", "translated", "", false},
	})
	post := func(query string) []byte {
		t.Helper()
		rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", "")+query,
			"reimport.xliff", xliff, fx.AdminID, fx.TenantID, "admin")
		testutil.AssertStatus(t, rec, http.StatusOK)
		return rec.Body.Bytes()
	}

	var waiting struct {
		Data struct {
			Applied           bool     `json:"applied"`
			SkippedUnlockKeys []string `json:"skipped_unlock_keys"`
		} `json:"data"`
	}
	if body := post(""); json.Unmarshal(body, &waiting) != nil || waiting.Data.Applied || !slices.Equal(waiting.Data.SkippedUnlockKeys, []string{"locked"}) {
		t.Fatalf("without force: %s, want nothing applied and the locked key waiting to be unlocked", body)
	}
	if res := decodeStatusResult(t, post("&keep_locks=true")); !res.Applied || res.ForceRequired || res.Updated != 1 || res.SkippedLocked != 1 || res.Unlocked != 0 {
		t.Fatalf("keep_locks: %+v, want applied without force: 1 updated, 1 skipped as locked", res)
	}
	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	if r := got["locked"]; !r.Locked || r.Text != "Salut" || r.Status != "approved" || len(r.History) != 0 {
		t.Errorf("locked: %+v, want it locked and untouched", r)
	}
	if r := got["open"]; r.Text != "Merci beaucoup" || r.Status != "approved" {
		t.Errorf("open: %+v, want the file's text, approved", r)
	}
	var details struct {
		KeepLocks bool `json:"keep_locks"`
	}
	if _, raw := reimportEvent(t, pool, fx.FileID, &details); !details.KeepLocks {
		t.Errorf("event details = %s, want keep_locks true", raw)
	}
}

// A lock change on a segment the import leaves unconfirmed is in its history
// too. A new text records it on its file_import row: an unlock (u1, whose
// lost approval the new text explains) or a lock (u4). An unchanged text
// whose status stays gets a lock_only status row (u3), so a Draft is never
// recorded as losing an approval it never had; one whose status changes
// records the lock on its status row (u5). A new text with no lock change
// records none (u2).
func TestIntegrationReimportXLIFF_UnconfirmedLockChangesAreInHistory(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := seedReimportFixture(t, pool, q, "ReimportUnlockDraft", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello", ActiveText: "Bonjour", Status: db.TranslationStatusApproved, Locked: true},
		{Key: "u2", SourceText: "World", ActiveText: "Monde", Status: db.TranslationStatusNeedsReview},
		{Key: "u3", SourceText: "Draft", ActiveText: "Brouillon", Status: db.TranslationStatusNeedsReview, Locked: true},
		{Key: "u4", SourceText: "Lock", ActiveText: "Verrou", Status: db.TranslationStatusNeedsReview},
		{Key: "u5", SourceText: "Lower", ActiveText: "Baisser", Status: db.TranslationStatusApproved, Locked: true},
	})
	req := fx.request(
		parser.Segment{Key: "u1", Text: "Hello", Target: "Salut", Meta: &parser.SegmentMeta{StatusKnown: true}},
		parser.Segment{Key: "u2", Text: "World", Target: "Univers", Meta: &parser.SegmentMeta{StatusKnown: true}},
		parser.Segment{Key: "u3", Text: "Draft", Target: "Brouillon", Meta: &parser.SegmentMeta{StatusKnown: true}},
		parser.Segment{Key: "u4", Text: "Lock", Target: "Verrou neuf", Meta: &parser.SegmentMeta{StatusKnown: true, Locked: true}},
		parser.Segment{Key: "u5", Text: "Lower", Target: "Baisser", Meta: &parser.SegmentMeta{StatusKnown: true}},
	)
	req.CanLock, req.Force = true, true
	res, err := file.Reimport(ctx, pool, req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Updated != 3 || res.StatusChanged != 2 || res.Unlocked != 3 || res.Locked != 1 {
		t.Fatalf("result %+v, want applied: 3 updated, 2 status changes, 3 unlocked, 1 locked", res)
	}
	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for key, w := range map[string]struct {
		text    string
		locked  bool
		history []string
	}{
		"u1": {"Salut", false, []string{"file_import"}},
		"u2": {"Univers", false, []string{"file_import"}},
		"u3": {"Brouillon", false, []string{"unconfirmed"}},
		"u4": {"Verrou neuf", true, []string{"file_import"}},
		"u5": {"Baisser", false, []string{"unconfirmed"}},
	} {
		r := got[key]
		if r.Status != "needs_review" || r.Text != w.text || r.Locked != w.locked || !slices.Equal(r.History, w.history) {
			t.Errorf("%s: status=%s text=%q locked=%v history=%v, want needs_review %q locked=%v history=%v",
				key, r.Status, r.Text, r.Locked, r.History, w.text, w.locked, w.history)
		}
	}
	if got, want := importHistoryDetails(t, pool, fx.FileID), map[string]string{
		"u1/file_import": "state= locked=false unlocked=true lock_only=",
		"u2/file_import": "state= locked=false unlocked=false lock_only=",
		"u3/unconfirmed": "state= locked=false unlocked=true lock_only=true",
		"u4/file_import": "state= locked=true unlocked=false lock_only=",
		"u5/unconfirmed": "state= locked=false unlocked=true lock_only=false",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("import history details:\n got %v\nwant %v", got, want)
	}
}
