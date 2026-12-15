package portal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/project"
)

// noticeTimeout bounds the check and the notice: the failure paths that call
// it often hold a cancelled context.
const noticeTimeout = 5 * time.Second

// Notifier tells the customer of a portal request once that it is finished:
// every target language of every file is done or failed. Their request then
// reads anything but running (buildRequest). It implements
// notification.JobSettledNotifier.
type Notifier struct {
	q    db.Querier
	send func(context.Context, notification.Event) error
}

// NewNotifier sends the notice through send (notification.Service.Send).
func NewNotifier(q db.Querier, send func(context.Context, notification.Event) error) *Notifier {
	return &Notifier{q: q, send: send}
}

// JobSettled sends the request's notice when jobID was the last job of a
// portal request still running. Any other job, and a request told already,
// sends nothing. Best-effort: a failure is logged, never returned, since the
// job's own write has happened.
func (n *Notifier) JobSettled(ctx context.Context, tenantID, jobID int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noticeTimeout)
	defer cancel()
	if err := n.jobSettled(ctx, tenantID, jobID); err != nil {
		logging.Warn(ctx, err, "portal request notice not sent", "portal-request-notice-failed", logging.JobID(jobID))
	}
}

// ProjectSettled sends the request's notice when nothing in it runs any
// more: the end of a send whose jobs all finished while it stored its files
// calls it, since no job settles after that. Best-effort, like JobSettled.
func (n *Notifier) ProjectSettled(ctx context.Context, tenantID, projectID int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noticeTimeout)
	defer cancel()
	if err := n.projectSettled(ctx, tenantID, projectID); err != nil {
		logging.Warn(ctx, err, "portal request notice not sent", "portal-request-notice-failed", logging.ProjectID(projectID))
	}
}

func (n *Notifier) jobSettled(ctx context.Context, tenantID, jobID int64) error {
	job, err := n.q.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get job: %w", err)
	}
	f, err := n.q.GetFileTenant(ctx, db.GetFileTenantParams{ID: job.FileID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get file: %w", err)
	}
	return n.projectSettled(ctx, tenantID, f.ProjectID)
}

func (n *Notifier) projectSettled(ctx context.Context, tenantID, projectID int64) error {
	p, err := n.q.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project: %w", err)
	}
	// A send still storing files would make the request read as finished
	// too early; it checks again when it ends.
	if p.CreatedVia != project.CreatedViaPortal || p.CreatedBy == nil || p.PortalNotifiedAt.Valid ||
		p.PortalSendsOpen > 0 || p.Status == db.ProjectStatusDraft {
		return nil
	}
	jobs, err := n.q.ListPortalProjectJobs(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list request jobs: %w", err)
	}
	r := buildRequest(p, toJobRows(jobs))
	if r.Status == StatusRunning {
		return nil
	}
	// Two jobs that settle at once may both get here; the claim lets one send.
	claimed, err := n.q.ClaimPortalNotice(ctx, db.ClaimPortalNoticeParams{ID: p.ID, TenantID: tenantID})
	if err != nil {
		return fmt.Errorf("claim request notice: %w", err)
	}
	if claimed == 0 {
		return nil
	}
	total, failed := 0, 0
	for _, file := range r.Files {
		for _, l := range file.Languages {
			total++
			if l.Status == StatusFailed {
				failed++
			}
		}
	}
	return n.send(ctx, notification.Event{
		Type: notification.EventPortalRequestReady, TenantID: tenantID, RecipientID: *p.CreatedBy,
		ProjectID: p.ID, ProjectName: p.Name, TaskCount: total, FailedCount: failed,
		LinkPath: fmt.Sprintf("/projects/%d", p.ID),
	})
}
