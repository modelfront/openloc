package attachbatch

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/planlimit"
	"openloc/internal/projectarchive"
)

// maxAttempts is how often a file is claimed before it is given up: a file
// that crashes the worker every time must not hold the rest of the batch.
const maxAttempts = 3

// Errors a file row shows. They are read by the assistant and the user.
const (
	errUploadGone    = "The attachment expired or was removed before it was added. Attach the file again."
	errProjectGone   = "The project was deleted before this file was added."
	errAccessChanged = "The sender's access changed before this file was added."
	errTooManyTries  = "The file could not be added after several attempts."
)

// errNotAdded rolls back a file whose batch row is no longer running: another
// run already finished it.
var errNotAdded = errors.New("attach batch file is no longer running")

// Run adds the open files of the batch of tenantID, one at a time, in order.
// A batch that is gone or belongs to another tenant is left alone. One run
// per batch works at a time: while another holds the batch's lock, Run
// returns at once.
func (s *Service) Run(ctx context.Context, tenantID, batchID int64) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for the attach batch lock: %w", err)
	}
	defer conn.Release()
	lq := db.New(conn)
	locked, err := lq.TryLockAttachBatch(ctx, batchID)
	if err != nil {
		return fmt.Errorf("take the attach batch lock: %w", err)
	}
	if !locked {
		logging.Info(ctx, "attach batch already running elsewhere; this run stops", "attach-batch-already-running",
			logging.TenantID(tenantID))
		return nil
	}
	// The lock belongs to the connection, which goes back to the pool:
	// release it even when ctx is done.
	defer func() {
		if _, err := lq.UnlockAttachBatch(context.WithoutCancel(ctx), batchID); err != nil {
			logging.Error(ctx, err, "attach batch lock not released", "attach-batch-unlock-failed", logging.TenantID(tenantID))
		}
	}()
	return s.runLocked(ctx, tenantID, batchID)
}

func (s *Service) runLocked(ctx context.Context, tenantID, batchID int64) error {
	b, err := s.q.GetAttachBatch(ctx, db.GetAttachBatchParams{ID: batchID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		logging.Info(ctx, "attach batch skipped: no such batch in this tenant", "attach-batch-nothing", logging.TenantID(tenantID))
		return nil
	}
	if err != nil {
		return fmt.Errorf("get attach batch: %w", err)
	}
	if b.Status == StatusDone || b.Status == StatusFailed {
		return nil
	}
	actx, ok, err := s.actAs(ctx, b)
	if err != nil {
		return err
	}
	if !ok {
		return s.finish(ctx, b, errAccessChanged)
	}
	if err := s.q.StartAttachBatch(ctx, db.StartAttachBatchParams{ID: b.ID, TenantID: tenantID}); err != nil {
		return fmt.Errorf("start attach batch: %w", err)
	}
	files, err := s.q.ListAttachBatchFiles(ctx, db.ListAttachBatchFilesParams{BatchID: b.ID, TenantID: tenantID})
	if err != nil {
		return fmt.Errorf("list attach batch files: %w", err)
	}
	var pkg *packageZip
	if b.FlarePackageID != nil {
		z, ok, err := s.openPackage(ctx, b)
		if err != nil {
			return err
		}
		if !ok {
			return s.finish(ctx, b, errPackageGone)
		}
		defer z.Close()
		pkg = z
	}
	// The vendors hear once about the jobs this run made, even when a later
	// file or the run's end stops it: each file commits its own jobs, and a
	// retry skips them.
	var vendorJobs []int64
	var notified db.Project
	defer func() { s.files.NotifyVendorJobs(context.WithoutCancel(actx), notified, vendorJobs) }()
	for _, f := range files {
		if f.Status != StatusQueued && f.Status != StatusRunning {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		project, err := s.q.GetProject(ctx, db.GetProjectParams{ID: b.ProjectID, TenantID: tenantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return s.finish(ctx, b, errProjectGone)
		}
		if err != nil {
			return fmt.Errorf("get project: %w", err)
		}
		notified = project
		if err := s.addFile(actx, b, project, f, pkg, &vendorJobs); err != nil {
			return err
		}
	}
	return s.finish(ctx, b, "")
}

// actAs is ctx carrying the sender's claims, so the files are added in their
// name. ok is false when the sender was removed or disabled, or is no longer
// a manager. A platform operator signed in as the org has no membership row
// and keeps the role the batch recorded.
func (s *Service) actAs(ctx context.Context, b db.AttachBatch) (context.Context, bool, error) {
	role := b.Role
	m, err := s.q.GetMembership(ctx, db.GetMembershipParams{UserID: b.UserID, TenantID: b.TenantID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !b.Impersonated {
			return ctx, false, nil
		}
	case err != nil:
		return ctx, false, fmt.Errorf("get membership: %w", err)
	case m.DisabledAt.Valid || !auth.IsManagerRole(m.Role):
		return ctx, false, nil
	default:
		role = m.Role
	}
	u, err := s.q.GetUser(ctx, b.UserID)
	if err != nil {
		return ctx, false, fmt.Errorf("get user: %w", err)
	}
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: b.TenantID, UserID: b.UserID, Role: role})
	return auth.WithUserEmail(ctx, u.Email), true, nil
}

// addFile adds one file, read from its chat upload or from pkg, the zip of
// the batch's package. A problem with the file itself fails its row and the
// batch goes on; anything else is returned so the task is retried.
func (s *Service) addFile(ctx context.Context, b db.AttachBatch, project db.Project, f db.AttachBatchFile, pkg *packageZip, vendorJobs *[]int64) error {
	f, err := s.q.ClaimAttachBatchFile(ctx, db.ClaimAttachBatchFileParams{ID: f.ID, TenantID: b.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claim attach batch file: %w", err)
	}
	if err := s.q.TouchAttachBatch(ctx, db.TouchAttachBatchParams{ID: b.ID, TenantID: b.TenantID}); err != nil {
		return fmt.Errorf("touch attach batch: %w", err)
	}
	if f.Attempts > maxAttempts {
		return s.failFile(ctx, f, errTooManyTries)
	}
	var content []byte
	var ok bool
	gone := errUploadGone
	if f.PackageFileID != nil && pkg != nil {
		content, ok, err = s.readPackageFile(ctx, pkg, f)
		gone = errPackageGone
	} else if f.UploadID.Valid {
		content, ok, err = s.readUpload(ctx, b, f)
	}
	if err != nil {
		return err
	}
	if !ok {
		return s.failFile(ctx, f, gone)
	}
	layout, err := unmarshalAnswer[parser.XLSXLayout](f.XlsxLayout)
	if err != nil {
		return s.failFile(ctx, f, "The Excel layout of this file could not be read.")
	}
	xmlLimit, err := unmarshalAnswer[parser.XMLLimit](f.XmlLimit)
	if err != nil {
		return s.failFile(ctx, f, "The character limit of this file could not be read.")
	}
	res, err := s.files.Ingest(ctx, project, f.Filename, content, file.IngestOptions{
		Analyze: b.RunAnalysis, XLSXLayout: layout, XMLLimit: xmlLimit, FilterProfileID: f.FilterProfileID,
		AcceptTrackedChanges: b.AcceptTrackedChanges, VendorJobs: vendorJobs,
		InTx: func(ctx context.Context, q *db.Queries, added db.File) error {
			n, err := q.MarkAttachBatchFileAdded(ctx, db.MarkAttachBatchFileAddedParams{FileID: &added.ID, ID: f.ID, TenantID: f.TenantID})
			if err != nil {
				return fmt.Errorf("mark attach batch file added: %w", err)
			}
			if n != 1 {
				return errNotAdded
			}
			if f.PackageFileID == nil {
				return nil
			}
			n, err = q.SetFlarePackageFileAdded(ctx, db.SetFlarePackageFileAddedParams{FileID: &added.ID, ID: *f.PackageFileID, TenantID: f.TenantID})
			if err != nil {
				return fmt.Errorf("link flare package file: %w", err)
			}
			if n != 1 {
				return errNotAdded
			}
			return nil
		},
	})
	if errors.Is(err, errNotAdded) {
		return nil
	}
	if msg, ok := httputil.AsClientError(err); ok {
		return s.failFile(ctx, f, msg)
	}
	if msg, ok := httputil.AsConflictError(err); ok {
		return s.failFile(ctx, f, msg)
	}
	if msg, ok := planlimit.Message(err); ok {
		return s.failFile(ctx, f, msg)
	}
	if errors.Is(err, projectarchive.ErrArchived) {
		return s.failFile(ctx, f, projectarchive.Message)
	}
	if err != nil {
		return fmt.Errorf("add attached file: %w", err)
	}
	if len(res.Warnings) > 0 {
		if err := s.q.SetAttachBatchFileWarnings(ctx, db.SetAttachBatchFileWarningsParams{Warnings: res.Warnings, ID: f.ID, TenantID: f.TenantID}); err != nil {
			logging.Warn(ctx, err, "attach batch file warnings not saved", "attach-batch-warnings-not-saved", logging.FileID(res.File.ID))
		}
	}
	return nil
}

// readUpload reads the sender's upload whole. ok is false when the upload
// expired, was purged or passes the project upload limit; a storage error is
// returned so the run is retried.
func (s *Service) readUpload(ctx context.Context, b db.AttachBatch, f db.AttachBatchFile) ([]byte, bool, error) {
	row, err := s.q.GetChatUpload(ctx, db.GetChatUploadParams{ID: f.UploadID, TenantID: b.TenantID, UserID: b.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get upload: %w", err)
	}
	body, err := s.storage.Download(ctx, row.StorageKey)
	if errors.Is(err, file.ErrBlobNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("download upload: %w", err)
	}
	defer body.Close()
	content, err := io.ReadAll(io.LimitReader(body, file.MaxUploadSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("read upload: %w", err)
	}
	if len(content) > file.MaxUploadSize {
		return nil, false, nil
	}
	return content, true, nil
}

func (s *Service) failFile(ctx context.Context, f db.AttachBatchFile, msg string) error {
	if err := s.q.FailAttachBatchFile(ctx, db.FailAttachBatchFileParams{Error: msg, ID: f.ID, TenantID: f.TenantID}); err != nil {
		return fmt.Errorf("fail attach batch file: %w", err)
	}
	return nil
}

// finish closes the batch. A non-empty reason fails every file still open
// with it.
func (s *Service) finish(ctx context.Context, b db.AttachBatch, reason string) error {
	status := StatusDone
	if reason != "" {
		if err := s.q.FailOpenAttachBatchFiles(ctx, db.FailOpenAttachBatchFilesParams{Error: reason, BatchID: b.ID, TenantID: b.TenantID}); err != nil {
			return fmt.Errorf("fail open attach batch files: %w", err)
		}
		status = StatusFailed
	}
	if err := s.q.FinishAttachBatch(ctx, db.FinishAttachBatchParams{Status: status, Error: reason, ID: b.ID, TenantID: b.TenantID}); err != nil {
		return fmt.Errorf("finish attach batch: %w", err)
	}
	return nil
}
