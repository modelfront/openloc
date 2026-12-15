package pipeline

import (
	"context"
	"encoding/json"
	"fmt"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
)

// AISkipReason says why an AI step run left a segment out. The values come
// from the database function ai_step_skip_reason, plus AISkipReviewedEarlier.
type AISkipReason string

const (
	AISkipEmpty         AISkipReason = "empty"
	AISkipApproved      AISkipReason = "approved"
	AISkipAlreadyScored AISkipReason = "already_scored"
	AISkipLocked        AISkipReason = "locked"
	AISkipOutOfScope    AISkipReason = "out_of_scope"
	// AISkipReviewedEarlier: a comment-only review that goes on from where
	// the plan's allowance stopped it leaves out what it reviewed before.
	AISkipReviewedEarlier AISkipReason = "reviewed_earlier"
)

// AIStepSkip counts the segments a run left out for one reason, per scope
// type (stepdef.ScopeTypes; empty for AISkipReviewedEarlier).
type AIStepSkip struct {
	Reason AISkipReason `json:"reason"`
	Type   string       `json:"type"`
	Count  int          `json:"count"`
}

// AIStepSummary is what one AI step run sent to the AI and what it left out.
type AIStepSummary struct {
	Sent    int          `json:"sent"`
	Skipped []AIStepSkip `json:"skipped"`
}

// Summary is the run's summary: Total segments sent, Skipped left out.
func (r AIStepResult) Summary() AIStepSummary {
	skipped := r.Skipped
	if skipped == nil {
		skipped = []AIStepSkip{}
	}
	return AIStepSummary{Sent: r.Total, Skipped: skipped}
}

// HistoryDetails is the project-history detail of what a run decided: what
// it sent and left out, and its outcome counts. A comment-only run approves
// and rejects nothing, so it carries the comment count alone; zero approval
// counts would read as a review that found nothing.
func (r AIStepResult) HistoryDetails() map[string]any {
	d := map[string]any{"commented": r.Commented}
	if r.Scored > 0 {
		d["scored"] = r.Scored
	}
	if r.Mode != ai.ModeComment {
		d["auto_approved"], d["needs_review"] = r.AutoApproved, r.NeedsReview
	}
	if r.SkipReason == "" || r.SkipReason == PhaseSkipNoSegments {
		sum := r.Summary()
		d["sent"], d["skipped"] = sum.Sent, sum.Skipped
	}
	return d
}

// aiStepSkips counts the rows the run's list leaves out, by the same rule as
// the list itself. reviewedEarlier is how many rows a comment-only review
// that goes on leaves out because it reviewed them before.
func (s *Service) aiStepSkips(ctx context.Context, list db.ListPreTranslatedByFileParams, reviewedEarlier int) ([]AIStepSkip, error) {
	rows, err := s.queries.CountAIStepSkipsByFile(ctx, db.CountAIStepSkipsByFileParams{
		FileID: list.FileID, TargetLanguage: list.TargetLanguage, Scope: list.Scope,
		ReviewAll: list.ReviewAll, EveryTranslation: list.EveryTranslation, AssignmentID: list.AssignmentID,
	})
	if err != nil {
		return nil, fmt.Errorf("count ai step skips: %w", err)
	}
	out := make([]AIStepSkip, 0, len(rows)+1)
	for _, r := range rows {
		out = append(out, AIStepSkip{Reason: AISkipReason(r.Reason), Type: r.ScopeType, Count: int(r.Count)})
	}
	if reviewedEarlier > 0 {
		out = append(out, AIStepSkip{Reason: AISkipReviewedEarlier, Count: reviewedEarlier})
	}
	return out, nil
}

// saveAILastRun records the run's summary on the step's task, which shows it
// until the next run.
func (s *Service) saveAILastRun(ctx context.Context, stepID int64, res AIStepResult) error {
	b, err := json.Marshal(res.Summary())
	if err != nil {
		return fmt.Errorf("encode ai step summary: %w", err)
	}
	if err := s.queries.SetStepAILastRun(ctx, db.SetStepAILastRunParams{ID: stepID, AiLastRun: b}); err != nil {
		return fmt.Errorf("save ai step summary: %w", err)
	}
	return nil
}
