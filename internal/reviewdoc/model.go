// Package reviewdoc writes and reads the bilingual review file: one table a
// reviewer without a CAT tool edits (number, source, target, comment, match,
// status), as a Word document or an Excel workbook, and reads it back as the
// text of each row.
//
// The file is built for the round trip. In Word, each row's segment key is
// the tag of a locked content control around its number, inline tags are
// the editor's chip labels in locked content controls and Track Changes is
// on; in Excel, the key is a hidden column and tags are red labels. Custom
// document properties name the job and file. Reading never depends on the
// reviewer's tracking: Match compares the final text with the segment's.
package reviewdoc

import (
	"errors"
	"time"
)

// FormatVersion is written to the file's custom properties. Read accepts
// files of this version and older.
const FormatVersion = 1

// Content-control tags. keyTagPrefix + the segment key marks a row's number;
// tagControl marks an inline tag's label.
const (
	keyTagPrefix = "openloc-seg:"
	tagControl   = "openloc-tag"
)

// Status is what the Status column says about a row.
type Status string

const (
	StatusEmpty     Status = "empty"     // no translation yet
	StatusDraft     Status = "draft"     // translated, not confirmed
	StatusConfirmed Status = "confirmed" // confirmed (by a person, the AI step or a file)
)

// Meta names what the file was exported from.
type Meta struct {
	JobID          int64
	FileID         int64
	FileName       string
	SourceLanguage string
	TargetLanguage string
	ExportedAt     time.Time
}

// Comment is a remark on a row: an existing segment comment on export, a
// Word comment on import.
type Comment struct {
	Author string
	Text   string
	Date   time.Time
}

// Row is one segment in the export. SourceRich and TargetRich are rich text,
// or the plain text when the side has no tags. Number is the editor's segment
// number ("5", or "5.1" for a piece of a split). Match is where the
// translation came from, as the editor's Match column shows it ("100%",
// "MT"), or "" for a person's own translation.
type Row struct {
	Number     string
	Key        string
	SourceRich string
	TargetRich string
	Match      string
	Status     Status
	Locked     bool
	Comments   []Comment
}

// Table is a whole review file.
type Table struct {
	Meta Meta
	Rows []Row
}

// ErrNotReviewFile: the file has no review table to read.
var ErrNotReviewFile = errors.New("the file has no review table")

// Document is a review file as read back.
type Document struct {
	// Meta is what the custom properties say; HasMeta is false when an editor
	// dropped them.
	Meta    Meta
	HasMeta bool
	// LastModifiedBy is the core property Word and Excel set to the person
	// who saved the file last ("OpenLoc" when nobody did).
	LastModifiedBy string
	// HeaderTargetLanguage is the target language the heading line names
	// ("en → fr, exported …"), for a file that lost its properties; empty
	// when the heading is gone.
	HeaderTargetLanguage string
	// SourceMustMatch: a row matched by its key is rejected when its source
	// reads as another text. A spreadsheet sorted by some columns only moves
	// a target away from its key, which a Word table row cannot.
	SourceMustMatch bool
	Rows            []DocRow
}

// DocRow is one table row as the reviewer left it. Texts are what the
// reviewer sees: in Word, every tracked change accepted. Tag labels are plain
// text in them, whether or not their content controls survived.
// FileComments are the comments of the file's own kind (Word comments, Excel
// notes and threaded comments) anchored in the row.
type DocRow struct {
	Number       string // the # cell when it reads as a segment number, else ""
	Key          string
	Source       string
	Target       string
	Comment      string
	FileComments []Comment
}
