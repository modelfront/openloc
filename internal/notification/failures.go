package notification

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
)

// JobFailure is one job that ended in status failed.
type JobFailure struct {
	TenantID  int64
	JobID     int64
	StartedBy *int64 // nil for an automated run
	MT        bool   // the machine translation step failed
	Reason    string // the job's error message
}

// JobFailureNotifier is what the failure paths depend on; *Service implements it.
type JobFailureNotifier interface {
	NotifyJobFailed(ctx context.Context, f JobFailure) error
}

// JobSettledNotifier sends what a project owes once a job of it stops
// running (done or failed for good); portal.Notifier implements it.
type JobSettledNotifier interface {
	JobSettled(ctx context.Context, tenantID, jobID int64)
}

// NotifyJobFailed tells the person who started the run and the project's
// creator, once each. The customer of a portal request is left out: they hear
// once, when the whole request is finished (JobSettledNotifier). It runs on a
// fresh context because the failure paths usually hold a cancelled one.
func (s *Service) NotifyJobFailed(ctx context.Context, f JobFailure) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	job, err := s.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: f.JobID, TenantID: f.TenantID})
	if err != nil {
		return err
	}
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: job.FileID, TenantID: f.TenantID})
	if err != nil {
		return err
	}
	project, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: f.TenantID})
	if err != nil {
		return err
	}
	typ := EventJobFailed
	if f.MT {
		typ = EventMTFailed
	}
	e := Event{
		Type: typ, TenantID: f.TenantID, JobID: f.JobID, ProjectID: project.ID,
		ProjectName: project.Name, FileName: file.Name, TargetLang: job.TargetLanguage, Reason: f.Reason,
	}
	var errs []error
	for _, id := range failureRecipients(f.StartedBy, project.CreatedBy) {
		if isPortalRequester(project, id) {
			continue
		}
		e.RecipientID = id
		errs = append(errs, s.Send(ctx, e))
	}
	return errors.Join(errs...)
}

// failureRecipients is the starter then the creator, without duplicates.
func failureRecipients(ids ...*int64) []int64 {
	var out []int64
	for _, id := range ids {
		if id == nil || *id == 0 {
			continue
		}
		dup := false
		for _, seen := range out {
			dup = dup || seen == *id
		}
		if !dup {
			out = append(out, *id)
		}
	}
	return out
}

// isPortalRequester reports whether userID sent the portal request p.
func isPortalRequester(p db.Project, userID int64) bool {
	return p.CreatedVia == "portal" && p.CreatedBy != nil && *p.CreatedBy == userID
}

// portalRequester reports whether userID sent the portal request projectID;
// false when the project is not in tenantID.
func (s *Service) portalRequester(ctx context.Context, tenantID, projectID, userID int64) (bool, error) {
	if projectID == 0 {
		return false, nil
	}
	p, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("notification: get project: %w", err)
	}
	return isPortalRequester(p, userID), nil
}
