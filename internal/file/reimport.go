package file

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/projectevents"
	"openloc/internal/ptr"
)

// ErrDuplicateXLIFFKeys signals that the uploaded XLIFF contains two or more
// `<trans-unit>` elements with the same composite key (id[:mid]). The handler
// should map this to a 400 Bad Request and surface the offending keys so the
// user can fix the upload.
//
// Why we reject instead of silently de-duplicating: a duplicate-key XLIFF lets
// only the LAST occurrence land. The first occurrence's edits are lost
// without any signal to the user — the worst possible failure mode for a
// round-trip flow. Duplicate keys are a 400, never a silent last-wins.
type DuplicateKeysError struct {
	Keys []string
}

func (e *DuplicateKeysError) Error() string {
	return fmt.Sprintf("duplicate trans-unit keys in upload: %v", e.Keys)
}

// ReimportRequest is the validated input passed from the HTTP handler to
// the re-import primitive, for an XLIFF or a review file. Inputs are pre-validated upstream (file ownership,
// language belongs to project, content parsed) so this layer only owns the
// diff/apply logic.
//
// EditedBy records the user who ran the re-import. Re-imported text comes
// from outside OpenLoc, but the operation itself is that user's —
// translations.edited_by reflects who pressed "apply." Required
// (non-zero) for real runs. Dry runs use it too: the segments another user
// has open are skipped, and the importer's own are not.
type ReimportRequest struct {
	FileID         int64
	TargetLanguage string
	// ViewTaskID, when set, keeps the import to the segments that filtered
	// view task holds of the file.
	ViewTaskID       int64
	IncomingSegments []parser.Segment
	Force            bool
	// KeepLocks: the locked segments the file unlocks stay locked and
	// untouched, counted in SkippedLocked, and they need no force.
	KeepLocks bool
	DryRun    bool
	EditedBy  int64
	// CanLock: the importer may lock segments (a manager). Without it a lock
	// in the file is not applied and is counted in LocksNotApplied.
	CanLock bool
	// Format is the kind of file read; it names the history rows' source and
	// the event's format.
	Format ImportFormat
	// ConfirmChanged: a changed text the file gives no status for is
	// confirmed (approved, confirmed_via file_import, so it stays out of TM)
	// instead of going back to review.
	ConfirmChanged bool
	// IfSnapshot is the Snapshot of the preview the caller confirmed; empty
	// skips the check.
	IfSnapshot string
	// Reviewer names the person outside OpenLoc who edited the file: kept in
	// the history rows' details and as the author of comments without one.
	Reviewer string
	// Comments are the file's comments, added to the rows they name when the
	// import applies; a dry run counts the ones that would be added.
	Comments []IncomingComment
	// SDLLineBreaks are an SDLXLIFF's line-break tag-defs (restoreSDLTargets).
	SDLLineBreaks map[string]bool
	// Rejected are the rows the reader refused. Their segments are neither
	// changed nor counted as missing.
	Rejected []RejectedRow
	// Audit context for the project_events row. REQUIRED
	// for non-dry-run calls: EmitInTx runs inside the apply tx, so a zero
	// ProjectID/TenantID fails the FK and aborts the whole reimport. The
	// handler already resolved the file tenant-scoped; passing these through
	// avoids a re-fetch. ActorID / ActorName are the audit actor
	// (projectevents.ActorFromContext): the person, or the vendor org a vendor
	// member works for, whose people the client never sees.
	ProjectID int64
	TenantID  int64
	FileName  string
	ActorID   *int64
	ActorName string
	// BeforeWrite, when set, runs in the re-import transaction right before
	// the first translation is written, and only when one will be: a dry run,
	// a run that needs force, or one that changes nothing never calls it. The
	// task edit guard reopens a completed task here, so the reopen lands or
	// rolls back with the text.
	BeforeWrite func(ctx context.Context, tx pgx.Tx) error
}

// MaxKeysPerCategory caps the number of keys returned in each per-category
// list. Counts are NOT capped — the user always sees the true total. Lists
// are capped so a 50k-segment XLIFF doesn't produce a multi-megabyte JSON
// response (and so the re-import modal can render the lists without
// virtualizing them). When a list is capped, the corresponding `*Truncated`
// flag is set so the UI can hint "showing 100 of 1247."
const MaxKeysPerCategory = 100

// ReimportResult is the conflict report returned to the API caller.
// Counts cover every translation row in the file × target_language; the
// per-category key lists exist so the frontend "preview" modal can show the
// user *which* segments would be skipped before they decide to force.
type ReimportResult struct {
	// Updated counts new texts; StatusChanged counts unchanged texts whose
	// status (or lock) the file changed. Locked counts the rows the import
	// locks, Unlocked the rows it unlocks, LocksNotApplied the file's locks an
	// importer who may not lock left out. ApprovedOverwritten counts the
	// Approved rows a forced import changes (a new text or a lower status).
	Updated             int `json:"updated"`
	StatusChanged       int `json:"status_changed"`
	Locked              int `json:"locked"`
	Unlocked            int `json:"unlocked"`
	LocksNotApplied     int `json:"locks_not_applied"`
	SkippedLocked       int `json:"skipped_locked"`
	SkippedHeld         int `json:"skipped_held"`
	SkippedApproved     int `json:"skipped_approved"`
	SkippedUnlock       int `json:"skipped_unlock"`
	ApprovedOverwritten int `json:"approved_overwritten"`
	UntouchedNoChange   int `json:"untouched_no_change"`
	ExtraInUpload       int `json:"extra_in_upload"`
	MissingFromUpload   int `json:"missing_from_upload"`
	// Rejected counts the rows the reader refused (RejectedRows lists them),
	// Comments the comments the import adds (a dry run: would add).
	Rejected      int  `json:"rejected"`
	Comments      int  `json:"comments"`
	ForceRequired bool `json:"force_required"`
	Applied       bool `json:"applied"`
	// Snapshot names every row's status and lock as the diff saw them; an
	// apply that passes it back (IfSnapshot) writes nothing, Stale, when an
	// approval or a lock changed since, so the caller can show a new preview.
	Snapshot string `json:"snapshot,omitempty"`
	Stale    bool   `json:"stale,omitempty"`

	// Changes lists the segments the import changes, for the preview; it and
	// RejectedRows are capped at MaxChangesListed.
	Changes           []ReimportChangeRow `json:"changes"`
	ChangesTruncated  bool                `json:"changes_truncated,omitempty"`
	RejectedRows      []RejectedRow       `json:"rejected_rows,omitempty"`
	RejectedTruncated bool                `json:"rejected_truncated,omitempty"`

	LocksNotAppliedKeys   []string `json:"locks_not_applied_keys,omitempty"`
	SkippedLockedKeys     []string `json:"skipped_locked_keys,omitempty"`
	SkippedHeldKeys       []string `json:"skipped_held_keys,omitempty"`
	SkippedApprovedKeys   []string `json:"skipped_approved_keys,omitempty"`
	SkippedUnlockKeys     []string `json:"skipped_unlock_keys,omitempty"`
	ExtraInUploadKeys     []string `json:"extra_in_upload_keys,omitempty"`
	MissingFromUploadKeys []string `json:"missing_from_upload_keys,omitempty"`

	// *Truncated flags signal that the corresponding *Keys list was capped at
	// MaxKeysPerCategory. The COUNT field is always the true total.
	LocksNotAppliedTruncated   bool `json:"locks_not_applied_truncated,omitempty"`
	SkippedLockedTruncated     bool `json:"skipped_locked_truncated,omitempty"`
	SkippedHeldTruncated       bool `json:"skipped_held_truncated,omitempty"`
	SkippedApprovedTruncated   bool `json:"skipped_approved_truncated,omitempty"`
	SkippedUnlockTruncated     bool `json:"skipped_unlock_truncated,omitempty"`
	ExtraInUploadTruncated     bool `json:"extra_in_upload_truncated,omitempty"`
	MissingFromUploadTruncated bool `json:"missing_from_upload_truncated,omitempty"`
	// Format is the kind of file read: "xliff", "review_docx" or "review_xlsx".
	Format ImportFormat `json:"format"`
	// SuggestedReviewer is who saved a review file last, as the file says,
	// for the import dialog to offer as the reviewer's name.
	SuggestedReviewer string `json:"suggested_reviewer,omitempty"`
	// TaskReopened: the apply reopened the job's completed task. Sent beside
	// the report (task_reopened), not inside it.
	TaskReopened bool `json:"-"`
}

// appendCapped pushes `key` onto `*list` only when the list has fewer than
// MaxKeysPerCategory entries. Sets `*truncated` to true once the cap is hit
// and stays true. Counts are tracked separately by the caller.
func appendCapped(list *[]string, truncated *bool, key string) {
	if len(*list) >= MaxKeysPerCategory {
		*truncated = true
		return
	}
	*list = append(*list, key)
}

// reimportPlan is the internal queue of writes to apply once the diff has been
// classified. Building this list during diff means the apply loop is dumb and
// the diff is purely a function of inputs — easy to unit-test.
type reimportPlan struct {
	translationID int64
	key           string
	change        reimportChange
	newText       string // with change.textChanged
	newRichText   *string
	locks         bool // the write adds a lock
	preview       ReimportChangeRow
}

// Reimport runs the diff of an XLIFF's or a review file's segments against
// current DB state and (when
// `dry_run=false` and either nothing waits for force or `force=true`)
// applies all updates within a single transaction. Atomicity is the load-bearing
// invariant: either every queued update lands or none do.
//
// The transaction is opened even for dry-run so the diff is computed against
// a consistent snapshot (avoids "preview said 12, apply said 11" surprises if
// another writer races between calls). Dry-run always rolls back.
//
// The caller is responsible for:
//   - tenant-scoping the file lookup (HandleReimport uses GetFileTenant)
//   - validating that TargetLanguage is in the project's target list
//   - parsing the uploaded content into IncomingSegments
//
// Returns the conflict report with `Applied` indicating whether writes landed.
// `Applied=false` happens for dry-run runs and for force-required runs without
// `force=true` — in both cases the report is still useful as a preview.
func Reimport(ctx context.Context, pool *pgxpool.Pool, req ReimportRequest) (*ReimportResult, error) {
	if req.Format == "" {
		req.Format = FormatXLIFF
	}
	if dups := findDuplicateKeys(req.IncomingSegments); len(dups) > 0 {
		return nil, &DuplicateKeysError{Keys: dups}
	}

	// A re-import that may write locks the job before it reads the diff, so
	// it queues behind a step change instead of deadlocking with its recount.
	var jobIDs []int64
	if !req.DryRun {
		var err error
		if jobIDs, err = database.FileJobIDs(ctx, db.New(pool), req.FileID, req.TargetLanguage); err != nil {
			return nil, fmt.Errorf("resolve job for re-import: %w", err)
		}
	}
	var result *ReimportResult
	err := database.InJobsTx(ctx, pool, req.TenantID, jobIDs, func(tx pgx.Tx, txq db.Querier) error {
		editedByPtr := ptr.NilIfZero(req.EditedBy)
		rows, err := txq.ListTranslationsByFileForReimport(ctx, db.ListTranslationsByFileForReimportParams{
			FileID:         req.FileID,
			TargetLanguage: req.TargetLanguage,
			ActorID:        editedByPtr,
		})
		if err != nil {
			return fmt.Errorf("list translations for re-import: %w", err)
		}

		if rows, err = onlyViewTaskRows(ctx, txq, req, rows); err != nil {
			return err
		}
		req.IncomingSegments = restoreSDLTargets(rows, req.IncomingSegments, req.SDLLineBreaks)

		// A review file names its job and file in its properties; one without
		// them is checked by its sources in reviewInput.
		if req.Format == FormatXLIFF {
			if err := checkReimportMatchesFile(rows, req.IncomingSegments); err != nil {
				return err
			}
		}

		var plan []reimportPlan
		result, plan = computeReimportDiff(rows, req.IncomingSegments, diffOptions{
			force: req.Force, keepLocks: req.KeepLocks, canLock: req.CanLock,
			confirmChanged: req.ConfirmChanged, rejected: rejectedKeys(req.Rejected),
		})
		result.addRejected(req.Rejected)

		if !req.DryRun && req.IfSnapshot != "" && req.IfSnapshot != result.Snapshot {
			result.Applied, result.Stale = false, true
			return nil
		}

		shouldApply := !req.DryRun && (!result.ForceRequired || req.Force)
		if !shouldApply {
			// Dry-run OR force is required but caller didn't pass force=true. Either
			// way, no writes land; a dry run still counts the comments it would add.
			result.Applied = false
			if req.DryRun {
				n, err := importComments(ctx, tx, rows, req, true)
				if err != nil {
					return err
				}
				result.Comments = n
			}
			return nil
		}
		if req.Reviewer != "" {
			for i := range plan {
				if plan[i].change.details == nil {
					plan[i].change.details = map[string]any{}
				}
				plan[i].change.details["reviewer"] = req.Reviewer
			}
		}

		if req.BeforeWrite != nil && len(plan) > 0 {
			if err := req.BeforeWrite(ctx, tx); err != nil {
				return err
			}
		}

		applied, err := applyReimportPlan(ctx, txq, plan, editedByPtr, req.Format.historySource())
		if err != nil {
			return err
		}
		written := make([]int64, 0, len(plan))
		var hist []reimportStatusRow
		for _, p := range plan {
			if !applied[p.translationID] {
				// Another user opened the segment after the diff read it.
				result.unplan(p)
				continue
			}
			// A new text has its file_import row, which records the lock
			// change; a status row follows when the import approves the text.
			// An unchanged text gets a status row, which records the lock
			// change: lock_only when the status stays.
			if p.change.textChanged {
				written = append(written, p.translationID)
				if p.change.status != db.TranslationStatusNeedsReview {
					hist = append(hist, reimportStatusRow{
						ID: p.translationID, Kind: string(statusHistoryKind(p.change.status)), Details: p.change.details,
					})
				}
				continue
			}
			if !p.change.statusChanged && !p.locks && !p.change.unlocks {
				// Only the TM match changed (fileMatch): no status event.
				continue
			}
			hist = append(hist, reimportStatusRow{
				ID: p.translationID, Kind: string(statusHistoryKind(p.change.status)),
				Locked: p.locks, Unlocked: p.change.unlocks, LockOnly: !p.change.statusChanged,
				Details: p.change.details,
			})
		}
		if len(hist) > 0 {
			raw, err := json.Marshal(hist)
			if err != nil {
				return fmt.Errorf("encode re-import statuses: %w", err)
			}
			if err := txq.InsertImportStatusHistory(ctx, db.InsertImportStatusHistoryParams{
				Rows: raw, CreatedBy: editedByPtr, VendorTenantID: auth.ActingVendorID(ctx),
				Source: req.Format.historySource(),
			}); err != nil {
				return fmt.Errorf("record re-import statuses: %w", err)
			}
		}

		// The re-import replaced these targets, so their stored QA findings — and
		// any ignore on them — describe text that is gone.
		// Unlike the initial bilingual upload, these translations already existed
		// and can already carry findings. `written` holds only the rows the import
		// actually wrote, so a locked row, or one another user held, keeps its text
		// and findings.
		if len(written) > 0 {
			if err := txq.DeleteQAResultsForTranslations(ctx, written); err != nil {
				return fmt.Errorf("drop stale QA findings for re-import: %w", err)
			}
		}

		if result.Comments, err = importComments(ctx, tx, rows, req, false); err != nil {
			return err
		}

		// Project-level audit in the same tx, so it rolls back with the writes.
		fileID := req.FileID
		if err := projectevents.EmitInTx(ctx, txq, projectevents.Event{
			ProjectID: req.ProjectID,
			TenantID:  req.TenantID,
			Type:      projectevents.TypeFileReimported,
			ActorID:   req.ActorID,
			ActorName: req.ActorName,
			FileID:    &fileID,
			Details: map[string]any{
				"file_name":        req.FileName,
				"format":           string(req.Format),
				"rejected":         result.Rejected,
				"comments":         result.Comments,
				"target_language":  req.TargetLanguage,
				"updated":          result.Updated,
				"status_changed":   result.StatusChanged,
				"locked":           result.Locked,
				"unlocked":         result.Unlocked,
				"skipped_locked":   result.SkippedLocked,
				"skipped_held":     result.SkippedHeld,
				"skipped_approved": result.SkippedApproved,
				"force":            req.Force,
				"keep_locks":       req.KeepLocks,
			},
		}); err != nil {
			return fmt.Errorf("record reimport event: %w", err)
		}
		result.Applied = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// reimportTextRow is one element of UpdateTranslationsFromReimport's @rows: a
// new text with what the file says about it.
type reimportTextRow struct {
	ID             int64          `json:"id"`
	Text           string         `json:"text"`
	RichText       *string        `json:"rich_text"`
	Status         string         `json:"status"`
	ConfirmedVia   string         `json:"confirmed_via"`
	Origin         *string        `json:"origin"`
	TMMatchPercent *int16         `json:"tm_match_percent"`
	OriginEdited   bool           `json:"origin_edited"`
	Locked         bool           `json:"locked"`
	Unlock         bool           `json:"unlock"`
	AddsLock       bool           `json:"adds_lock"` // for the history: the write adds a lock
	StatusFromFile bool           `json:"status_from_file"`
	Details        map[string]any `json:"details"`
}

// reimportStatusRow is one element of InsertImportStatusHistory's @rows: the
// status a re-import set, with the file's attributes in Details. LockOnly:
// the status stays and only the lock changes, so the row records the lock.
type reimportStatusRow struct {
	ID       int64          `json:"id"`
	Kind     string         `json:"kind"`
	Locked   bool           `json:"locked"`
	Unlocked bool           `json:"unlocked"`
	LockOnly bool           `json:"lock_only"`
	Details  map[string]any `json:"details,omitempty"`
}

// applyReimportPlan writes the queued changes, the new texts and the
// status-only changes in one statement each, and returns the rows written: a
// row another user holds is left out. A new text also records its file_import
// provenance. Every statement on translations runs its statement-level
// triggers, so the statement count must not grow with the file.
func applyReimportPlan(ctx context.Context, txq db.Querier, plan []reimportPlan, editedBy *int64, source string) (map[int64]bool, error) {
	var texts []reimportTextRow
	statuses := db.UpdateTranslationStatusesFromReimportParams{EditedBy: editedBy}
	for _, p := range plan {
		if p.change.textChanged {
			r := reimportTextRow{
				ID: p.translationID, Text: p.newText, RichText: p.newRichText,
				Status: string(p.change.status), ConfirmedVia: p.change.confirmedVia,
				TMMatchPercent: p.change.tmMatchPercent, OriginEdited: p.change.originEdited, Locked: p.change.locked, Unlock: p.change.unlocks,
				AddsLock: p.locks, StatusFromFile: p.change.fromFile, Details: p.change.details,
			}
			if p.change.origin.Valid {
				o := string(p.change.origin.TranslationOrigin)
				r.Origin = &o
			}
			texts = append(texts, r)
			continue
		}
		statuses.Ids = append(statuses.Ids, p.translationID)
		statuses.Statuses = append(statuses.Statuses, string(p.change.status))
		statuses.ConfirmedVias = append(statuses.ConfirmedVias, p.change.confirmedVia)
		statuses.Locked = append(statuses.Locked, p.change.locked)
		statuses.Unlocks = append(statuses.Unlocks, p.change.unlocks)
		statuses.StatusFromFile = append(statuses.StatusFromFile, p.change.fromFile)
		match := int16(-1)
		if p.change.fileMatch != nil {
			match = *p.change.fileMatch
		}
		statuses.TmMatchPercents = append(statuses.TmMatchPercents, match)
	}
	applied := make(map[int64]bool, len(plan))
	if len(texts) > 0 {
		raw, err := json.Marshal(texts)
		if err != nil {
			return nil, fmt.Errorf("encode re-imported texts: %w", err)
		}
		ids, err := txq.UpdateTranslationsFromReimport(ctx, db.UpdateTranslationsFromReimportParams{
			Rows: raw, EditedBy: editedBy, VendorTenantID: auth.ActingVendorID(ctx), Source: source,
		})
		if err != nil {
			return nil, fmt.Errorf("apply re-imported texts: %w", err)
		}
		for _, id := range ids {
			applied[id] = true
		}
	}
	if len(statuses.Ids) > 0 {
		ids, err := txq.UpdateTranslationStatusesFromReimport(ctx, statuses)
		if err != nil {
			return nil, fmt.Errorf("apply re-imported statuses: %w", err)
		}
		for _, id := range ids {
			applied[id] = true
		}
	}
	return applied, nil
}

// findDuplicateKeys returns every key that appears two-or-more times in
// `incoming`. Returns an empty slice when each key is unique. Each duplicated
// key is listed once regardless of how many times it appears.
func findDuplicateKeys(incoming []parser.Segment) []string {
	seen := make(map[string]int, len(incoming))
	for _, s := range incoming {
		seen[s.Key]++
	}
	var dups []string
	for k, n := range seen {
		if n > 1 {
			dups = append(dups, k)
		}
	}
	return dups
}
