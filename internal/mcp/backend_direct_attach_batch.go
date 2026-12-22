package mcp

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/attachbatch"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// maxAttachTotalBytes caps the uploads one batch carries in all; the
// assistant panel takes the same total per message.
var maxAttachTotalBytes int64 = 500 << 20

const attachBatchHint = "The files are added in the background, one at a time. Tell the user, and check " +
	"progress with openloc_get_attach_batch when they ask; do not call it in a loop."

func (b *directBackend) attachBatches() (*attachbatch.Service, error) {
	if b.ops.AttachBatches == nil {
		return nil, invalidf("file handling is not available on this server")
	}
	return b.ops.AttachBatches, nil
}

// AttachUploadedFiles records the uploads as one batch and queues it: the
// files are added in the background, one at a time, as the project page adds
// several files. An upload the caller cannot see gets a failed row; only when
// no upload can be added is the call an error.
func (b *directBackend) AttachUploadedFiles(ctx context.Context, in AttachUploadedFilesIn) (AttachBatchOut, error) {
	if len(in.Files) == 0 || len(in.Files) > MaxAttachFiles {
		return AttachBatchOut{}, invalidf("files takes 1 to %d attached files", MaxAttachFiles)
	}
	seen := make(map[string]bool, len(in.Files))
	for _, f := range in.Files {
		if seen[f.UploadID] {
			return AttachBatchOut{}, invalidf("upload_id %s is listed twice", f.UploadID)
		}
		seen[f.UploadID] = true
	}
	svc, err := b.attachBatches()
	if err != nil {
		return AttachBatchOut{}, err
	}
	files, err := b.batchFiles(ctx, in.Files)
	if err != nil {
		return AttachBatchOut{}, err
	}
	p, err := b.project(ctx, in.ProjectID)
	if err != nil {
		return AttachBatchOut{}, err
	}
	tenantID, userID := scope(ctx)
	claims, _ := auth.ClaimsFromContext(ctx)
	batch, err := svc.Create(ctx, attachbatch.NewBatch{
		TenantID: tenantID, ProjectID: p.ID, UserID: userID, Role: auth.RoleFromContext(ctx),
		Impersonated: claims != nil && claims.Impersonated && !claims.AsUser(), Analyze: in.Analyze, Files: files,
	})
	if err != nil {
		return AttachBatchOut{}, err
	}
	return batchOut(batch, p), nil
}

// batchFiles looks up every upload of the caller, refuses a batch past
// maxAttachTotalBytes, and gives an upload the caller cannot see a failed row
// with the opaque not-found text.
func (b *directBackend) batchFiles(ctx context.Context, in []AttachUpload) ([]attachbatch.NewFile, error) {
	out := make([]attachbatch.NewFile, 0, len(in))
	var total int64
	var reasons []string
	for _, f := range in {
		row, err := b.getUpload(ctx, f.UploadID)
		if errors.Is(err, errNotFound) {
			// A made-up id still needs a row of its own; the name keeps what
			// the caller sent.
			id, perr := uuid.Parse(f.UploadID)
			if perr != nil {
				id = uuid.New()
			}
			out = append(out, attachbatch.NewFile{UploadID: pgtype.UUID{Bytes: id, Valid: true}, Filename: f.UploadID, Error: notFoundText})
			reasons = append(reasons, f.UploadID+": "+notFoundText)
			continue
		}
		if err != nil {
			return nil, err
		}
		total += row.SizeBytes
		out = append(out, attachbatch.NewFile{UploadID: row.ID, Filename: row.Filename, SizeBytes: row.SizeBytes, XLSXLayout: f.XLSXLayout, XMLLimit: f.XMLLimit, FilterProfileID: f.FilterProfileID})
	}
	if total > maxAttachTotalBytes {
		return nil, invalidf("the files are larger than %d MB together; add them in smaller batches", maxAttachTotalBytes>>20)
	}
	if len(reasons) == len(in) {
		return nil, invalidf("no file was added:\n%s", strings.Join(reasons, "\n"))
	}
	return out, nil
}

// GetAttachBatch reports a batch of the caller's tenant on a project the
// caller can still open.
func (b *directBackend) GetAttachBatch(ctx context.Context, in GetAttachBatchIn) (AttachBatchOut, error) {
	svc, err := b.attachBatches()
	if err != nil {
		return AttachBatchOut{}, err
	}
	tenantID, _ := scope(ctx)
	batch, err := svc.Get(ctx, tenantID, in.BatchID)
	if errors.Is(err, attachbatch.ErrNotFound) {
		return AttachBatchOut{}, errNotFound
	}
	if err != nil {
		return AttachBatchOut{}, err
	}
	p, err := b.project(ctx, batch.ProjectID)
	if err != nil {
		return AttachBatchOut{}, err
	}
	return batchOut(batch, p), nil
}

func batchOut(batch attachbatch.Batch, p db.Project) AttachBatchOut {
	out := AttachBatchOut{
		BatchID: batch.ID, ProjectID: batch.ProjectID, Status: batch.Status,
		Draft: p.Status == db.ProjectStatusDraft, Total: len(batch.Files),
		Files: make([]AttachBatchFileOut, 0, len(batch.Files)),
	}
	for _, f := range batch.Files {
		switch f.Status {
		case attachbatch.StatusAdded:
			out.Added++
		case attachbatch.StatusFailed:
			out.Failed++
		default:
			out.Pending++
		}
		uploadID := ""
		if f.UploadID.Valid {
			uploadID = uuid.UUID(f.UploadID.Bytes).String()
		}
		out.Files = append(out.Files, AttachBatchFileOut{
			UploadID: uploadID, Filename: f.Filename, Status: f.Status, FileID: f.FileID,
			Warnings: f.Warnings, Error: f.Error,
		})
	}
	if out.Pending > 0 {
		out.Hint = attachBatchHint
	}
	return out
}
