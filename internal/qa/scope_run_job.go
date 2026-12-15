package qa

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentbulk"
)

// profileScope reads a QA profile's scope. id comes from a tenant-verified
// settings profile.
func (s *Service) profileScope(ctx context.Context, id int64) (Scope, error) {
	raw, err := s.queries.GetQAProfileScope(ctx, id)
	if err != nil {
		return Scope{}, fmt.Errorf("get QA profile scope: %w", err)
	}
	return ParseScope(raw)
}

// shownScope is the scope the job's findings are shown in: its last run's
// one-off scope, else the QA profile's (js.scope). The view qa_job_scopes is
// the same rule in SQL.
func shownScope(job db.Job, js jobScope) (Scope, error) {
	if job.QaRunScope == nil {
		return js.scope, nil
	}
	return ParseScope(job.QaRunScope)
}

// inScope keeps the ids that are rows of the job (rows) and inside scope, in
// the order given, and counts the rows it leaves out.
func (s *Service) inScope(ctx context.Context, ids []int64, rows map[int64]segmentbulk.Row, scope Scope) ([]int64, int, error) {
	found := make([]int64, 0, len(rows))
	for _, id := range ids {
		if _, ok := rows[id]; ok {
			found = append(found, id)
		}
	}
	if scope.IsDefault() || len(found) == 0 {
		return found, 0, nil
	}
	kept, err := s.queries.FilterTranslationIDsInQAScope(ctx, db.FilterTranslationIDsInQAScopeParams{
		Ids: found, Scope: scope.JSON(),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("filter QA scope: %w", err)
	}
	keep := make(map[int64]bool, len(kept))
	for _, id := range kept {
		keep[id] = true
	}
	out := found[:0]
	for _, id := range found {
		if keep[id] {
			out = append(out, id)
		}
	}
	return out, len(found) - len(out), nil
}

// runWholeJob checks every row of the job inside the run's scope: override
// when set (a one-off run), else the QA profile's. It records the one-off
// scope on the job, so the findings are shown in the scope they were checked
// in until the next run; a run kept to filtered view tasks records none, as
// it covers only their rows of the file. Rows outside the scope are not
// checked and keep their findings. terms loads the run's terms.
func (s *Service) runWholeJob(ctx context.Context, job db.Job, js jobScope, override *Scope,
	terms func() (*termIndex, error)) (JobRunResult, error) {
	var runScope []byte // NULL: the profile's scope
	if override != nil {
		js.scope = *override
		runScope = override.JSON()
	}
	if js.viewTasks == nil {
		if err := s.queries.SetJobQARunScope(ctx, db.SetJobQARunScopeParams{ID: job.ID, Scope: runScope}); err != nil {
			return JobRunResult{}, fmt.Errorf("set QA run scope: %w", err)
		}
	}
	scope := js.scope.JSON()
	excluded, err := s.queries.CountTranslationsOutOfQAScope(ctx, db.CountTranslationsOutOfQAScopeParams{
		FileID: job.FileID, TargetLanguage: job.TargetLanguage, Scope: scope, ViewTaskIds: js.viewTasks,
	})
	if err != nil {
		return JobRunResult{}, fmt.Errorf("count rows out of QA scope: %w", err)
	}
	// With no enabled rules there are no findings to keep, so clearing the
	// rows in scope is the honest state — otherwise the previous run's issues
	// would outlive the rules that produced them.
	if js.rs.empty() {
		if err := s.queries.DeleteQAResultsForJob(ctx, db.DeleteQAResultsForJobParams{
			FileID: job.FileID, TargetLanguage: job.TargetLanguage, Scope: scope, ViewTaskIds: js.viewTasks,
		}); err != nil {
			return JobRunResult{}, fmt.Errorf("clear QA results: %w", err)
		}
		return JobRunResult{NoRules: true, Excluded: int(excluded)}, nil
	}
	idx, err := terms()
	if err != nil {
		return JobRunResult{}, err
	}
	result, err := s.runJobPages(ctx, job, js, idx)
	result.Excluded = int(excluded)
	return result, err
}
