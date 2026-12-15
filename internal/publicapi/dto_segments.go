package publicapi

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/comments"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segnum"
	"openloc/internal/stepround"
)

// version formats an updated_at a client sends back as expected_updated_at.
// Microsecond precision is required: a value rounded to the second would
// never match the row and every write would report a conflict.
func version(t pgtype.Timestamptz) string {
	return t.Time.UTC().Format(time.RFC3339Nano)
}

// Segment is one source segment with its translation in the job's language.
// The id is the translation id, which every segment route takes.
type Segment struct {
	ID       int64 `json:"id"`
	Position int32 `json:"position"`
	// SubPosition orders the pieces of a split at one position (0 for the
	// first); Number is the segment number the editor shows ("3", "3.1").
	SubPosition    int32   `json:"sub_position"`
	Number         string  `json:"number"`
	SourceText     string  `json:"source_text"`
	SourceRichText *string `json:"source_rich_text"`
	TargetText     *string `json:"target_text"`
	TargetRichText *string `json:"target_rich_text"`
	Status         string  `json:"status"`
	Origin         *string `json:"origin"`
	TMMatchPercent *int16  `json:"tm_match_percent"`
	UpdatedAt      string  `json:"updated_at"`
	// PreviousStep is how the last finished workflow step left the segment;
	// null before any step has finished.
	PreviousStep *StepOutcome `json:"previous_step"`
}

// StepOutcome is how one workflow step round left a segment.
type StepOutcome struct {
	StepName  string  `json:"step_name"`
	StepOrder int32   `json:"step_order"`
	StepType  string  `json:"step_type"`
	Round     int32   `json:"round"`
	EndReason string  `json:"end_reason"`
	Status    string  `json:"status"`
	AIOutcome *string `json:"ai_outcome"`
	Edited    bool    `json:"edited"`
	EndedAt   string  `json:"ended_at"`
}

func stepOutcomeDTO(e stepround.Entry) *StepOutcome {
	return &StepOutcome{
		StepName: e.StepName, StepOrder: e.StepOrder, StepType: e.StepType, Round: e.Round,
		EndReason: e.EndReason, Status: e.Status, AIOutcome: e.AIOutcome, Edited: e.Edited, EndedAt: e.EndedAt,
	}
}

// SegmentEditResult lists the segments that now stand where the split or
// joined ones were, in document order.
type SegmentEditResult struct {
	SegmentIDs []int64 `json:"segment_ids"`
}

func segmentDTO(r db.ListJobSegmentsPageRow) Segment {
	var origin *string
	if r.Origin.Valid {
		o := string(r.Origin.TranslationOrigin)
		origin = &o
	}
	return Segment{
		ID:             r.TranslationID,
		Position:       r.Position,
		SubPosition:    r.SubPosition,
		Number:         segnum.Label(r.Position, r.SubPosition),
		SourceText:     r.SourceText,
		SourceRichText: r.SourceRichText,
		TargetText:     r.TargetText,
		TargetRichText: r.TargetRichText,
		Status:         string(r.Status),
		Origin:         origin,
		TMMatchPercent: r.TmMatchPercent,
		UpdatedAt:      version(r.UpdatedAt),
	}
}

// SegmentState is a segment's translation after a write.
type SegmentState struct {
	ID             int64   `json:"id"`
	TargetText     *string `json:"target_text"`
	TargetRichText *string `json:"target_rich_text"`
	Status         string  `json:"status"`
	UpdatedAt      string  `json:"updated_at"`
}

func segmentStateDTO(t db.Translation) SegmentState {
	return SegmentState{ID: t.ID, TargetText: t.ActiveText, TargetRichText: t.ActiveRichText, Status: string(t.Status), UpdatedAt: version(t.UpdatedAt)}
}

// Comment is a remark on a segment. A comment with no author_id was written
// by an AI step, unless it is deleted. A reply carries the id of the first
// comment of its thread; only that first comment carries the thread's
// resolved state. A deleted first comment is listed, with no content and no
// author, while its thread has a live reply.
type Comment struct {
	ID             int64   `json:"id"`
	ParentID       *int64  `json:"parent_id"`
	Content        string  `json:"content"`
	AuthorID       *int64  `json:"author_id"`
	AuthorName     *string `json:"author_name"`
	CreatedAt      string  `json:"created_at"`
	Deleted        bool    `json:"deleted"`
	ResolvedAt     *string `json:"resolved_at"`
	ResolvedByName *string `json:"resolved_by_name"`
	// Mentions are the people and vendor orgs the content mentions, each
	// written in it as @[user:<id>] or @[vendor:<id>].
	Mentions []comments.Mention `json:"mentions"`
	// Anchor is the words of the segment a thread points at, on its first
	// comment; null when it is about the whole segment.
	Anchor *comments.Anchor `json:"anchor"`
}

// anchorOf is a stored anchor, or nil when the comment has none.
func anchorOf(side *string, start, end *int32, quote *string) *comments.Anchor {
	if side == nil || start == nil || end == nil || quote == nil {
		return nil
	}
	return &comments.Anchor{Side: *side, Start: *start, End: *end, Quote: *quote}
}

func commentDTO(r comments.Listed) Comment {
	return Comment{
		ID: r.ID, ParentID: r.ParentID, Content: r.Content, AuthorID: r.UserID, AuthorName: r.AuthorName,
		CreatedAt: timestamp(r.CreatedAt), Deleted: r.Deleted,
		ResolvedAt: optionalTimestamp(r.ResolvedAt), ResolvedByName: r.ResolvedByName, Mentions: r.Mentions,
		Anchor: anchorOf(r.AnchorSide, r.AnchorStart, r.AnchorEnd, r.AnchorQuote),
	}
}
