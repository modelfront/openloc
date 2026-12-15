package file

import (
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/translation"
)

// reimportChange is what an Import XLIFF does to one translation row.
type reimportChange struct {
	textChanged  bool
	status       db.TranslationStatus
	confirmedVia string
	locked       bool // the row ends locked
	// unlocks: the row is locked and the file unlocks it.
	unlocks bool
	// changed: the text or the status changes, or the import adds a lock.
	changed bool
	// statusChanged: the row ends with a status other than its own.
	statusChanged bool
	// lowers: the change takes text or approval away from an Approved row,
	// so it waits for force. Adding a lock to an Approved row does not.
	lowers bool
	// lockNotApplied: the file locks the segment but the importer may not.
	lockNotApplied bool
	// origin, tmMatchPercent and originEdited are what a new text takes: the
	// file's own origin and score (importState). An unchanged text keeps the row's.
	origin         db.NullTranslationOrigin
	tmMatchPercent *int16
	originEdited   bool
	// fileMatch: an unchanged text takes this TM match from the file
	// (sdlFileMatch); nil keeps the row's fill.
	fileMatch *int16
	// fromFile: the import applies a status the file states
	// (translations.status_from_file).
	fromFile bool
	// details is the history payload: the file's own attributes.
	details map[string]any
}

// planReimportChange decides the row's new state from what the file says
// (importState). Changed text is an edit from outside OpenLoc: it takes the
// file's status (Approved rather than Auto-approved), or needs review when the
// file says nothing, with the file's origin and score. Unchanged text takes
// the file's status only when the file states one, and keeps its own origin;
// a confirmation adds nothing to an Auto-approved row, so the AI step's
// outcome stays.
// An approval from the file is confirmed_via file_import, so it stays out of
// TM until a person confirms it. A file's lock applies only for an importer
// who may lock. A file that states the segment's status without a lock
// unlocks it, as the editor's Unlock does for anyone who may edit the file;
// whether the file locks is read from the file itself, so an importer who
// may not lock never turns a file's lock into an unlock. confirmChanged
// confirms a changed text the file gives no status for, as a file that
// confirms it would.
func planReimportChange(row db.ListTranslationsByFileForReimportRow, seg parser.Segment, textChanged, canLock, confirmChanged bool) reimportChange {
	fs := importState(seg.Meta)
	known := seg.Meta != nil && seg.Meta.StatusKnown
	fileLocked := seg.Meta != nil && seg.Meta.Locked
	c := reimportChange{
		textChanged:    textChanged,
		status:         row.Status,
		confirmedVia:   fs.ConfirmedVia,
		locked:         row.Locked || (fileLocked && canLock),
		lockNotApplied: fileLocked && !canLock && !row.Locked,
		fromFile:       known,
		details:        fs.Details,
	}
	switch {
	case textChanged && seg.Target == "" && seg.TargetRichText == "":
		// An emptied target (sdlClearsTarget) has no text to confirm or match.
		c.status, c.confirmedVia = db.TranslationStatusNeedsReview, row.ConfirmedVia
	case textChanged:
		c.status, c.origin, c.tmMatchPercent, c.originEdited = fs.Status, fs.Origin, fs.TMMatchPercent, fs.OriginEdited
		if confirmChanged && seg.Meta == nil {
			c.status = db.TranslationStatusApproved
		}
		if c.status == db.TranslationStatusAutoApproved || c.status == db.TranslationStatusApproved {
			c.status, c.confirmedVia = db.TranslationStatusApproved, translation.ConfirmedViaFileImport
		}
	case known:
		c.status = fs.Status
		if row.Status == db.TranslationStatusAutoApproved && fs.Status == db.TranslationStatusApproved {
			c.status = row.Status
		}
		c.fileMatch = sdlFileMatch(row, seg.Meta)
	}
	if row.Locked && known && !fileLocked {
		c.locked, c.unlocks = false, true
	}
	c.statusChanged = c.status != row.Status
	c.changed = textChanged || c.statusChanged || c.locked != row.Locked || c.fileMatch != nil
	c.lowers = row.Status == db.TranslationStatusApproved && (textChanged || c.status != db.TranslationStatusApproved)
	return c
}

// statusHistoryKind is the history row a status set by an import writes:
// approved, auto_approved, or unconfirmed when it goes back to review.
func statusHistoryKind(s db.TranslationStatus) db.TranslationHistoryKind {
	switch s {
	case db.TranslationStatusApproved:
		return db.TranslationHistoryKindApproved
	case db.TranslationStatusAutoApproved:
		return db.TranslationHistoryKindAutoApproved
	default:
		return db.TranslationHistoryKindUnconfirmed
	}
}

// sdlFileMatch is the TM match an SDLXLIFF records for an unchanged text,
// when it is not the match of the row OpenLoc filled from a TM or MT: a
// translator applied another match in Trados and it gave the same text. A
// row without a fill keeps none, and an edit of a match is not a new one.
func sdlFileMatch(row db.ListTranslationsByFileForReimportRow, meta *parser.SegmentMeta) *int16 {
	if meta == nil || meta.Raw["dialect"] != "sdlxliff" || meta.Origin != parser.MetaOriginTM || meta.Edited || meta.MatchPercent == nil {
		return nil
	}
	switch {
	case !row.Origin.Valid:
		return nil
	case row.Origin.TranslationOrigin == db.TranslationOriginMt:
		return meta.MatchPercent
	case row.Origin.TranslationOrigin == db.TranslationOriginTm && (row.TmMatchPercent == nil || *row.TmMatchPercent != *meta.MatchPercent):
		return meta.MatchPercent
	}
	return nil
}
