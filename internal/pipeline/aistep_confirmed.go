package pipeline

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/stepdef"
)

// isConfirmed: an approved or auto-approved row, which a run sends only when
// the step's scope says what to do with confirmed segments (stepdef.Scope's
// Confirmed).
func isConfirmed(row db.ListPreTranslatedByFileRow) bool {
	return row.Status == db.TranslationStatusApproved || row.Status == db.TranslationStatusAutoApproved
}

// withSuggestion adds the text the AI suggests to its comment, for a row
// whose text the run may not change. Nothing is added when the suggestion is
// empty or the row's text already.
func withSuggestion(result aiPredictResult, current *string) aiPredictResult {
	if result.Suggested == nil {
		return result
	}
	suggested := strings.TrimSpace(*result.Suggested)
	if suggested == "" || (current != nil && suggested == strings.TrimSpace(*current)) {
		return result
	}
	line := "Suggested: " + suggested
	if result.Comment != nil && strings.TrimSpace(*result.Comment) != "" {
		line = *result.Comment + "\n\n" + line
	}
	result.Comment = &line
	return result
}

// errAICommentFailed rolls back a score write whose comment could not be
// saved.
var errAICommentFailed = errors.New("ai comment not saved")

// scoreConfirmed writes a verdict that leaves the row as it is
// (leavesRowAlone), in one transaction: its QE score, which marks the row sent and is refused when the
// row changed since the list read it, then a comment with the AI's remark and
// suggested text. A comment that fails rolls the score back, so a re-run
// sends the row again. The text and status stay as they are. scored reports
// a score or a new comment written.
func (s *Service) scoreConfirmed(ctx context.Context, jobID, assignmentID int64, takesHuman bool,
	row db.ListPreTranslatedByFileRow, result aiPredictResult) (scored, commented bool) {
	comment := aiComment(withSuggestion(result, row.ActiveText))
	err := s.txr.InTx(ctx, func(q db.Querier) error {
		if _, err := q.UpdateTranslationAIScore(ctx, db.UpdateTranslationAIScoreParams{
			ID: row.ID, QeNote: result.TextNote, AssignmentID: &assignmentID, ScopeTakesHuman: takesHuman,
			ListedStatus: row.Status, ListedText: row.ActiveText, ListedRichText: row.ActiveRichText,
		}); err != nil {
			return err
		}
		if comment == nil {
			return nil
		}
		n, err := q.CreateAICommentUnlessDuplicate(ctx, db.CreateAICommentUnlessDuplicateParams{TranslationID: row.ID, Content: *comment})
		if err != nil {
			logging.Error(ctx, err, "failed to create AI comment", "ai-step-comment-failed", logging.JobID(jobID), logging.TranslationID(row.ID))
			return errAICommentFailed
		}
		commented = n > 0
		return nil
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errAICommentFailed):
		return false, false
	case err != nil:
		logging.Error(ctx, err, "failed to save AI score", "ai-step-score-save-failed", logging.JobID(jobID), logging.TranslationID(row.ID))
		return false, false
	}
	return result.TextNote != nil || commented, commented
}

// leavesRowAlone: a verdict that changes neither a row's text nor its status
// nor an earlier step's verdict on it. Score and comment only never changes a
// confirmed row. An APE-only prompt (ai.ModeAPE), which never judges, without
// a postedit has nothing to fix: it leaves a confirmed row, and a row another
// step already judged (Judged, sent again by a scope that scores or rewrites),
// as they are. Such a row gets only what scoreConfirmed writes.
func leavesRowAlone(row db.ListPreTranslatedByFileRow, confirmed, mode string, result aiPredictResult) bool {
	if isConfirmed(row) && confirmed == stepdef.ConfirmedScore {
		return true
	}
	noFix := mode == ai.ModeAPE && (result.Postedit == nil || strings.TrimSpace(*result.Postedit) == "")
	return noFix && (isConfirmed(row) || row.Judged)
}

// keepConfirmedApproval: a verdict that approves a confirmed row without
// changing its text keeps the approval it has, so a person's approval does
// not turn into an AI one.
func keepConfirmedApproval(row db.ListPreTranslatedByFileRow, params *db.UpdateTranslationPredictParams) {
	if isConfirmed(row) && params.PredictOutcome.Valid && params.PredictOutcome.PredictOutcome == db.PredictOutcomeApproved {
		params.Status = row.Status
	}
}
