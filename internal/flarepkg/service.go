// Package flarepkg takes a MadCap Flare project as one zip: the upload reads
// the zip and lists the files to translate, Import adds them to the project in
// the background (an attach batch), and the download gives the whole project
// back per target language with the translated files in place.
package flarepkg

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/attachbatch"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/logging"
	"openloc/internal/planlimit"
)

// Errors the user sees.
var (
	// ErrNotFound is a package that is not in the project.
	ErrNotFound   = fmt.Errorf("flare package not found: %w", pgx.ErrNoRows)
	errHasPackage = httputil.NewConflictError("This project already has a MadCap Flare project. Create a new project for a newer version of it.")
	errImported   = httputil.NewConflictError("This MadCap Flare project is already imported.")
	errNotZip     = httputil.NewClientError("This file is not a zip. Upload the project as a .zip, or export it from Flare (Project > Export Project).")
	errExtension  = httputil.NewClientError("Upload a MadCap Flare project as a .zip or .flprjzip file.")
	// ErrTrackedChanges refuses the import of a package with tracked changes
	// without the consent to read them as accepted.
	ErrTrackedChanges = httputil.NewClientError("Some files of this MadCap Flare project have tracked changes. Import it with tracked_changes=accept to read every change as accepted, or accept or reject the changes in Flare and upload the project again.")
)

// Service stores, imports and exports Flare packages.
type Service struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	storage  file.BlobStore
	batches  *attachbatch.Service
	exporter Exporter
	limits   planlimit.Checker // refuses a zip the plan's storage has no room for; nil limits nothing
}

// Exporter writes one file translated into one language.
type Exporter interface {
	ExportFile(ctx context.Context, tenantID, fileID int64, targetLang string) ([]byte, string, error)
}

// New returns a Service.
func New(pool *pgxpool.Pool, storage file.BlobStore, batches *attachbatch.Service, exporter Exporter) *Service {
	return &Service{pool: pool, q: db.New(pool), storage: storage, batches: batches, exporter: exporter}
}

// SetPlanLimits makes an upload ask c whether the plan's storage has room
// for the zip.
func (s *Service) SetPlanLimits(c planlimit.Checker) { s.limits = c }

// languageError refuses a Flare project written in another language than the
// project's source.
func languageError(flare, source string) error {
	if flare == "" || langcode.SameBase(flare, source) {
		return nil
	}
	return httputil.NewClientError(fmt.Sprintf("This MadCap Flare project is written in %s, and this project's source language is %s. Change the project's source language, or upload the project to another one.",
		langcode.Label(langcode.Normalize(flare)), langcode.Label(source)))
}

// Upload reads the zip in spool (size bytes, named name), stores it and
// records the package with its files to translate, waiting for Import. A
// package of the project still waiting for Import is replaced. project must
// come from a tenant-scoped lookup.
func (s *Service) Upload(ctx context.Context, project db.Project, userID int64, name string, spool *os.File, size int64) (Package, error) {
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".zip") && !strings.HasSuffix(lower, ".flprjzip") {
		return Package{}, errExtension
	}
	if project.Status == db.ProjectStatusCompleted {
		return Package{}, file.ErrProjectCompleted
	}
	current, err := s.q.GetProjectFlarePackage(ctx, db.GetProjectFlarePackageParams{ProjectID: project.ID, TenantID: project.TenantID})
	if err == nil && current.ImportedAt.Valid {
		return Package{}, errHasPackage
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Package{}, fmt.Errorf("get flare package: %w", err)
	}
	var waiting int64
	if err == nil {
		waiting = current.SizeBytes
	}
	zr, err := zip.NewReader(spool, size)
	if err != nil {
		return Package{}, errNotZip
	}
	sc, err := scan(zr)
	if err != nil {
		return Package{}, err
	}
	if err := languageError(sc.language, project.SourceLanguage); err != nil {
		return Package{}, err
	}
	// The zip stays stored, so it needs room like a file; a waiting zip it
	// replaces frees its own.
	if err := planlimit.NewFile(ctx, s.limits, project.TenantID, size-waiting); err != nil {
		return Package{}, err
	}
	if _, err := spool.Seek(0, 0); err != nil {
		return Package{}, fmt.Errorf("rewind flare package: %w", err)
	}
	key, err := s.storage.Upload(ctx, project.ID, name, spool)
	if err != nil {
		return Package{}, fmt.Errorf("store flare package: %w", err)
	}
	pkg, err := s.record(ctx, project, userID, name, key, size, sc)
	if err != nil {
		if derr := s.storage.DeleteKeys(context.WithoutCancel(ctx), []string{key}); derr != nil {
			logging.Warn(ctx, derr, "stored flare package not removed after a failed upload", "flare-package-orphaned", logging.ProjectID(project.ID))
		}
		if httputil.IsUniqueViolation(err) {
			return Package{}, errHasPackage
		}
		return Package{}, err
	}
	return s.describe(ctx, pkg)
}

// record writes the package and its files in one transaction.
func (s *Service) record(ctx context.Context, project db.Project, userID int64, name, key string, size int64, sc scanned) (db.FlarePackage, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.FlarePackage{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	txq := db.New(tx)
	if err := txq.DiscardWaitingFlarePackages(ctx, db.DiscardWaitingFlarePackagesParams{ProjectID: project.ID, TenantID: project.TenantID}); err != nil {
		return db.FlarePackage{}, fmt.Errorf("discard waiting flare packages: %w", err)
	}
	pkg, err := txq.CreateFlarePackage(ctx, db.CreateFlarePackageParams{
		TenantID: project.TenantID, ProjectID: project.ID, CreatedBy: &userID, Name: name,
		StoragePath: key, SizeBytes: size, ProjectFile: sc.projectFile, Language: sc.language,
	})
	if err != nil {
		return db.FlarePackage{}, fmt.Errorf("create flare package: %w", err)
	}
	rows := make([]db.CreateFlarePackageFilesParams, len(sc.files))
	for i, f := range sc.files {
		rows[i] = db.CreateFlarePackageFilesParams{
			PackageID: pkg.ID, TenantID: project.TenantID, Path: f.entry, Name: f.name,
			SizeBytes: f.size, TrackedChanges: f.trackedChanges,
		}
	}
	if _, err := txq.CreateFlarePackageFiles(ctx, rows); err != nil {
		return db.FlarePackage{}, fmt.Errorf("create flare package files: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return db.FlarePackage{}, fmt.Errorf("commit: %w", err)
	}
	return pkg, nil
}

// Import adds the package's files to the project in the background, in the
// caller's name. Files with tracked changes need acceptTrackedChanges. A
// package is imported once.
func (s *Service) Import(ctx context.Context, project db.Project, packageID int64, acceptTrackedChanges bool) (Package, error) {
	pkg, err := s.get(ctx, project, packageID)
	if err != nil {
		return Package{}, err
	}
	if pkg.ImportedAt.Valid {
		return Package{}, errImported
	}
	if project.Status == db.ProjectStatusCompleted {
		return Package{}, file.ErrProjectCompleted
	}
	if err := languageError(pkg.Language, project.SourceLanguage); err != nil {
		return Package{}, err
	}
	files, err := s.q.ListFlarePackageFiles(ctx, db.ListFlarePackageFilesParams{PackageID: pkg.ID, TenantID: pkg.TenantID})
	if err != nil {
		return Package{}, fmt.Errorf("list flare package files: %w", err)
	}
	for _, f := range files {
		if f.TrackedChanges && !acceptTrackedChanges {
			return Package{}, ErrTrackedChanges
		}
	}
	err = s.startBatch(ctx, project, pkg, files, acceptTrackedChanges, func(ctx context.Context, q *db.Queries) error {
		n, err := q.StartFlarePackageImport(ctx, db.StartFlarePackageImportParams{ID: pkg.ID, TenantID: pkg.TenantID})
		if err != nil {
			return fmt.Errorf("start flare package import: %w", err)
		}
		if n != 1 {
			return errImported
		}
		return nil
	})
	if errors.Is(err, errImported) {
		// The sweep may have removed the package since it was read.
		if _, gerr := s.get(ctx, project, packageID); errors.Is(gerr, ErrNotFound) {
			return Package{}, ErrNotFound
		}
	}
	if err != nil {
		return Package{}, err
	}
	return s.Get(ctx, project, packageID)
}

// startBatch adds files of the package to the project in the background, in
// the caller's name, as one attach batch; inTx runs in the transaction that
// creates it.
func (s *Service) startBatch(ctx context.Context, project db.Project, pkg db.FlarePackage, files []db.FlarePackageFile, acceptTrackedChanges bool, inTx func(context.Context, *db.Queries) error) error {
	batchFiles := make([]attachbatch.NewFile, len(files))
	for i, f := range files {
		batchFiles[i] = attachbatch.NewFile{PackageFileID: &files[i].ID, Filename: f.Name, SizeBytes: f.SizeBytes}
	}
	claims, _ := auth.ClaimsFromContext(ctx)
	_, err := s.batches.Create(ctx, attachbatch.NewBatch{
		TenantID: project.TenantID, ProjectID: project.ID, UserID: auth.UserIDFromContext(ctx), Role: auth.RoleFromContext(ctx),
		Impersonated: claims != nil && claims.Impersonated && !claims.AsUser(),
		Files:        batchFiles, FlarePackageID: &pkg.ID, AcceptTrackedChanges: acceptTrackedChanges,
		InTx: inTx,
	})
	return err
}

// Get returns the package of the project, or ErrNotFound.
func (s *Service) Get(ctx context.Context, project db.Project, packageID int64) (Package, error) {
	pkg, err := s.get(ctx, project, packageID)
	if err != nil {
		return Package{}, err
	}
	return s.describe(ctx, pkg)
}

// Current returns the project's package; ok is false when it has none.
func (s *Service) Current(ctx context.Context, project db.Project) (Package, bool, error) {
	pkg, err := s.q.GetProjectFlarePackage(ctx, db.GetProjectFlarePackageParams{ProjectID: project.ID, TenantID: project.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Package{}, false, nil
	}
	if err != nil {
		return Package{}, false, fmt.Errorf("get flare package: %w", err)
	}
	out, err := s.describe(ctx, pkg)
	return out, err == nil, err
}

func (s *Service) get(ctx context.Context, project db.Project, packageID int64) (db.FlarePackage, error) {
	pkg, err := s.q.GetFlarePackage(ctx, db.GetFlarePackageParams{ID: packageID, ProjectID: project.ID, TenantID: project.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.FlarePackage{}, ErrNotFound
	}
	if err != nil {
		return db.FlarePackage{}, fmt.Errorf("get flare package: %w", err)
	}
	return pkg, nil
}

// describe reads the package's file counts and the progress of its import.
func (s *Service) describe(ctx context.Context, pkg db.FlarePackage) (Package, error) {
	counts, err := s.q.CountFlarePackageFiles(ctx, db.CountFlarePackageFilesParams{PackageID: pkg.ID, TenantID: pkg.TenantID})
	if err != nil {
		return Package{}, fmt.Errorf("count flare package files: %w", err)
	}
	out := Package{
		ID: pkg.ID, Name: pkg.Name, SizeBytes: pkg.SizeBytes, Language: pkg.Language,
		CreatedAt: pkg.CreatedAt.Time, FileCount: int(counts.Files),
		TrackedChanges: []string{}, TrackedChangesCount: int(counts.Tracked),
	}
	if pkg.ImportedAt.Valid {
		out.ImportedAt = &pkg.ImportedAt.Time
	}
	if counts.Tracked > 0 {
		names, err := s.q.ListFlarePackageTrackedChanges(ctx, db.ListFlarePackageTrackedChangesParams{PackageID: pkg.ID, TenantID: pkg.TenantID})
		if err != nil {
			return Package{}, fmt.Errorf("list flare package tracked changes: %w", err)
		}
		out.TrackedChanges = names
	}
	b, err := s.q.GetFlarePackageBatch(ctx, db.GetFlarePackageBatchParams{PackageID: &pkg.ID, TenantID: pkg.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return Package{}, fmt.Errorf("get flare package batch: %w", err)
	}
	progress := &ImportProgress{Status: b.Status, Added: int(b.Added), Failed: int(b.Failed), Total: int(b.Total), Failures: []ImportFailure{}}
	if b.Failed > 0 {
		failures, err := s.q.ListFlarePackageFailures(ctx, db.ListFlarePackageFailuresParams{BatchID: b.ID, TenantID: pkg.TenantID})
		if err != nil {
			return Package{}, fmt.Errorf("list flare package failures: %w", err)
		}
		for _, f := range failures {
			progress.Failures = append(progress.Failures, ImportFailure{Name: f.Name, Error: f.Error})
		}
	}
	out.Import = progress
	return out, nil
}
