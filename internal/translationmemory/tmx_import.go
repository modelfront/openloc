package translationmemory

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/sheetimport"
	"openloc/internal/tmx"
)

// tmxImportBatch is how many entries one multi-row INSERT carries:
// 500 rows * 12 columns stays well under PostgreSQL's 65535 parameters.
const tmxImportBatch = 500

// importBatchHook, when set (tests only), runs after each batch an import
// writes and records.
var importBatchHook func(importID int64)

// errFirstEntry stops the up-front check at the file's first entry.
var errFirstEntry = errors.New("tmx: first entry found")

// StartImport copies a TMX, XLIFF, Excel or CSV upload to a file in the
// spool directory, records the import and returns its tm_imports row at
// once; the entries are upserted batch by batch in the background (progress
// on ListTMImports). A TMX upload is only checked up to its first entry: a
// file that is not XML or holds no entry is a ValidationError here, and XML
// that breaks later fails the import row before anything is written. An
// XLIFF upload is read whole here to check it (see openXLIFFImport), and
// again by the import; opts pick which of its units go in and are ignored
// for TMX. An .xlsx or .csv upload needs opts.Sheet and is checked up to its
// first row to import (see openSheetImport). ErrImportSpoolFull means there
// is no room for the upload now. The caller has already verified the
// TM belongs to the tenant.
//
// size is the upload's length when it is known, else 0.
func (s *Service) StartImport(ctx context.Context, tenantID, tmID int64, fileName string, r io.Reader, size int64, opts ImportOptions) (db.TmImport, error) {
	upload, err := spoolUpload(ctx, tenantID, r, size)
	if err != nil {
		return db.TmImport{}, err
	}
	return s.startSpooledImport(ctx, tenantID, tmID, fileName, upload, opts)
}

// startSpooledImport is StartImport for an upload already in the spool. It
// removes the upload when it starts no import.
func (s *Service) startSpooledImport(ctx context.Context, tenantID, tmID int64, fileName string, upload *importSpool, opts ImportOptions) (db.TmImport, error) {
	path := upload.path
	handedOff := false
	defer func() {
		if !handedOff {
			upload.remove(ctx)
		}
	}()

	onConflict := cmp.Or(opts.OnConflict, ConflictNewest)
	author, err := s.userLabel(ctx, opts.UserID)
	if err != nil {
		return db.TmImport{}, err
	}
	var src importSource = tmxFile{path: path}
	_, isSheet := sheetimport.Format(fileName)
	switch {
	case opts.Sheet != nil:
		f, err := s.openSheetImport(ctx, path, fileName, *opts.Sheet, author)
		if err != nil {
			return db.TmImport{}, err
		}
		src = f
	case isSheet:
		return db.TmImport{}, invalid("An Excel or CSV file needs a column mapping that says which column is the source and which are targets.")
	case isXLIFFUpload(path, fileName):
		if err := checkXLIFFImport(ctx, tenantID, path, opts); err != nil {
			return db.TmImport{}, err
		}
		src = &xliffFile{path: path, tenantID: tenantID, opts: opts}
	default:
		if err := checkTMXHead(path); err != nil {
			return db.TmImport{}, err
		}
	}

	imp, err := s.queries.CreateTMImport(ctx, db.CreateTMImportParams{
		TmID: tmID, TenantID: tenantID, FileName: fileName, OnConflict: string(onConflict),
	})
	if err != nil {
		return db.TmImport{}, fmt.Errorf("create import record: %w", err)
	}
	// The import reads the spool file and removes it when it ends.
	handedOff = true
	go s.processImport(imp, src, upload, importer{userID: opts.UserID, label: author})
	return imp, nil
}

// importer is who runs an import: their user id (0 for none) and label.
type importer struct {
	userID int64
	label  string
}

// userLabel is the "Name <email>" label of the user who imports; "" for no
// user.
func (s *Service) userLabel(ctx context.Context, userID int64) (string, error) {
	if userID == 0 {
		return "", nil
	}
	user, err := s.queries.GetUser(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("load user: %w", err)
	}
	return auth.UserLabel(user.Name, user.Email), nil
}

// checkTMXHead reads the spooled file up to its first entry.
func checkTMXHead(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open spool file: %w", err)
	}
	defer f.Close()
	err = tmx.StreamEntries(f, 1, func([]tmx.Entry) error { return errFirstEntry })
	switch {
	case errors.Is(err, errFirstEntry):
		return nil
	case err != nil:
		return invalid("invalid TMX file — check that the file is well-formed XML")
	default:
		return invalid("TMX file contains no translation entries")
	}
}

// processImport waits for its slot (importSlots) and holds it until it ends.
// Then it counts the source's units (a TMX whose XML breaks fails here,
// before anything is written), records the units the source rules out,
// streams the others into the TM in batches (importWriter), and removes the
// spooled upload. by is who imports.
func (s *Service) processImport(imp db.TmImport, src importSource, upload *importSpool, by importer) {
	ctx := context.Background()
	defer upload.remove(ctx)
	importID, tmID := imp.ID, imp.TmID
	var total, imported int32
	var bd ImportBreakdown

	// Every tm-import event carries the TM and import ids; the counted ones
	// add count (the units in the file), imported and skipped.
	importAttrs := func(extra ...slog.Attr) []slog.Attr {
		return append([]slog.Attr{logging.TMID(tmID), logging.TMImportID(importID)}, extra...)
	}
	countAttrs := func(extra ...slog.Attr) []slog.Attr {
		return importAttrs(append([]slog.Attr{
			logging.Count(int(total)),
			logging.Label("imported", strconv.Itoa(int(imported))),
			logging.Label("skipped", strconv.Itoa(int(bd.Skipped()))),
		}, extra...)...)
	}
	// write records the counts. A failed per-batch write is a warning (the
	// next one repeats it); a failed first or final write leaves the row
	// wrong for good.
	write := func(status string) error {
		return s.queries.UpdateTMImportProgress(ctx, db.UpdateTMImportProgressParams{
			ID: importID, Status: status, TotalUnits: total, Imported: imported, Skipped: bd.Skipped(), Breakdown: bd.Raw(),
		})
	}
	fail := func(cause error, msg string) {
		logging.Error(ctx, cause, "TM import failed", "tm-import-failed", countAttrs()...)
		if err := write("failed"); err != nil {
			logging.Error(ctx, err, "TM import could not be marked failed", "tm-import-mark-failed-failed", importAttrs()...)
		}
		if err := s.queries.UpdateTMImportError(ctx, db.UpdateTMImportErrorParams{ID: importID, ErrorMessage: &msg}); err != nil {
			logging.Error(ctx, err, "TM import could not be marked failed", "tm-import-mark-failed-failed", importAttrs()...)
		}
	}

	release, err := s.waitForImportSlot(ctx, imp, upload.path, importAttrs())
	if errors.Is(err, errImportNotWaiting) {
		logging.Info(ctx, "TM import not started: its TM or its row is gone", "tm-import-not-waiting", importAttrs()...)
		s.failNotStarted(ctx, imp, importAttrs())
		return
	}
	if err != nil {
		fail(err, importsBusyMessage)
		return
	}
	defer release()
	startTime := time.Now()

	n, err := src.count(ctx)
	total = int32(n)
	if werr := write("processing"); werr != nil {
		logging.Error(ctx, werr, "TM import status update failed", "tm-import-status-failed", importAttrs()...)
	}
	if isTMXSyntaxError(err) {
		// Checked before any insert, so a fixed re-upload does not find its
		// own entries from before the break in the TM.
		fail(err, fmt.Sprintf("The TMX file is not well-formed XML after entry %d. Nothing was imported; fix the file and upload it again.", n))
		return
	}
	if err != nil {
		fail(err, "The uploaded file could not be read. Upload it again.")
		return
	}
	watermark, err := s.queries.MaxTMEntryID(ctx)
	if err != nil {
		fail(err, "The import could not start. Upload the file again.")
		return
	}
	if err := s.queries.DeleteOldTMImportUnits(ctx, tmID); err != nil {
		logging.Warn(ctx, err, "old TM import reports not removed", "tm-import-report-trim-failed", importAttrs()...)
	}
	if err := s.queries.DeleteOldResolvedTMImportConflicts(ctx, tmID); err != nil {
		logging.Warn(ctx, err, "old decided TM import conflicts not removed", "tm-import-conflict-trim-failed", importAttrs()...)
	}
	declared := s.declaredPairs(ctx, imp, importAttrs())
	report := importReport{s: s, importID: importID, attrs: importAttrs}
	leave := func(units []skippedUnit) {
		for _, u := range units {
			bd.leave(u)
		}
		report.keep(ctx, units)
		bd.ReportTruncated = report.partial
	}
	leave(src.left())

	writer := importWriter{
		s: s, tenantID: imp.TenantID, tmID: tmID, watermark: watermark, attrs: importAttrs,
		importID: importID, onConflict: OnConflict(imp.OnConflict), userID: by.userID, editor: by.label,
	}
	batchNum, read := 0, 0
	streamErr := src.units(ctx, tmxImportBatch, func(batch []importUnit) error {
		batchNum++
		read += len(batch)
		res := writer.write(ctx, batch, batchNum)
		imported += int32(len(res.added) + len(res.overwritten))
		bd.Overwritten += int32(len(res.overwritten))
		bd.KeptBoth += res.keptBoth
		for _, u := range slices.Concat(res.added, res.overwritten) {
			if !declared.has(u.SourceLang, u.TargetLang) {
				bd.otherPair(u.SourceLang, u.TargetLang)
			}
		}
		leave(res.left)
		if err := write("processing"); err != nil {
			logging.Warn(ctx, err, "TM import progress update failed", "tm-import-progress-failed", importAttrs()...)
		}
		if importBatchHook != nil {
			importBatchHook(importID)
		}
		return nil
	}, importAttrs())
	if errors.Is(streamErr, errSourceUnreadable) {
		fail(streamErr, "The uploaded file could not be read. Upload it again.")
		return
	}
	if streamErr != nil {
		fail(streamErr, fmt.Sprintf("The import stopped after entry %d because the file could not be read further. The %d entries before that point were imported.", read, imported))
		return
	}

	if imported+bd.Skipped() != total {
		logging.Error(ctx, nil, "TM import counts do not add up; entries may be lost", "tm-import-count-mismatch", countAttrs()...)
	}
	logging.Info(ctx, "TM import completed", "tm-import-completed", countAttrs(logging.Duration(time.Since(startTime)))...)
	if err := write("completed"); err != nil {
		logging.Error(ctx, err, "TM import could not be marked completed", "tm-import-mark-completed-failed", importAttrs()...)
	}
}

// declaredPairs is the language pairs the import's TM declares. A TM that
// cannot be read declares every pair, so the import warns about none.
func (s *Service) declaredPairs(ctx context.Context, imp db.TmImport, attrs []slog.Attr) declaredPairs {
	tm, err := s.queries.GetTMCollection(ctx, db.GetTMCollectionParams{ID: imp.TmID, TenantID: imp.TenantID})
	if err != nil {
		logging.Warn(ctx, err, "TM languages not read; the import checks no language pair", "tm-import-languages-failed", attrs...)
		return declaredPairs{}
	}
	return newDeclaredPairs(tm.SourceLanguage, tm.TargetLanguages)
}

// countTMXEntries counts the units of a TMX file, the ones without a
// translation included, in one streaming pass. Broken XML returns the units
// before the break with the error.
func countTMXEntries(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	err = tmx.StreamUnits(f, tmxImportBatch, func(batch []tmx.Entry) error {
		n += len(batch)
		return nil
	})
	return n, err
}

// isTMXSyntaxError reports whether err is broken XML in the file, which the
// import itself reports when it reaches the break.
func isTMXSyntaxError(err error) bool {
	var syn *xml.SyntaxError
	return errors.As(err, &syn)
}

// importSpoolDir is where uploads wait for their import.
func importSpoolDir() string { return filepath.Join(os.TempDir(), "openloc-tmx-import") }

// sweepImportSpool removes spool files no import has touched for
// importStaleAfter: left behind by a process that died mid-import. It sweeps
// this process's disk only; every process that takes uploads sweeps its own
// on the next upload and on the scheduled sweep.
func sweepImportSpool(ctx context.Context) {
	dir := importSpoolDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logging.Warn(ctx, err, "TMX spool directory not readable", "tm-import-spool-sweep-failed")
		}
		return
	}
	cutoff := time.Now().Add(-importStaleAfter)
	removed := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			logging.Warn(ctx, err, "stale TMX spool file not removed", "tm-import-spool-sweep-failed")
			continue
		}
		removed++
	}
	if removed > 0 {
		logging.Warn(ctx, nil, "stale TMX spool files removed", "tm-import-spool-swept", logging.Count(removed))
	}
}
