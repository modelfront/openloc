package pipeline

import (
	"context"

	db "openloc/internal/database/sqlcgen"
)

// predictBy is what ran a verdict, for its history row.
type predictBy struct {
	source, model    string
	engineID, stepID int64
}

// emitPredictHistory writes the history row of one written verdict and
// reports whether the verdict rewrote the row's text.
func (s *Service) emitPredictHistory(ctx context.Context, row db.ListPreTranslatedByFileRow,
	params db.UpdateTranslationPredictParams, result aiPredictResult, by predictBy) bool {
	// Three mutually exclusive outcomes get a history row, and which one
	// depends on whether the text or the approval moved:
	//
	//   ape_approved / ape_needs_review — APE rewrote the target, so an
	//       `ape` row carries the new text and flips origin. Its
	//       details.predict_outcome also records whether that rewrite was
	//       approved, which is why an approving APE needs no second row.
	//   approved — the target is accepted untouched (QE's only approval,
	//       and APE outcome 1). Nothing to show as text, so an
	//       `auto_approved` row records the approval on its own.
	//   unconfirmed — a confirmed row the verdict sends back to review
	//       without new text: an `unconfirmed` row records it.
	//
	// `rejected` on a row waiting for review changes neither text nor
	// approval and still writes nothing; it lives on as
	// predict_outcome state. A confirmed row the verdict approves
	// keeps its approval, so nothing changes and nothing is written.
	details := map[string]any{
		"predict_outcome": string(params.PredictOutcome.PredictOutcome),
		"source":          by.source,
	}
	if by.model != "" {
		details["model"] = by.model
	}
	if result.Note != nil {
		details["note"] = *result.Note
	}
	switch {
	case params.PredictOutcome.Valid &&
		(params.PredictOutcome.PredictOutcome == db.PredictOutcomeApeApproved ||
			params.PredictOutcome.PredictOutcome == db.PredictOutcomeApeNeedsReview):
		s.EmitAutomationHistory(ctx, AutomationEmitOpts{
			TranslationID: row.ID,
			Kind:          db.TranslationHistoryKindApe,
			Origin:        db.TranslationOriginApe,
			Text:          params.ActiveText,
			RichText:      params.ActiveRichText,
			CreatedBy:     TriggeredByFromContext(ctx),
			// Which AI system post-edited this, so APE volume charts
			// separately from AI-MT and from vendor MT.
			AIEngineID: &by.engineID,
			// The step that ran it, which the History panel names.
			JobStepAssignmentID: &by.stepID,
			Details:             details,
		})
		return true

	case isConfirmed(row) && params.Status == db.TranslationStatusNeedsReview:
		EmitHumanHistory(ctx, s.queries, HumanEmitOpts{
			TranslationID:       row.ID,
			Kind:                db.TranslationHistoryKindUnconfirmed,
			CreatedBy:           TriggeredByFromContext(ctx),
			JobStepAssignmentID: &by.stepID,
			AIEngineID:          &by.engineID,
			Details:             details,
		})

	case params.Status == db.TranslationStatusAutoApproved && !isConfirmed(row):
		// Status-only: no Text, so this row never becomes the next
		// confirm's edit-distance baseline.
		EmitHumanHistory(ctx, s.queries, HumanEmitOpts{
			TranslationID:       row.ID,
			Kind:                db.TranslationHistoryKindAutoApproved,
			CreatedBy:           TriggeredByFromContext(ctx),
			JobStepAssignmentID: &by.stepID,
			AIEngineID:          &by.engineID,
			Details:             details,
		})
	}
	return false
}
