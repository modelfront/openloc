package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"openloc/internal/ai"
	"openloc/internal/aiengine"
	"openloc/internal/airouter"
	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/enginehealth"
	"openloc/internal/extension"
	"openloc/internal/featureuse"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/planlimit"
	"openloc/internal/ptr"
	"openloc/internal/stepdef"
	"openloc/internal/timing"
)

// AIStepResult reports the outcome of a QE+APE workflow-step predict run.
type AIStepResult struct {
	Total        int `json:"total"`
	AutoApproved int `json:"auto_approved"`
	NeedsReview  int `json:"needs_review"`
	// Commented counts the segments that got a new AI comment.
	Commented int `json:"commented"`
	// Scored counts the confirmed segments a scope that scores them
	// (stepdef.ConfirmedScore) scored without changing them.
	Scored int `json:"scored"`
	// Mode is the output mode the step ran, e.g. ai.ModeComment; empty on a
	// skip before the engine resolved.
	Mode       string          `json:"mode,omitempty"`
	SkipReason PhaseSkipReason `json:"skip_reason,omitempty"`
	// Skipped counts the segments the run left out, by reason and type;
	// Total is the number it sent. Empty on a skip before the list was read.
	Skipped []AIStepSkip `json:"skipped,omitempty"`
	// Reviewed is how far a comment-only step got in its list: what
	// WithReviewed takes when a run that waited for the plan's allowance goes
	// on.
	Reviewed Reviewed `json:"-"`
}

// PhaseSkipNoAIStep — the job's active workflow step carries no AI router, so
// there's nothing for RunAIStep to do. A benign no-op for the activation hook;
// the manual re-run endpoint surfaces it as a 400.
const PhaseSkipNoAIStep PhaseSkipReason = "no_ai_step"

// PhaseSkipNoEngineForLanguage — the step's AI router has no rule for the
// job's target language and no default engine, so nothing reviews this job.
// Benign like PhaseSkipNoAIStep; the manual re-run endpoint names the fix.
const PhaseSkipNoEngineForLanguage PhaseSkipReason = "no_engine_for_language"

// predictVerdict is a backend's verdict on one row, keyed by translation id.
// When Postedit is set it replaces the translation, and PosteditApproved
// (not Approved) decides the approval.
type predictVerdict struct {
	ID               string
	Approved         bool
	Postedit         *string
	PosteditApproved *bool
}

// aiPredictResult is one segment's predict verdict, normalized so outcome
// routing (routePredictOutcome / routeQEOutcome) is shared across backends.
// Note carries a 0-100 score (→ translations.qe_note) and Comment a
// reviewer-facing remark (→ an AI-authored segment comment).
type aiPredictResult struct {
	predictVerdict
	Note    *string
	Comment *string
	// PosteditRichText is the postedit with its inline tags decoded back to
	// markup. Nil when the segment has no tags or there is no postedit.
	PosteditRichText *string
	// Suggested is the text the AI suggests, whether or not the verdict
	// applies it; nil when it suggests none. TextNote is the 0-100 score of
	// the row's text as it stands, where Note may be the postedit's. Both are
	// read for a confirmed row the run may not change.
	Suggested *string
	TextNote  *string
	// UnknownTags are chip labels the model returned that decode could not
	// resolve. Nothing downstream can spot these — a leftover `{4}` is
	// indistinguishable from a real placeholder — so they become a comment.
	UnknownTags []string
}

// aiComment is the reviewer-facing comment for one result: the model's own
// remark, plus a note about any inline tag chip it returned that could not be
// resolved back to markup.
//
// The tag note is the only signal those leftovers produce. A stray `{4}` in the
// target renders exactly like a real placeholder, so the tag QA rule compares it
// as a match and reports nothing — it would reach the delivered file unnoticed.
func aiComment(r aiPredictResult) *string {
	parts := make([]string, 0, 2)
	if r.Comment != nil {
		parts = append(parts, *r.Comment)
	}
	if len(r.UnknownTags) > 0 {
		parts = append(parts, fmt.Sprintf(
			"AI returned inline tags that do not match the source: %s. Check the tags in this segment.",
			strings.Join(r.UnknownTags, ", ")))
	}
	if len(parts) == 0 {
		return nil
	}
	joined := strings.Join(parts, "\n\n")
	return &joined
}

// aiPredictRunner scores one batch of pending rows. Implementations: the
// extension closure (aistep_ext.go) and the LLM closure (aistep_llm.go). A
// result may be missing for a row — the routing loop skips rows without a
// result.
type aiPredictRunner func(ctx context.Context, batch []db.ListPreTranslatedByFileRow, batchIdx, totalBatches int) ([]aiPredictResult, error)

// RunAIStep runs the QE+APE predict for the job's currently-active workflow
// step. The step's engine row matching the job's source→target pair
// decides the backend:
//   - a row without a system prompt runs the extension its key belongs to;
//     it is routed as APE when the extension has the ape capability, else QE;
//   - an LLM row (system prompt + model preset) runs Claude/OpenAI with the
//     {status, postedit, score} output contract; QE-vs-APE derives from the
//     prompt's output mode (out_text ⇒ APE).
//
// Either way the file's pre_translated rows (MT and TM/fuzzy alike) for the
// job's target language are scored and routed:
//   - QE  auto-approves where approved; everything else drops to the human.
//   - APE additionally applies the postedit and auto-approves where the
//     postedit is approved (routePredictOutcome).
//
// It returns counts for the manual re-run endpoint. A benign no-op sets
// SkipReason with a nil error (no active AI step / provider not connected /
// nothing pre-translated). A provider request failure is surfaced as an
// httputil.ClientError carrying an actionable message.
//
// Tenant scoping: the file is loaded via GetFileTenant, so a cross-tenant jobID
// is rejected at the DB layer before any provider call.
//
// onProgress (optional) is reported once per provider batch with phase
// PhaseQEAPE; the run stops between batches when ctx is cancelled.
func (s *Service) RunAIStep(ctx context.Context, tenantID, jobID int64, onProgress ProgressFunc) (AIStepResult, error) {
	var res AIStepResult

	job, err := s.queries.GetJob(ctx, jobID)
	if err != nil {
		return res, fmt.Errorf("get job %d: %w", jobID, err)
	}
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: job.FileID, TenantID: tenantID})
	if err != nil {
		return res, fmt.Errorf("get file %d: %w", job.FileID, err)
	}
	project, err := s.queries.GetProjectByID(ctx, file.ProjectID)
	if err != nil {
		return res, fmt.Errorf("get project %d: %w", file.ProjectID, err)
	}

	// Resolve the active step, then its AI router → the engine for this job's
	// target language.
	step, err := s.queries.GetActiveStepForJob(ctx, jobID)
	if err != nil {
		return res, fmt.Errorf("no active workflow step for job %d: %w", jobID, err)
	}
	ws, err := s.queries.GetWorkflowStep(ctx, step.WorkflowStepID)
	if err != nil {
		return res, fmt.Errorf("get workflow step %d: %w", step.WorkflowStepID, err)
	}
	if ws.AiRouterID == nil {
		res.SkipReason = PhaseSkipNoAIStep
		return res, nil
	}
	engineID, err := airouter.ResolveEngineID(ctx, s.queries, tenantID, *ws.AiRouterID, job.TargetLanguage)
	if err != nil {
		return res, fmt.Errorf("resolve AI router %d: %w", *ws.AiRouterID, err)
	}
	if engineID == nil {
		res.SkipReason = PhaseSkipNoEngineForLanguage
		return res, nil
	}
	engine, err := s.queries.GetAIEngine(ctx, db.GetAIEngineParams{ID: *engineID, TenantID: tenantID})
	if err != nil {
		return res, fmt.Errorf("get AI engine %d: %w", *engineID, err)
	}
	// Switched off, same as an MT engine: the router points at something that
	// cannot run, which fails the job rather than quietly skipping
	if !engine.Enabled {
		return res, aiStepUnusable(&EngineUnusableError{EngineName: engine.Name, Reason: enginehealth.Disabled})
	}
	// Only qe_ape-purpose engines review. The router save path
	// validates this too (airouter.Validate); the guard catches older rows
	// saved before that check.
	if engine.Purpose != aiengine.PurposeQEAPE {
		logging.Warn(ctx, nil, "AI engine is an MT engine; QE+APE skipped", "ai-step-engine-is-mt", logging.JobID(jobID), logging.AIEngineID(engine.ID))
		res.SkipReason = PhaseSkipNoAIStep
		return res, nil
	}

	sourceLang := project.SourceLanguage
	targetLang := job.TargetLanguage
	stepName := ws.Name

	// Debug-recorder context for every provider call this step makes (both
	// the extension and LLM runners receive this ctx via the batching loop).
	ctx = llmdebug.WithMeta(ctx, llmdebug.Meta{
		TenantID: tenantID, JobID: jobID, FileID: file.ID, Project: project.Name, Step: stepName,
	})
	ctx = aiusage.WithMeta(ctx, aiusage.Meta{
		TenantID: tenantID, AIEngineID: engine.ID, AIEngineName: engine.Name, Purpose: engine.Purpose,
		ProjectID: project.ID, JobID: jobID,
	})

	// Resolve which of the engine's language-routing rows applies to this
	// job's pair (wildcards supported — same matcher as the AI-as-MT path).
	engineRows, err := s.queries.ListAIEngineRows(ctx, engine.ID)
	if err != nil {
		return res, fmt.Errorf("list rows for AI engine %d: %w", engine.ID, err)
	}
	matchedRow := matchAIEngineRow(engineRows, sourceLang, targetLang)
	if matchedRow == nil {
		// The engine has no row covering this job's language pair — nothing to
		// run. Benign no-op (mirrors "no AI step").
		res.SkipReason = PhaseSkipNoAIStep
		return res, nil
	}
	// The key this row ran with was deleted from Integrations.
	if !enginehealth.RowRuns(matchedRow.TokenID, matchedRow.Provider) {
		return res, aiStepUnusable(&EngineUnusableError{EngineName: engine.Name, Reason: enginehealth.NoKey})
	}

	// Resolve the backend for the matched row: a row without a system prompt
	// runs an extension, a row with one runs an LLM.
	var (
		runPredict    aiPredictRunner
		mode          string
		detailsSource string
		detailsModel  string
		batchSize     = llmPredictBatchSize
		predictStage  = timing.StageAIPredictLLM
	)
	if matchedRow.SystemPromptID == nil {
		var skip PhaseSkipReason
		var pred extension.BatchPredictor
		pred, skip, err = s.resolveExtensionPredictor(ctx, tenantID, engine.Name, *matchedRow.TokenID)
		if err != nil {
			return res, err
		}
		if skip != "" {
			logging.Info(ctx, "integrations not configured, predict skipped", "ai-step-extensions-unconfigured", logging.JobID(jobID))
			res.SkipReason = skip
			return res, nil
		}
		mode = "qe"
		if pred.APE() {
			mode = "qe_ape"
		}
		detailsSource = pred.Provider()
		batchSize = pred.BatchSize()
		predictStage = timing.StageAIPredictExtension
		key := ai.KeyUse{TenantID: tenantID, TokenID: *matchedRow.TokenID, Ciphertext: pred.KeyCiphertext()}
		runPredict = s.extensionPredictRunner(pred, key, file, project, stepName, jobID, sourceLang, targetLang)
	} else {
		var skip PhaseSkipReason
		runPredict, mode, detailsSource, detailsModel, skip, err = s.resolveLLMPredictRunner(ctx, tenantID, engine.Name, matchedRow, stepName, jobID, project, file, sourceLang, targetLang)
		if err != nil {
			return res, err
		}
		if skip != "" {
			res.SkipReason = skip
			return res, nil
		}
	}

	res.Mode = mode

	// A comment-only review changes nothing, so it reads every segment with
	// text, people's and locked ones included. A round that re-runs its AI
	// after a rollback reviews every unconfirmed, unlocked segment with text;
	// any other run the segments waiting for review whose type the step's
	// scope keeps, and the confirmed ones when the scope scores or rewrites
	// them.
	commentOnly := mode == ai.ModeComment
	scope, err := stepdef.ParseScope(ws.Scope)
	if err != nil {
		return res, err
	}
	// A scope that keeps people's text lets the write guard take it too.
	takesHuman := !slices.Contains(scope.ExcludeTypes, stepdef.ScopeHuman)
	// A plan whose day's allowance is used sends nothing: one row is enough
	// to tell a run that waits from a run with nothing to do.
	day, room, err := planlimit.RoomToday(ctx, s.allowance, tenantID)
	if err != nil {
		return res, err
	}
	list := db.ListPreTranslatedByFileParams{
		FileID: file.ID, TargetLanguage: targetLang, ReviewAll: step.AiReviewAll,
		EveryTranslation: commentOnly, Scope: ws.Scope, AssignmentID: &step.ID,
	}
	if !room {
		list.MaxRows = ptr.To(int32(1))
	}
	pending, err := s.queries.ListPreTranslatedByFile(ctx, list)
	if err != nil {
		return res, fmt.Errorf("list pre-translated: %w", err)
	}
	res.Reviewed = ReviewedFrom(ctx)
	// The one row read on a used day is the file's first, which says nothing
	// about the rows after the reviewed one: the run waits and keeps its place.
	if !room && len(pending) > 0 {
		return res, planlimit.ErrWaits
	}
	listed := len(pending)
	if commentOnly {
		pending = afterReviewed(pending, res.Reviewed)
	}
	res.Total = len(pending)
	if res.Skipped, err = s.aiStepSkips(ctx, list, listed-len(pending)); err != nil {
		return res, err
	}
	// Saved before the first AI call: a failure here costs no call, and a run
	// that stops or fails later still replaces the previous run's numbers.
	if err := s.saveAILastRun(ctx, step.ID, res); err != nil {
		return res, err
	}
	if len(pending) == 0 {
		res.SkipReason = PhaseSkipNoSegments
		return res, nil
	}

	// The predict backend decides which slug the batches land under, so a
	// dashboard can compare an extension against an LLM reviewer.
	predictMeta := []timing.Option{timing.Meta("source", detailsSource)}
	if detailsModel != "" {
		predictMeta = append(predictMeta, timing.Meta("model", detailsModel))
	}

	// Provider calls run up to aiPredictMaxInFlight batches at once; their
	// results are routed and written here, one batch at a time in file order.
	// After a failed batch no more are sent, but the answers of the batches
	// already in flight are still written, so a retry does not pay for them
	// again; then the step fails. A comment-only run is the exception: it
	// leaves nothing on a row, so a retry sends every segment again and only
	// the wording check keeps its comments from repeating.
	totalBatches := (len(pending) + batchSize - 1) / batchSize
	predictions := predictConcurrently(ctx, runPredict, pending, day, batchSize, aiPredictMaxInFlight, predictStage, predictMeta)
	defer predictions.stop()
	countRun := sync.OnceFunc(func() { s.featureUse.AddRun(ctx, tenantID, featureuse.AISteps) })
	var failed error
	for batchIdx := 0; batchIdx < totalBatches; batchIdx++ {
		start := batchIdx * batchSize
		end := min(start+batchSize, len(pending))
		batch := pending[start:end]
		var results []aiPredictResult
		if failed == nil {
			var err error
			results, err = predictions.wait(batchIdx)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return res, fmt.Errorf("qe/ape aborted (reviewed %d/%d): %w", start, len(pending), ctxErr)
			}
			if err != nil {
				failed = err
				predictions.halt()
				continue
			}
		} else {
			var ok bool
			if results, ok = predictions.received(batchIdx); !ok {
				continue
			}
		}

		countRun()

		// Everything from here to the end of the batch is local routing and
		// DB writes — separated from the provider call so a slow QE+APE step
		// can be blamed on the right side of the wire.
		// Sibling of the predict span above, not a child — distinct ctx name so
		// the loop's next iteration still branches off the batch loop's ctx.
		routeCtx, doneRoute := timing.Start(ctx, timing.StageAIRouteApply)

		resultMap := make(map[string]aiPredictResult, len(results))
		for _, r := range results {
			resultMap[r.ID] = r
		}

		// Rows this batch's APE rewrote, for the stale-QA drop below. Scoped to
		// the batch so the delete stays a small array.
		var rewritten []int64

		for _, row := range batch {
			result, ok := resultMap[strconv.FormatInt(row.ID, 10)]
			if !ok {
				logging.Warn(ctx, nil, "predict returned no result for translation", "ai-step-no-result", logging.JobID(jobID), logging.TranslationID(row.ID))
				continue
			}
			// Comment-only: the comment is the whole outcome. No predict
			// write, no history row — the segment's text and status stay
			// exactly as they were.
			if commentOnly {
				if s.addAIComment(routeCtx, jobID, row.ID, result) {
					res.Commented++
				}
				continue
			}
			if leavesRowAlone(row, scope.Confirmed, mode, result) {
				scored, commented := s.scoreConfirmed(routeCtx, jobID, step.ID, takesHuman, row, result)
				if scored && scope.Confirmed == stepdef.ConfirmedScore {
					res.Scored++
				}
				if commented {
					res.Commented++
				}
				continue
			}
			var params db.UpdateTranslationPredictParams
			if mode != "qe" {
				params = routePredictOutcome(row, result)
			} else {
				params = routeQEOutcome(row, result)
			}
			keepConfirmedApproval(row, &params)
			params.QeNote = result.Note
			params.ReviewAll = step.AiReviewAll
			params.ScopeTakesHuman = takesHuman
			params.AssignmentID = &step.ID
			params.ListedStatus = db.NullTranslationStatus{TranslationStatus: row.Status, Valid: true}
			params.ListedText = row.ActiveText
			params.ListedRichText = row.ActiveRichText
			params.ResendScored = scope.Confirmed != stepdef.ConfirmedSkip
			params.RewriteConfirmed = scope.Confirmed == stepdef.ConfirmedRewrite
			if _, err := s.queries.UpdateTranslationPredict(routeCtx, params); err != nil {
				// ErrNoRows = a person confirmed or changed the row between
				// the fetch and this write. Skip it (and its history emission).
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				logging.Error(ctx, err, "failed to save predict result", "ai-step-save-failed", logging.JobID(jobID), logging.TranslationID(row.ID))
				continue
			}
			if params.Status == db.TranslationStatusNeedsReview {
				res.NeedsReview++
			} else {
				res.AutoApproved++
			}
			s.addAIComment(routeCtx, jobID, row.ID, result)
			if s.emitPredictHistory(routeCtx, row, params, result, predictBy{source: detailsSource, model: detailsModel, engineID: engine.ID, stepID: step.ID}) {
				rewritten = append(rewritten, row.ID)
			}
		}
		// The postedit replaced the target, so findings computed on the old
		// text no longer describe the row — ignores included, since the ignore
		// is fingerprinted on a message derived from that text.
		s.dropStaleQAResults(routeCtx, rewritten)
		doneRoute(nil)
		if failed == nil && commentOnly {
			last := batch[len(batch)-1]
			res.Reviewed = Reviewed{TranslationID: last.ID, Position: last.Position}
		}
		if onProgress != nil {
			onProgress(AIStepLabel(mode), end, len(pending))
		}
	}
	return res, failed
}
