package translation

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentbulk"
	"openloc/internal/taskedit"
)

// Unconfirm takes a confirmation away and changes nothing else: an approved or
// auto-approved segment goes to needs_review with the text, origin, AI verdict
// and QA findings it has, and translation memory keeps what the confirm wrote.
// The segment is not marked as edited: nobody changed its text. Each write
// records an `unconfirmed` history event in the job's current task.
//
// A segment that is not confirmed is already in the requested state. A locked
// segment is read-only, and one another user holds is left alone. The task
// guard holds as for a confirm: a manager's unconfirm on a completed task
// reopens it, and only when a row is written.

// UnconfirmResult is the row after an unconfirm, and whether the unconfirm
// reopened the job's completed task.
type UnconfirmResult struct {
	Translation  db.Translation
	TaskReopened bool
}

func isConfirmed(st db.TranslationStatus) bool {
	return st == db.TranslationStatusApproved || st == db.TranslationStatusAutoApproved
}

// UnconfirmOne unconfirms one segment of the file. A segment that is not
// confirmed comes back as it is. ErrLocked for a locked segment, a
// *hold.HeldError for one another user holds, ErrConflict when the segment
// changed between the checks and the write.
func (s *Service) UnconfirmOne(ctx context.Context, tenantID, userID, fileID, id int64) (UnconfirmResult, error) {
	t, err := s.queries.GetTranslationInFileTenant(ctx, db.GetTranslationInFileTenantParams{ID: id, FileID: fileID, TenantID: tenantID})
	if err != nil {
		return UnconfirmResult{}, err
	}
	if err := requireLinguistLanguage(ctx, s.queries, t.ID); err != nil {
		return UnconfirmResult{}, err
	}
	edit, err := s.guard.Check(ctx, tenantID, taskedit.Ref{TranslationID: id}, taskedit.Opts{})
	if err != nil {
		return UnconfirmResult{}, err
	}
	if !isConfirmed(t.Status) {
		return UnconfirmResult{Translation: t}, nil
	}
	if t.Locked {
		return UnconfirmResult{}, ErrLocked
	}
	if err := CheckHeld(ctx, s.queries, tenantID, id, userID); err != nil {
		return UnconfirmResult{}, err
	}
	jobIDs, err := database.FileJobIDs(ctx, s.queries, fileID, t.TargetLanguage)
	if err != nil {
		return UnconfirmResult{}, err
	}
	written, task, err := s.unconfirm(ctx, tenantID, userID, jobIDs, fileID, t.TargetLanguage, []int64{id}, edit)
	if err != nil {
		return UnconfirmResult{}, err
	}
	if len(written) == 0 {
		if err := CheckHeld(ctx, s.queries, tenantID, id, userID); err != nil {
			return UnconfirmResult{}, err
		}
		return UnconfirmResult{}, ErrConflict
	}
	out, err := s.queries.GetTranslationTenant(ctx, db.GetTranslationTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		return UnconfirmResult{}, err
	}
	return UnconfirmResult{Translation: out, TaskReopened: task.Reopened}, nil
}

// UnconfirmSelection unconfirms the given rows of the job: the editor's bulk
// Unconfirm. Rows that are not confirmed come back unchanged, locked rows as
// locked, rows another user holds as held.
func (s *Service) UnconfirmSelection(ctx context.Context, job db.Job, tenantID, userID int64, ids []int64) (segmentbulk.Result, error) {
	ids, err := segmentbulk.NormalizeIDs(ids)
	if err != nil {
		return segmentbulk.Result{}, err
	}
	rows, writable, err := segmentbulk.JobRows(ctx, s.queries, job, userID, ids)
	if err != nil {
		return segmentbulk.Result{}, err
	}
	edit, err := s.guard.Check(ctx, tenantID, taskedit.Ref{JobID: job.ID}, taskedit.Opts{})
	if err != nil {
		return segmentbulk.Result{}, err
	}
	var candidates []int64
	for _, id := range writable {
		if r, ok := rows[id]; ok && unconfirmSkip(r) == "" {
			candidates = append(candidates, id)
		}
	}
	var written []int64
	var task taskedit.Result
	if len(candidates) > 0 {
		if written, task, err = s.unconfirm(ctx, tenantID, userID, []int64{job.ID}, job.FileID, job.TargetLanguage, candidates, edit); err != nil {
			return segmentbulk.Result{}, err
		}
	}
	res := segmentbulk.Split(ids, written, rows, func(r segmentbulk.Row) segmentbulk.SkipReason {
		if reason := unconfirmSkip(r); reason != "" {
			return reason
		}
		return segmentbulk.Conflict
	})
	res.TaskReopened = task.Reopened
	return res, nil
}

// unconfirmSkip is why an unconfirm leaves the row alone, "" when it writes it.
func unconfirmSkip(r segmentbulk.Row) segmentbulk.SkipReason {
	switch {
	case !isConfirmed(r.Status):
		return segmentbulk.Unchanged
	case r.Locked:
		return segmentbulk.Locked
	case r.HeldByOther:
		return segmentbulk.Held
	}
	return ""
}

// unconfirm runs the write on ids of the file and language, all in one
// transaction under the job lock, in three steps whose order matters. It first
// locks the rows it will write and reads the status each has: with none, it
// stops and the task guard never runs, so a completed task stays completed.
// The guard then applies its decision, and a reopen gives every segment the
// status its closed round recorded. The write comes last, so the reopen cannot
// put an approval back, and it counts a row the reopen already took the
// approval from. Each row's history event goes to the task the guard answers:
// it names the person, which is what keeps a machine-only project out of the
// sweep, and the status the row had, which is what keeps an auto-approval a
// machine's (translation_machine_approved). Returns the ids written.
func (s *Service) unconfirm(ctx context.Context, tenantID, userID int64, jobIDs []int64, fileID int64, lang string, ids []int64, edit taskedit.Decision) ([]int64, taskedit.Result, error) {
	var written []int64
	var task taskedit.Result
	err := database.InJobsTx(ctx, s.pool, tenantID, jobIDs, func(tx pgx.Tx, q db.Querier) error {
		rows, err := q.LockUnconfirmableJobTranslations(ctx, db.LockUnconfirmableJobTranslationsParams{
			FileID: fileID, TargetLanguage: lang, Ids: ids, ActorID: &userID,
		})
		if err != nil || len(rows) == 0 {
			return err
		}
		if task, err = s.guard.ApplyInTx(ctx, tx, tenantID, edit); err != nil {
			return err
		}
		written = make([]int64, len(rows))
		prior := make([]string, len(rows))
		for i, r := range rows {
			written[i], prior[i] = r.ID, string(r.Status)
		}
		if err := q.UnconfirmJobTranslations(ctx, db.UnconfirmJobTranslationsParams{
			FileID: fileID, TargetLanguage: lang, Ids: written,
		}); err != nil {
			return err
		}
		if err := q.InsertUnconfirmedHistoryBatch(ctx, db.InsertUnconfirmedHistoryBatchParams{
			TranslationIds: written, PriorStatuses: prior, CreatedBy: userID,
			JobStepAssignmentID: activeStep(task), VendorTenantID: auth.ActingVendorID(ctx),
		}); err != nil {
			return fmt.Errorf("record history: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, taskedit.Result{}, fmt.Errorf("unconfirm translations: %w", err)
	}
	if len(written) == 0 {
		return nil, taskedit.Result{}, nil
	}
	s.guard.AfterCommit(ctx, tenantID, task)
	return written, task, nil
}
