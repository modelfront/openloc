// Package attachbatch adds a batch of files to one project in the background:
// assistant uploads, or the files of a MadCap Flare package (flarepkg). The
// caller records the batch and returns at once; a long-queue task then adds
// the files one at a time, in order, in the name of the user who sent them,
// as the project page does with several files. Each file row is marked added
// in the transaction that creates the file, so a retried run never adds a
// file twice.
package attachbatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/logging"
	"openloc/internal/parser"
)

// File row states. A batch is queued, running, done or failed.
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusAdded   = "added"
	StatusFailed  = "failed"
	StatusDone    = "done"
)

// ErrNotFound is a batch that does not exist in the caller's tenant.
var ErrNotFound = errors.New("attach batch not found")

// Service records batches and runs them.
type Service struct {
	pool    *pgxpool.Pool
	q       *db.Queries
	files   *file.Handler
	storage file.BlobStore
	queue   TaskEnqueuer // nil: Create runs the batch before it returns
}

// New returns a Service. files adds the documents, storage reads the
// uploads, queue runs batches in the background.
func New(pool *pgxpool.Pool, files *file.Handler, storage file.BlobStore, queue TaskEnqueuer) *Service {
	return &Service{pool: pool, q: db.New(pool), files: files, storage: storage, queue: queue}
}

// NewFile is one file of a batch: a chat upload (UploadID), or a file of the
// batch's Flare package (PackageFileID). A non-empty Error records the file
// as failed from the start (an upload the sender cannot see).
type NewFile struct {
	UploadID      pgtype.UUID
	PackageFileID *int64
	Filename      string
	SizeBytes     int64
	XLSXLayout    *parser.XLSXLayout
	// XMLLimit says where a generic XML file stores its character limit.
	XMLLimit *parser.XMLLimit
	// FilterProfileID is the file configuration the file is read with; nil
	// is the project's for its format.
	FilterProfileID *int64
	Error           string
}

// NewBatch is what Create records. Project must come from a tenant-scoped
// lookup; Role is the sender's role now, and Impersonated says the sender is
// a platform operator signed in as the org (no membership of their own).
type NewBatch struct {
	TenantID     int64
	ProjectID    int64
	UserID       int64
	Role         string
	Impersonated bool
	Analyze      bool
	Files        []NewFile
	// FlarePackageID is the package whose files the batch adds; nil for chat
	// uploads.
	FlarePackageID *int64
	// AcceptTrackedChanges reads every MadCap Flare file with tracked changes
	// as accepted; without it such a file fails.
	AcceptTrackedChanges bool
	// InTx runs in the transaction that records the batch, so the caller's
	// own change commits with it; an error rolls the batch back.
	InTx func(ctx context.Context, q *db.Queries) error
}

// Batch is a batch with its files in request order.
type Batch struct {
	db.AttachBatch
	Files []db.AttachBatchFile
}

// Create records the batch, keeps its uploads from expiring while it waits,
// and queues its run. Without a queue the batch runs before Create returns.
// A failed enqueue leaves the batch queued for the sweep.
func (s *Service) Create(ctx context.Context, in NewBatch) (Batch, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Batch{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	txq := db.New(tx)
	b, err := txq.CreateAttachBatch(ctx, db.CreateAttachBatchParams{
		TenantID: in.TenantID, ProjectID: in.ProjectID, UserID: in.UserID, Role: in.Role,
		Impersonated: in.Impersonated, RunAnalysis: in.Analyze,
		FlarePackageID: in.FlarePackageID, AcceptTrackedChanges: in.AcceptTrackedChanges,
	})
	if err != nil {
		return Batch{}, fmt.Errorf("create attach batch: %w", err)
	}
	hold := make([]pgtype.UUID, 0, len(in.Files))
	for i, f := range in.Files {
		layout, err := marshalAnswer(f.XLSXLayout)
		if err != nil {
			return Batch{}, err
		}
		xmlLimit, err := marshalAnswer(f.XMLLimit)
		if err != nil {
			return Batch{}, err
		}
		status := StatusQueued
		if f.Error != "" {
			status = StatusFailed
		} else if f.UploadID.Valid {
			hold = append(hold, f.UploadID)
		}
		if _, err := txq.CreateAttachBatchFile(ctx, db.CreateAttachBatchFileParams{
			BatchID: b.ID, TenantID: in.TenantID, Position: int32(i), UploadID: f.UploadID, PackageFileID: f.PackageFileID,
			Filename: f.Filename, SizeBytes: f.SizeBytes, XlsxLayout: layout, XmlLimit: xmlLimit, FilterProfileID: f.FilterProfileID, Status: status, Error: f.Error,
		}); err != nil {
			return Batch{}, fmt.Errorf("create attach batch file: %w", err)
		}
	}
	if len(hold) > 0 {
		if err := txq.HoldChatUploads(ctx, db.HoldChatUploadsParams{Ids: hold, TenantID: in.TenantID, UserID: in.UserID}); err != nil {
			return Batch{}, fmt.Errorf("hold uploads: %w", err)
		}
	}
	if in.InTx != nil {
		if err := in.InTx(ctx, txq); err != nil {
			return Batch{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Batch{}, fmt.Errorf("commit: %w", err)
	}

	if s.queue == nil {
		if err := s.Run(ctx, in.TenantID, b.ID); err != nil {
			return Batch{}, err
		}
	} else if err := Enqueue(s.queue, in.TenantID, b.ID); err != nil {
		logging.Error(ctx, err, "attach batch not queued; the sweep queues it", "attach-batch-enqueue-failed",
			logging.ProjectID(in.ProjectID))
	}
	return s.Get(ctx, in.TenantID, b.ID)
}

// Get returns the batch of tenantID with its files, or ErrNotFound.
func (s *Service) Get(ctx context.Context, tenantID, id int64) (Batch, error) {
	b, err := s.q.GetAttachBatch(ctx, db.GetAttachBatchParams{ID: id, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Batch{}, ErrNotFound
	}
	if err != nil {
		return Batch{}, fmt.Errorf("get attach batch: %w", err)
	}
	files, err := s.q.ListAttachBatchFiles(ctx, db.ListAttachBatchFilesParams{BatchID: id, TenantID: tenantID})
	if err != nil {
		return Batch{}, fmt.Errorf("list attach batch files: %w", err)
	}
	return Batch{AttachBatch: b, Files: files}, nil
}

// marshalAnswer encodes a file's upload answer (an Excel layout, an XML
// character limit) for its batch row; nil without one.
func marshalAnswer[T any](answer *T) ([]byte, error) {
	if answer == nil {
		return nil, nil
	}
	b, err := json.Marshal(answer)
	if err != nil {
		return nil, fmt.Errorf("encode upload answer: %w", err)
	}
	return b, nil
}

// unmarshalAnswer decodes what marshalAnswer stored; nil without one.
func unmarshalAnswer[T any](raw []byte) (*T, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var answer T
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("decode upload answer: %w", err)
	}
	return &answer, nil
}
