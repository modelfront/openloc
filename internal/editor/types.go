package editor

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// MaxScopeJobs caps the jobs one editor scope opens together.
const MaxScopeJobs = 500

// Repetition roles in Index.Repetition.
const (
	RepetitionNone   = 0 // the source text occurs once in the scope
	RepetitionSource = 1 // first occurrence of a source text that repeats
	RepetitionRepeat = 2 // a later occurrence of an earlier source text
)

// Index describes every segment of a scope without its text, one array per
// field, file after file in scope order, each file in document order. Files
// says which rows belong to which file. Positions keep the import numbering; a piece
// of a split has the position of the row it came from and a sub-position from
// 1 up (segment number "position+1.sub").
type Index struct {
	SegmentIDs     []int64  `json:"segment_ids"`
	TranslationIDs []int64  `json:"translation_ids"`
	Positions      []int32  `json:"positions"`
	SubPositions   []int32  `json:"sub_positions"`
	WordCounts     []int32  `json:"word_counts"`
	Statuses       []string `json:"statuses"`
	HasTarget      []bool   `json:"has_target"`
	StepEdited     []bool   `json:"step_edited"`
	// Predicted: the translation carries an AI verdict.
	Predicted    []bool   `json:"predicted"`
	Origins      []string `json:"origins"`
	TMMatch      []*int16 `json:"tm_match"`
	Locked       []bool   `json:"locked"`
	InFlight     []string `json:"in_flight"`
	ConfirmedVia []string `json:"confirmed_via"`
	// QENoteHeads holds the first six characters of each QE note.
	QENoteHeads []string `json:"qe_note_heads"`
	// HasNotes: the segment carries notes from the source file.
	HasNotes []bool `json:"has_notes"`
	// JoinsNext: the next row is a piece of the same split segment, by its
	// key a sentence of the same block in a format whose sentences join, or
	// the next row of a Word or PDF file, whose paragraphs may join; the
	// editor offers a join with it. The join itself checks.
	JoinsNext []bool `json:"joins_next"`
	// JoinsNextParagraph: a join with the next row would join two
	// paragraphs (Word, PDF), so the editor warns before it.
	JoinsNextParagraph []bool `json:"joins_next_paragraph"`
	Repetition         []int8 `json:"repetition"`
	// SourceRanks orders the rows by source text under the source language's
	// collation: equal sources share a rank. The editor sorts on it without
	// loading the text.
	SourceRanks []int32 `json:"source_ranks"`
	// TargetRanks does the same for the translations under the target
	// language's collation; a row without target text is -1.
	TargetRanks []int32 `json:"target_ranks"`
	// SourceLengths counts each source's characters in UTF-16 code units, as
	// the leverage bar does.
	SourceLengths []int32 `json:"source_lengths"`
	// ViewTasks names, per row, the created task of a ready filtered view
	// that holds it, 0 for none; absent when no row is in one. The editor
	// keeps a linguist's writes inside their own task with it.
	ViewTasks       []int64         `json:"view_tasks,omitempty"`
	RepetitionStats RepetitionStats `json:"repetition_stats"`
	Files           []ScopeFile     `json:"files"`
}

// ScopeFile is one file of a scope: its job, the rows FirstRow up to
// FirstRow+RowCount-1 of the index, its step in progress, and whether the
// caller may edit it.
type ScopeFile struct {
	JobID        int64  `json:"job_id"`
	FileID       int64  `json:"file_id"`
	FileName     string `json:"file_name"`
	FileFormat   string `json:"file_format"`
	InlineHTML   bool   `json:"inline_html"`
	FirstRow     int    `json:"first_row"`
	RowCount     int    `json:"row_count"`
	StepName     string `json:"step_name"`
	StepAssignee *int64 `json:"step_assignee"`
	// StepID is the step in progress (a job step assignment), nil when none:
	// what a bulk Complete step sends back so a repeat never advances twice.
	StepID *int64 `json:"step_id"`
	// StepHandedIn: the step waits for the caller's vendor to deliver it.
	// Only a caller acting for the step's vendor ever sees it true.
	StepHandedIn bool `json:"step_handed_in"`
	// StepTaskViewID is the filtered view the step in progress is joined
	// in, nil when none: the view's tasks complete it, never Complete step.
	StepTaskViewID *int64 `json:"step_task_view_id"`
	// EditBlock is why the caller may not edit the file's rows, nil when
	// they may.
	EditBlock *EditBlock `json:"edit_block"`
	// HasPreviousStep: a step round of the file has finished, so its rows
	// carry a track-changes baseline.
	HasPreviousStep bool `json:"has_previous_step"`
}

// EditBlock is a task edit refusal, with the code the editor branches on.
type EditBlock struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Edits holds the last human edit of each row that has one, in document
// order (ListEditorEdits says what counts), and the name of each editor.
type Edits struct {
	SegmentIDs []int64              `json:"segment_ids"`
	UserIDs    []int64              `json:"user_ids"`
	EditedAt   []pgtype.Timestamptz `json:"edited_at"`
	Editors    []Editor             `json:"editors"`
}

// Editor is a person who made one of the edits, or the vendor org whose
// member made them, keyed by the vendor org's id negated.
type Editor struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// RepetitionStats totals the later occurrences of repeated source texts.
type RepetitionStats struct {
	Segments   int `json:"segments"`
	Words      int `json:"words"`
	Characters int `json:"characters"`
}

// SearchResult lists the segments whose text matches, in document order.
type SearchResult struct {
	SegmentIDs []int64 `json:"segment_ids"`
}

// Ref is the segment a cross-reference chip in file FileID points at.
type Ref struct {
	FileID    int64  `json:"file_id"`
	Key       string `json:"key"`
	SegmentID int64  `json:"segment_id"`
	Source    string `json:"source"`
	Target    string `json:"target"`
}

// WordCandidate is a translation whose target contains a word.
type WordCandidate struct {
	ID             int64              `json:"id"`
	SegmentID      int64              `json:"segment_id"`
	Locked         bool               `json:"locked"`
	ActiveText     *string            `json:"active_text"`
	ActiveRichText *string            `json:"active_rich_text"`
	UpdatedAt      pgtype.Timestamptz `json:"updated_at"`
}

// FuzzyMatch is a confirmed segment of the scope whose source is like the
// looked-up segment's: an internal fuzzy match. Percent is scored like a TM
// match, so the two read the same.
type FuzzyMatch struct {
	SegmentID      int64     `json:"segment_id"`
	FileID         int64     `json:"file_id"`
	TranslationID  int64     `json:"translation_id"`
	Percent        int16     `json:"percent"`
	SourceText     string    `json:"source_text"`
	SourceRichText *string   `json:"source_rich_text"`
	TargetText     string    `json:"target_text"`
	TargetRichText *string   `json:"target_rich_text"`
	UpdatedAt      time.Time `json:"updated_at"`
}
