package pipeline

import (
	"context"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/planlimit"
)

// SetAllowance wires the plan's allowance of words a day. With it, the
// machine translation of a file and an AI step count each chunk before it
// is sent, and end with planlimit.ErrWaits when the day's allowance is used:
// the chunks sent before are saved and the rest is left for a later run.
// TM matching never asks. Returns s for chaining.
func (s *Service) SetAllowance(a planlimit.Allowance) *Service {
	s.allowance = a
	return s
}

// giveBack returns words a chunk took and did not process. The run's context
// may be cancelled by then, so the write gets its own.
func giveBack(ctx context.Context, day planlimit.DayWords, words int64) {
	if day != nil {
		day.GiveBack(context.WithoutCancel(ctx), words)
	}
}

func untranslatedWords(rows []db.ListUntranslatedByFileRow) int64 {
	var n int64
	for _, r := range rows {
		n += int64(r.WordCount)
	}
	return n
}

func preTranslatedWords(rows []db.ListPreTranslatedByFileRow) int64 {
	var n int64
	for _, r := range rows {
		n += int64(r.WordCount)
	}
	return n
}

// Reviewed is how far a comment-only AI step got in its list: the last
// segment it finished. The zero value is nothing reviewed.
type Reviewed struct {
	TranslationID int64 `json:"translation_id"`
	Position      int32 `json:"position"`
}

type reviewedKey struct{}

// WithReviewed tells a comment-only AI step where an earlier part of the
// run got to: a run that waited for the plan's allowance goes on after it.
// The other modes mark each segment they finish, so their list holds only
// what is left.
func WithReviewed(ctx context.Context, r Reviewed) context.Context {
	return context.WithValue(ctx, reviewedKey{}, r)
}

// ReviewedFrom is what WithReviewed put in ctx; the zero value when nothing.
func ReviewedFrom(ctx context.Context) Reviewed {
	r, _ := ctx.Value(reviewedKey{}).(Reviewed)
	return r
}

// afterReviewed is the part of rows after r, in the list's order. When r's
// row is no longer in the list (its text was cleared, or it was joined into
// another segment), the part from r's place on.
func afterReviewed(rows []db.ListPreTranslatedByFileRow, r Reviewed) []db.ListPreTranslatedByFileRow {
	if r.TranslationID == 0 {
		return rows
	}
	for i, row := range rows {
		if row.ID == r.TranslationID {
			return rows[i+1:]
		}
	}
	for i, row := range rows {
		if row.Position >= r.Position {
			return rows[i:]
		}
	}
	return nil
}
