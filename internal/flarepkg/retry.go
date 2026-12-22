package flarepkg

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/attachbatch"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
)

var (
	errNotImported    = httputil.NewConflictError("Add the files of this MadCap Flare project first.")
	errStillAdding    = httputil.NewConflictError("The files of this MadCap Flare project are still being added. Try again when they are done.")
	errNothingToRetry = httputil.NewConflictError("No file of this MadCap Flare project is left to add.")
)

// Retry adds again, in the background and in the caller's name, the package
// files the last import or retry could not add. It runs once that batch has
// finished, and keeps the consent to tracked changes given at Import.
func (s *Service) Retry(ctx context.Context, project db.Project, packageID int64) (Package, error) {
	pkg, err := s.get(ctx, project, packageID)
	if err != nil {
		return Package{}, err
	}
	if !pkg.ImportedAt.Valid {
		return Package{}, errNotImported
	}
	if project.Status == db.ProjectStatusCompleted {
		return Package{}, file.ErrProjectCompleted
	}
	last, err := s.q.GetFlarePackageBatch(ctx, db.GetFlarePackageBatchParams{PackageID: &pkg.ID, TenantID: pkg.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Package{}, errNothingToRetry
	}
	if err != nil {
		return Package{}, fmt.Errorf("get flare package batch: %w", err)
	}
	if last.Status != attachbatch.StatusDone && last.Status != attachbatch.StatusFailed {
		return Package{}, errStillAdding
	}
	files, err := s.q.ListFlarePackageFilesToRetry(ctx, db.ListFlarePackageFilesToRetryParams{BatchID: last.ID, TenantID: pkg.TenantID})
	if err != nil {
		return Package{}, fmt.Errorf("list flare package files to retry: %w", err)
	}
	if len(files) == 0 {
		return Package{}, errNothingToRetry
	}
	err = s.startBatch(ctx, project, pkg, files, last.AcceptTrackedChanges, func(ctx context.Context, q *db.Queries) error {
		// The package's lock orders two retries: the second sees the first's
		// batch besides its own, so the files it read are no longer the ones
		// left to add.
		if _, err := q.LockFlarePackage(ctx, db.LockFlarePackageParams{ID: pkg.ID, TenantID: pkg.TenantID}); err != nil {
			return fmt.Errorf("lock flare package: %w", err)
		}
		newer, err := q.CountFlarePackageBatchesAfter(ctx, db.CountFlarePackageBatchesAfterParams{PackageID: &pkg.ID, TenantID: pkg.TenantID, AfterID: last.ID})
		if err != nil {
			return fmt.Errorf("count newer flare package batches: %w", err)
		}
		if newer > 1 {
			return errStillAdding
		}
		return nil
	})
	if err != nil {
		return Package{}, err
	}
	return s.Get(ctx, project, packageID)
}
