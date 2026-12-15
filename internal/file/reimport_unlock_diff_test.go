package file

import (
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
)

// The file's lock decides: a stated status without a lock unlocks a locked
// segment for any importer, once forced (without force the import waits and
// counts it); a file that keeps the lock leaves it locked, also when the
// importer may not lock (that importer's file lock is dropped, never turned
// into an unlock).
func TestComputeReimportDiff_FileLockDecidesUnlock(t *testing.T) {
	locked := rowSpec{key: "u1", status: db.TranslationStatusApproved, locked: true, activeText: "Same"}
	for _, tc := range []struct {
		name         string
		fileLocked   bool
		canLock      bool
		wantUnlocked int
		wantSkipped  int
	}{
		{"file unlocks, manager", false, true, 1, 0},
		{"file unlocks, linguist", false, false, 1, 0},
		{"file locks, manager", true, true, 0, 0},
		{"file locks, linguist", true, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			incoming := []parser.Segment{{Key: "u1", Target: "Same", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true, Locked: tc.fileLocked}}}
			waiting, waitingPlan := computeReimportDiff(rowsFromFixtures(locked), incoming, diffOptions{canLock: tc.canLock})
			if waiting.SkippedUnlock != tc.wantUnlocked || waiting.ForceRequired != (tc.wantUnlocked == 1) || waiting.Unlocked != 0 || len(waitingPlan) != 0 {
				t.Fatalf("without force: result %+v, plan %d; want %d waiting to unlock, nothing planned", waiting, len(waitingPlan), tc.wantUnlocked)
			}
			if tc.wantUnlocked == 1 && (!slices.Equal(waiting.SkippedUnlockKeys, []string{"u1"}) || len(waiting.SkippedApprovedKeys) != 0) {
				t.Errorf("without force: unlock keys %v, approved keys %v; want u1 listed as waiting to unlock only", waiting.SkippedUnlockKeys, waiting.SkippedApprovedKeys)
			}
			result, plan := computeReimportDiff(rowsFromFixtures(locked), incoming, diffOptions{force: true, canLock: tc.canLock})
			if result.Unlocked != tc.wantUnlocked || result.SkippedLocked != tc.wantSkipped || len(plan) != tc.wantUnlocked {
				t.Fatalf("result %+v, plan %d; want unlocked %d, skipped %d", result, len(plan), tc.wantUnlocked, tc.wantSkipped)
			}
			if tc.wantUnlocked == 1 {
				if p := plan[0]; p.change.locked || !p.change.unlocks || p.change.textChanged || p.change.status != db.TranslationStatusApproved || result.StatusChanged != 1 {
					t.Errorf("plan %+v, want an unlock-only status change that keeps Approved", p)
				}
			}
		})
	}
}

// A locked segment whose file keeps the lock is skipped when the text changed,
// for any importer.
func TestComputeReimportDiff_FileKeepsLock_NewTextSkipped(t *testing.T) {
	rows := rowsFromFixtures(rowSpec{key: "u1", status: db.TranslationStatusApproved, locked: true, activeText: "Old"})
	incoming := []parser.Segment{{Key: "u1", Target: "New", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true, Locked: true}}}
	for _, canLock := range []bool{true, false} {
		result, plan := computeReimportDiff(rows, incoming, diffOptions{force: true, canLock: canLock})
		if result.SkippedLocked != 1 || result.Unlocked != 0 || len(plan) != 0 {
			t.Errorf("canLock=%v: result %+v, plan %d; want skipped as locked, nothing planned", canLock, result, len(plan))
		}
	}
}

// Unlocking and editing an Approved segment in one import both unlocks and
// lowers it: without force it is counted as both and the import waits.
func TestComputeReimportDiff_UnlockWithNewTextOnApprovedNeedsForce(t *testing.T) {
	rows := rowsFromFixtures(rowSpec{key: "u1", status: db.TranslationStatusApproved, locked: true, activeText: "Old"})
	incoming := []parser.Segment{{Key: "u1", Target: "New", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true}}}

	result, plan := computeReimportDiff(rows, incoming, diffOptions{})
	if !result.ForceRequired || result.SkippedApproved != 1 || result.SkippedUnlock != 1 || result.Unlocked != 0 || len(plan) != 0 {
		t.Fatalf("without force: result %+v, plan %d; want force required, counted as approved and as unlock, nothing planned", result, len(plan))
	}
	if !slices.Equal(result.SkippedApprovedKeys, []string{"u1"}) || !slices.Equal(result.SkippedUnlockKeys, []string{"u1"}) {
		t.Errorf("approved keys %v, unlock keys %v; want u1 in both", result.SkippedApprovedKeys, result.SkippedUnlockKeys)
	}
	result, plan = computeReimportDiff(rows, incoming, diffOptions{force: true})
	if result.Unlocked != 1 || result.Updated != 1 || len(plan) != 1 || !plan[0].change.unlocks || plan[0].change.locked {
		t.Fatalf("with force: result %+v, plan %+v; want the row unlocked and updated", result, plan)
	}
}

// keepLocks leaves the locked segments the file would unlock locked and
// untouched, counted as skipped_locked, and applies the rest. Alone it needs no
// force; an Approved overwrite in the same file still waits for it.
func TestComputeReimportDiff_KeepLocks(t *testing.T) {
	rows := rowsFromFixtures(
		rowSpec{key: "locked", status: db.TranslationStatusApproved, locked: true, activeText: "Old"},
		rowSpec{key: "approved", status: db.TranslationStatusApproved, activeText: "Approved"},
		rowSpec{key: "draft", status: db.TranslationStatusNeedsReview, activeText: "Draft"},
	)
	unlocks := []parser.Segment{
		{Key: "locked", Target: "New", Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true}},
		{Key: "draft", Target: "Draft edited"},
	}

	result, plan := computeReimportDiff(rows, unlocks, diffOptions{keepLocks: true})
	if result.ForceRequired || result.SkippedLocked != 1 || result.SkippedUnlock != 0 || result.Unlocked != 0 ||
		result.Updated != 1 || len(plan) != 1 || plan[0].key != "draft" {
		t.Fatalf("keep locks: result %+v, plan %+v; want the locked row skipped as locked and the draft updated, no force", result, plan)
	}
	if !slices.Equal(result.SkippedLockedKeys, []string{"locked"}) {
		t.Errorf("skipped locked keys %v, want [locked]", result.SkippedLockedKeys)
	}

	lowers := append(slices.Clone(unlocks), parser.Segment{Key: "approved", Target: "Approved", Meta: &parser.SegmentMeta{StatusKnown: true}})
	result, plan = computeReimportDiff(rows, lowers, diffOptions{keepLocks: true})
	if !result.ForceRequired || result.SkippedApproved != 1 || result.SkippedUnlock != 0 || result.SkippedLocked != 1 || len(plan) != 1 {
		t.Fatalf("keep locks, approved lowered: result %+v, plan %d; want force required for the approved row only", result, len(plan))
	}
	result, plan = computeReimportDiff(rows, lowers, diffOptions{force: true, keepLocks: true})
	if result.ForceRequired || result.SkippedLocked != 1 || result.Unlocked != 0 || result.Updated != 1 || result.StatusChanged != 1 || len(plan) != 2 {
		t.Fatalf("keep locks with force: result %+v, plan %d; want the approved row lowered, the draft updated, the locked row kept", result, len(plan))
	}
	for _, p := range plan {
		if p.key == "locked" || p.change.unlocks {
			t.Errorf("plan %+v unlocks a row under keep locks", p)
		}
	}
}
