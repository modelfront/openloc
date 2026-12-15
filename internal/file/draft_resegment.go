package file

import (
	"context"
	"errors"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/wordcount"
)

// draftChange is a change to how a draft's file is read: an Excel column
// layout or an XML character limit.
type draftChange struct {
	// locked refuses the change once the file's segments sit under jobs.
	locked string
	// unreadable is what the user sees when the stored file no longer parses,
	// and action the slug its warning is logged under.
	unreadable, action string
	// store writes the change on the file row, in the transaction that
	// replaces the segments, and returns the row.
	store func(ctx context.Context, txq *db.Queries) (db.File, error)
}

// resegmentDraftFile parses a draft's stored file with opts and, in one
// transaction, stores the change and replaces the file's segments with that
// parse. The parse waits for room like an upload's; parser.ErrBusy comes back
// as it is, for the handler's 503. f must come from a tenant-scoped lookup.
func (h *Handler) resegmentDraftFile(ctx context.Context, f db.File, content []byte, opts parser.ParseOptions, tenantID int64, c draftChange) (db.File, error) {
	p, err := parser.GetParserWith(string(f.Format), opts)
	if err != nil {
		return db.File{}, err
	}
	segments, err := parser.ParseContext(ctx, p, content, tenantID)
	if err != nil {
		if errors.Is(err, parser.ErrBusy) {
			return db.File{}, fmt.Errorf("parse %s: %w", f.Format, err)
		}
		if msg, ok := parser.ImportMessage(err); ok {
			return db.File{}, httputil.NewClientError(msg)
		}
		logging.Warn(ctx, err, "draft file parse failed", c.action, logging.FileID(f.ID))
		return db.File{}, httputil.NewClientError(c.unreadable)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return db.File{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	txq := db.New(tx)
	// The handler's draft check ran before the lock; a publish may have
	// created the file's jobs since.
	if _, err := txq.LockFileTenant(ctx, db.LockFileTenantParams{ID: f.ID, TenantID: tenantID}); err != nil {
		return db.File{}, fmt.Errorf("lock file: %w", err)
	}
	editable, err := txq.FileLayoutEditable(ctx, db.FileLayoutEditableParams{ID: f.ID, TenantID: tenantID})
	if err != nil {
		return db.File{}, fmt.Errorf("check file: %w", err)
	}
	if !editable {
		return db.File{}, httputil.NewConflictError(c.locked)
	}
	updated, err := c.store(ctx, txq)
	if err != nil {
		return db.File{}, fmt.Errorf("store change: %w", err)
	}
	if _, err := h.replaceDraftSegments(ctx, tx, f.ID, segments, wordcount.FileOptions(f.CountNumbersAsWords)); err != nil {
		return db.File{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.File{}, fmt.Errorf("commit: %w", err)
	}
	updated.SegmentCount = int32(len(segments))
	return updated, nil
}
