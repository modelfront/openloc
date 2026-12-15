package file

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

// diffOptions: force applies the changes that wait for confirmation,
// keepLocks leaves the locked segments the file unlocks locked, canLock lets
// the file's locks apply, confirmChanged confirms a changed text the file
// gives no status for. rejected holds the keys of rows the reader refused:
// their segments are neither changed nor missing.
type diffOptions struct {
	force, keepLocks, canLock, confirmChanged bool
	rejected                                  map[string]bool
}

// rejectedKeys is the set of keys of the rows the reader refused.
func rejectedKeys(rows []RejectedRow) map[string]bool {
	keys := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Key != "" {
			keys[r.Key] = true
		}
	}
	return keys
}

// computeReimportDiff classifies each existing (file, target_language)
// translation row against the incoming XLIFF and produces both the user-facing
// counts and the queue of writes to apply.
//
// Rows match incoming segments by key: row.segment_key = incoming.Key, the
// trans-unit id the bilingual export wrote.
//
// Classification per matched row (planReimportChange decides the status):
//   - incoming target empty + rich empty  → untouched_no_change (R4: no wipe),
//     except an SDLXLIFF segment emptied in Trados (sdlClearsTarget), which
//     is a text change to no text
//   - same text, status and lock          → untouched_no_change
//   - row locked, file keeps it locked    → skipped_locked
//     or says nothing about its status,
//     or keepLocks
//   - another user has the row open       → skipped_held
//   - lowers an approved row && !force    → skipped_approved (sets force_required)
//   - unlocks a locked row && !force      → skipped_unlock (sets force_required)
//   - otherwise                           → update queued: updated for a new
//     text, status_changed for a status or lock alone
//
// Unmatched rows → missing_from_upload. Unmatched incoming → extra_in_upload.
//
// Pure function — no DB calls. Safe to unit-test without a database.
func computeReimportDiff(
	rows []db.ListTranslationsByFileForReimportRow,
	incoming []parser.Segment,
	opts diffOptions,
) (*ReimportResult, []reimportPlan) {
	// Changes is a JSON list the preview reads: empty, never null.
	result := &ReimportResult{Changes: []ReimportChangeRow{}}
	var plan []reimportPlan

	incomingIdxByKey := make(map[string]int, len(incoming))
	for i, s := range incoming {
		if s.Key != "" {
			incomingIdxByKey[s.Key] = i
		}
	}
	// The incoming segments some row claimed; the rest are extras.
	matchedIncoming := make(map[int]bool, len(incoming))

	for _, row := range rows {
		rowKey := ptr.Deref(row.SegmentKey)
		idx, ok := incomingIdxByKey[rowKey]
		if !ok && opts.rejected[rowKey] {
			continue
		}
		if !ok {
			result.MissingFromUpload++
			if rowKey != "" {
				appendCapped(&result.MissingFromUploadKeys, &result.MissingFromUploadTruncated, rowKey)
			}
			continue
		}
		matchedIncoming[idx] = true
		seg := incoming[idx]

		if !seg.HasTarget() && !sdlClearsTarget(row, seg) {
			result.UntouchedNoChange++
			continue
		}

		change := planReimportChange(row, seg, !sameTarget(row, seg), opts.canLock, opts.confirmChanged)
		if change.lockNotApplied {
			result.LocksNotApplied++
			appendCapped(&result.LocksNotAppliedKeys, &result.LocksNotAppliedTruncated, rowKey)
		}
		if !change.changed {
			result.UntouchedNoChange++
			continue
		}

		if row.Locked && (!change.unlocks || opts.keepLocks) {
			result.SkippedLocked++
			appendCapped(&result.SkippedLockedKeys, &result.SkippedLockedTruncated, rowKey)
			continue
		}

		if row.HeldByOther {
			result.SkippedHeld++
			appendCapped(&result.SkippedHeldKeys, &result.SkippedHeldTruncated, rowKey)
			continue
		}

		if (change.lowers || change.unlocks) && !opts.force {
			if change.lowers {
				result.SkippedApproved++
				appendCapped(&result.SkippedApprovedKeys, &result.SkippedApprovedTruncated, rowKey)
			}
			if change.unlocks {
				result.SkippedUnlock++
				appendCapped(&result.SkippedUnlockKeys, &result.SkippedUnlockTruncated, rowKey)
			}
			result.ForceRequired = true
			continue
		}

		p := reimportPlan{
			translationID: row.TranslationID,
			key:           rowKey,
			change:        change,
			newText:       seg.Target,
			newRichText:   ptr.NilIfZero(seg.TargetRichText),
			locks:         change.locked && !row.Locked,
			preview:       changePreview(row, seg.Target, seg.TargetRichText, change),
		}
		plan = append(plan, p)
		result.plan(p)
	}

	// Extras: incoming segments no row claimed.
	for i, seg := range incoming {
		if matchedIncoming[i] {
			continue
		}
		result.ExtraInUpload++
		appendCapped(&result.ExtraInUploadKeys, &result.ExtraInUploadTruncated, seg.Key)
	}

	result.Snapshot = rowsSnapshot(rows, incomingIdxByKey)
	return result, plan
}

// sameTarget reports whether the incoming target equals the row's text,
// comparing inline tags when the file has them.
func sameTarget(row db.ListTranslationsByFileForReimportRow, seg parser.Segment) bool {
	if seg.TargetRichText != "" {
		return seg.Target == ptr.Deref(row.ActiveText) && parser.XLIFFRichTextEqual(seg.TargetRichText, ptr.Deref(row.ActiveRichText))
	}
	return seg.Target == ptr.Deref(row.ActiveText)
}

// plan counts a queued write in Updated or StatusChanged, in Locked when the
// write adds a lock, and in ApprovedOverwritten when it lowers an Approved row.
func (r *ReimportResult) plan(p reimportPlan) {
	if p.change.textChanged {
		r.Updated++
	} else {
		r.StatusChanged++
	}
	if p.locks {
		r.Locked++
	}
	if p.change.unlocks {
		r.Unlocked++
	}
	if p.change.lowers {
		r.ApprovedOverwritten++
	}
	r.addChange(p.preview)
}

// unplan takes a queued write back and counts it as held: another user opened
// the row after the diff read it.
func (r *ReimportResult) unplan(p reimportPlan) {
	if p.change.textChanged {
		r.Updated--
	} else {
		r.StatusChanged--
	}
	if p.locks {
		r.Locked--
	}
	if p.change.unlocks {
		r.Unlocked--
	}
	if p.change.lowers {
		r.ApprovedOverwritten--
	}
	r.SkippedHeld++
	appendCapped(&r.SkippedHeldKeys, &r.SkippedHeldTruncated, p.key)
	r.dropChange(p.key)
}

// rowsSnapshot hashes whether each row the upload matches is approved by a
// person and whether it is locked, in translation order: what force and
// keep_locks decide over. An AI approval is not one (force does not guard
// it), so a person confirming it changes the snapshot. Work on other rows, or
// a status change short of an approval, leaves it as it was.
func rowsSnapshot(rows []db.ListTranslationsByFileForReimportRow, matched map[string]int) string {
	ordered := make([]db.ListTranslationsByFileForReimportRow, 0, len(matched))
	for _, r := range rows {
		if _, ok := matched[ptr.Deref(r.SegmentKey)]; ok {
			ordered = append(ordered, r)
		}
	}
	slices.SortFunc(ordered, func(a, b db.ListTranslationsByFileForReimportRow) int {
		switch {
		case a.TranslationID < b.TranslationID:
			return -1
		case a.TranslationID > b.TranslationID:
			return 1
		}
		return 0
	})
	h := sha256.New()
	for _, r := range ordered {
		fmt.Fprintf(h, "%d:%t:%t;", r.TranslationID, r.Status == db.TranslationStatusApproved, r.Locked)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// sdlClearsTarget reports an SDLXLIFF segment a translator emptied in Trados.
// OpenLoc's download writes a segment's state (conf, origin) only when it has
// text, and drops it and Trados' edit record from a segment it leaves empty
// (parser.clearSDLSegRecord). Deleting the text keeps that state; Trados'
// "clear target" drops it and writes when it edited the segment (modified_on)
// instead. Either means a deletion. A target that was empty in the download
// and that nobody edited has neither, and leaves the row as it is.
func sdlClearsTarget(row db.ListTranslationsByFileForReimportRow, seg parser.Segment) bool {
	if seg.HasTarget() || seg.Meta == nil || seg.Meta.Raw["dialect"] != "sdlxliff" || ptr.Deref(row.ActiveText) == "" {
		return false
	}
	raw := seg.Meta.Raw
	return raw["conf"] != "" || raw["origin"] != "" || raw["modified_on"] != ""
}
