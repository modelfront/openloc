package qa

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/segmentbulk"
)

// jobScope is what every check on one job's rows shares: the segment scope,
// the enabled rules and the QA profile's scope (which rows a run checks).
// profileAssigned is false when the project has no QA profile (rs is then
// empty).
type jobScope struct {
	sc              segmentScope
	rs              ruleSet
	scope           Scope
	profileAssigned bool
	// viewTasks keeps a whole-job run to the rows these filtered view tasks
	// hold; nil checks every row.
	viewTasks []int64
}

// resolveJobScope loads the job's project, QA profile and rules. The job must
// come from a tenant-scoped lookup.
func (s *Service) resolveJobScope(ctx context.Context, job db.Job, tenantID int64) (jobScope, error) {
	project, profile, err := s.jobSettings(ctx, job, tenantID)
	if err != nil {
		return jobScope{}, err
	}
	js := jobScope{sc: segmentScope{
		fileID:            job.FileID,
		settingsProfileID: project.SettingsProfileID,
		sourceLanguage:    project.SourceLanguage,
		targetLanguage:    job.TargetLanguage,
	}}
	if profile.QaProfileID == nil {
		return js, nil
	}
	if js.rs, err = s.loadRules(ctx, *profile.QaProfileID, job.TargetLanguage); err != nil {
		return jobScope{}, err
	}
	if js.scope, err = s.profileScope(ctx, *profile.QaProfileID); err != nil {
		return jobScope{}, err
	}
	js.profileAssigned = true
	if js.sc.projectDomain, err = s.termProjectDomain(ctx, js.rs, tenantID, project.ID); err != nil {
		return jobScope{}, err
	}
	js.sc.matchDomain = js.rs.matchDomain
	return js, nil
}

// JobQAProfile reports whether the job's project has a QA profile, which a
// QA run needs, and that profile's scope. The job must come from a
// tenant-scoped lookup.
func (s *Service) JobQAProfile(ctx context.Context, job db.Job, tenantID int64) (bool, *Scope, error) {
	_, profile, err := s.jobSettings(ctx, job, tenantID)
	if err != nil || profile.QaProfileID == nil {
		return false, nil, err
	}
	scope, err := s.profileScope(ctx, *profile.QaProfileID)
	if err != nil {
		return false, nil, err
	}
	return true, &scope, nil
}

// ErrNoQARules refuses a QA report on a profile with no check turned on: an
// empty report would read as a clean one.
var ErrNoQARules = errors.New("the QA profile has no checks turned on")

// CanReport says whether a QA report on the job means anything: its project
// has a QA profile (else ErrNoQAProfile) with a check turned on for the job's
// language (else ErrNoQARules). The job must come from a tenant-scoped lookup.
func (s *Service) CanReport(ctx context.Context, job db.Job, tenantID int64) error {
	js, err := s.resolveJobScope(ctx, job, tenantID)
	if err != nil {
		return err
	}
	if !js.profileAssigned {
		return ErrNoQAProfile
	}
	if js.rs.empty() {
		return ErrNoQARules
	}
	return nil
}

// jobSettings loads the job's project and its settings profile. The job must
// come from a tenant-scoped lookup.
func (s *Service) jobSettings(ctx context.Context, job db.Job, tenantID int64) (db.Project, db.SettingsProfile, error) {
	// safe: job.FileID is FK-bound to the tenant-scoped job row.
	file, err := s.queries.GetFile(ctx, job.FileID)
	if err != nil {
		return db.Project{}, db.SettingsProfile{}, fmt.Errorf("get file: %w", err)
	}
	project, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: tenantID})
	if err != nil {
		return db.Project{}, db.SettingsProfile{}, fmt.Errorf("get project: %w", err)
	}
	// safe: project.SettingsProfileID is FK-bound through the validated chain.
	profile, err := s.queries.GetSettingsProfile(ctx, project.SettingsProfileID)
	if err != nil {
		return db.Project{}, db.SettingsProfile{}, fmt.Errorf("get settings profile: %w", err)
	}
	return project, profile, nil
}

// JobChecker runs the confirm-time QA check on many rows of one job, loading
// the project, its rules and its glossary once instead of once per row.
type JobChecker struct {
	s  *Service
	js jobScope
	// terms is the glossary, loaded by the first check (loadTerms).
	terms       *termIndex
	termsLoaded bool
}

// JobChecker builds a checker for the job's rows. The job must come from a
// tenant-scoped lookup.
func (s *Service) JobChecker(ctx context.Context, job db.Job, tenantID int64) (*JobChecker, error) {
	js, err := s.resolveJobScope(ctx, job, tenantID)
	if err != nil {
		return nil, err
	}
	return &JobChecker{s: s, js: js}, nil
}

// RunAndPersistSelection is RunAndPersistJob for the given rows of the job:
// it checks their stored text and replaces their findings. Ids that are not
// rows of the job are left alone. Returns ErrNoQAProfile when the project has
// no QA profile.
func (s *Service) RunAndPersistSelection(ctx context.Context, jobID, tenantID int64, ids []int64) (JobRunResult, error) {
	ids, err := segmentbulk.NormalizeIDs(ids)
	if err != nil {
		return JobRunResult{}, err
	}
	job, err := s.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if err != nil {
		return JobRunResult{}, fmt.Errorf("get job: %w", err)
	}
	js, err := s.resolveJobScope(ctx, job, tenantID)
	if err != nil {
		return JobRunResult{}, err
	}
	if !js.profileAssigned {
		return JobRunResult{}, ErrNoQAProfile
	}
	return s.runSelection(ctx, job, js, ids, func() (*termIndex, error) { return s.loadRunTerms(ctx, js) })
}

// runSelection checks the job's rows among ids that are inside the job's
// shown scope (shownScope). terms loads the run's terms; it is not called
// when no such row is left.
func (s *Service) runSelection(ctx context.Context, job db.Job, js jobScope, ids []int64,
	terms func() (*termIndex, error)) (JobRunResult, error) {
	// QA only reads the rows: a linguist checks the whole file, their parts
	// or not.
	rows, _, err := segmentbulk.JobRows(ctx, s.queries, job, auth.UserIDFromContext(ctx), ids)
	if err != nil {
		return JobRunResult{}, err
	}
	if js.scope, err = shownScope(job, js); err != nil {
		return JobRunResult{}, err
	}
	found, excluded, err := s.inScope(ctx, ids, rows, js.scope)
	if err != nil {
		return JobRunResult{}, err
	}
	// No enabled rules: the selected rows keep no findings, as in a job run.
	if js.rs.empty() {
		if err := s.queries.DeleteQAResultsForTranslations(ctx, found); err != nil {
			return JobRunResult{}, fmt.Errorf("clear QA results: %w", err)
		}
		return JobRunResult{NoRules: true, Excluded: excluded}, nil
	}

	if len(found) == 0 {
		return JobRunResult{Excluded: excluded}, nil
	}
	idx, err := terms()
	if err != nil {
		return JobRunResult{}, err
	}
	result := JobRunResult{Excluded: excluded}
	for page := range slices.Chunk(found, runPageSize) {
		batch := make([]qaRow, 0, len(page))
		for _, id := range page {
			r := rows[id]
			batch = append(batch, qaRow{id: r.ID, source: r.SourceText, target: ptr.Deref(r.ActiveText),
				sourceRich: ptr.Deref(r.SourceRichText), targetRich: ptr.Deref(r.ActiveRichText),
				maxLength: int(ptr.Deref(r.MaxLength))})
		}
		n, err := s.runRows(ctx, js, idx, batch)
		result.Findings += n
		if err != nil {
			return result, err
		}
	}
	return result, nil
}
