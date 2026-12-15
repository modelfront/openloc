package translationmemory

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// maxLoggedFailures is how many refused entries one import logs one by one.
const maxLoggedFailures = 10

// importWriter writes the batches of one import into its TM.
type importWriter struct {
	s        *Service
	tenantID int64
	tmID     int64
	// watermark is the newest entry id of any TM when the import started: an
	// identical entry above it was written during the import, which for a
	// unit of this file means an earlier unit of the file. A writer that adds
	// the same pair to the TM while the import runs reads the same way.
	watermark int64
	// attrs name the import in its log events.
	attrs        func(...slog.Attr) []slog.Attr
	failedLogged int
	// cutReported: the import has reported that a duplicate check was cut
	// short; conflictCutReported, that a conflict check was.
	cutReported, conflictCutReported bool
	// importID is the import, for the units it holds for review.
	importID int64
	// onConflict is what the import does with a conflict.
	onConflict OnConflict
	// userID is who imports (0 for nobody), for the history of an entry the
	// import overwrites; editor is their label, the person of a unit that
	// names nobody (unitUsers).
	userID int64
	editor string
}

// batchResult is what became of one batch: the units added to the TM as new
// entries (keptBoth of them beside an entry with their source), the units
// that overwrote an entry, and the units left out, each with its reason.
type batchResult struct {
	added       []importUnit
	overwritten []importUnit
	keptBoth    int32
	left        []skippedUnit
}

func (r *batchResult) merge(o batchResult) {
	r.added = append(r.added, o.added...)
	r.overwritten = append(r.overwritten, o.overwritten...)
	r.keptBoth += o.keptBoth
	r.left = append(r.left, o.left...)
}

// write adds a batch to the TM. A unit its source rules out, one without a
// translation (no target text and no target tag), one identical to an
// earlier unit of the batch, or one identical to a confirmed entry of the TM
// is left out. A unit whose source a confirmed entry holds with another
// target goes by the import's OnConflict. The rest goes in with one
// multi-row INSERT, or one unit at a time when the batch is refused, so one
// unit the database cannot store does not cost the others. Each check and
// its writes share a transaction that holds the TM's import lock.
func (w *importWriter) write(ctx context.Context, batch []importUnit, batchNum int) batchResult {
	var res batchResult
	seen := make(map[unitKey]bool, len(batch))
	fresh := make([]importUnit, 0, len(batch))
	for _, u := range batch {
		if u.skip != "" {
			res.left = append(res.left, u.skipped(u.skip))
			continue
		}
		if u.TargetText == "" && u.TargetRichText == "" {
			res.left = append(res.left, u.skipped(SkipNoTranslation))
			continue
		}
		k := u.key()
		if seen[k] {
			res.left = append(res.left, u.skipped(SkipDuplicateInFile))
			continue
		}
		seen[k] = true
		fresh = append(fresh, u)
	}
	if len(fresh) == 0 {
		return res
	}

	written, err := w.writeUnits(ctx, fresh)
	if err == nil {
		res.merge(written)
		return res
	}
	logging.Warn(ctx, err, "TM import batch failed; falling back to single inserts", "tm-import-batch-failed",
		w.attrs(logging.Label("batch", strconv.Itoa(batchNum)))...)
	for _, u := range fresh {
		written, err := w.writeUnits(ctx, []importUnit{u})
		if err != nil {
			res.left = append(res.left, u.skipped(SkipFailed))
			w.logFailure(ctx, err, u)
			continue
		}
		res.merge(written)
	}
	return res
}

// writeUnits checks units against the TM and writes them, in one
// transaction: an error means nothing was written. Units that share a source
// are checked and written one round after another (conflictRounds).
func (w *importWriter) writeUnits(ctx context.Context, units []importUnit) (batchResult, error) {
	var res batchResult
	err := w.s.inImportTx(ctx, w.tmID, func(tx pgx.Tx, q *db.Queries) error {
		res = batchResult{}
		for _, round := range conflictRounds(units) {
			if err := w.writeRound(ctx, tx, q, round, &res); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return batchResult{}, err
	}
	return res, nil
}

// writeRound writes units with distinct sources: exact duplicates are left
// out, a conflict goes by the import's OnConflict, the rest is inserted.
func (w *importWriter) writeRound(ctx context.Context, tx pgx.Tx, q *db.Queries, units []importUnit, res *batchResult) error {
	fresh, err := w.dropDuplicates(ctx, q, units, res)
	if err != nil || len(fresh) == 0 {
		return err
	}
	entries, cut, err := newestEntries(ctx, q, w.tenantID, w.tmID, fresh)
	if err != nil {
		return err
	}
	if cut && !w.conflictCutReported {
		w.conflictCutReported = true
		w.reportCut(ctx, conflictCheckCut)
	}
	now := time.Now()
	var add []importUnit
	var ows []overwrite
	var held []heldUnit
	for _, u := range fresh {
		e, ok := entries[u.sourceKey()]
		switch {
		case !ok:
			add = append(add, u)
		case e.same(u):
			// The duplicate check read only part of the entries.
			res.left = append(res.left, w.duplicate(u, e.id))
		case w.onConflict == ConflictBoth:
			add = append(add, u)
			res.keptBoth++
		case w.onConflict == ConflictReview:
			held = append(held, heldUnit{entryID: e.id, unit: u})
			res.left = append(res.left, u.skipped(SkipHeldForReview))
		case w.onConflict == ConflictNewest && newerThan(u, e, now):
			ows = append(ows, overwrite{entryID: e.id, unit: u})
		default:
			res.left = append(res.left, u.skipped(SkipKeptExisting))
		}
	}
	gone, err := overwriteEntries(ctx, q, w.tenantID, w.tmID, w.userID, w.editor, changeReasonImport, ows)
	if err != nil {
		return err
	}
	goneEntries := make(map[int64]bool, len(gone))
	for _, g := range gone {
		goneEntries[g.entryID] = true
		// A unit whose entry went meanwhile is a new entry.
		add = append(add, g.unit)
	}
	for _, o := range ows {
		if !goneEntries[o.entryID] {
			res.overwritten = append(res.overwritten, o.unit)
		}
	}
	if err := holdUnits(ctx, q, w.tenantID, w.tmID, w.importID, held); err != nil {
		return err
	}
	if len(add) > 0 {
		if err := insertUnits(ctx, tx, w.tmID, add, w.editor); err != nil {
			return fmt.Errorf("insert TM entries: %w", err)
		}
	}
	res.added = append(res.added, add...)
	return nil
}

// dropDuplicates leaves out the units identical to a confirmed entry of the
// TM, and returns the others.
func (w *importWriter) dropDuplicates(ctx context.Context, q *db.Queries, units []importUnit, res *batchResult) ([]importUnit, error) {
	identical, cut, err := identicalEntries(ctx, q, w.tenantID, w.tmID, units)
	if err != nil {
		return nil, err
	}
	if cut && !w.cutReported {
		w.cutReported = true
		w.reportCut(ctx, duplicateCheckCut)
	}
	fresh := make([]importUnit, 0, len(units))
	for _, u := range units {
		if entryID, ok := identical(u); ok {
			res.left = append(res.left, w.duplicate(u, entryID))
			continue
		}
		fresh = append(fresh, u)
	}
	return fresh, nil
}

// identicalEntries reads the confirmed entries of the TM identical to units:
// identical(u) is the oldest entry identical to u, whatever form it stores
// the tags in. cut reports a read cut at maxSameTextRows.
func identicalEntries(ctx context.Context, q *db.Queries, tenantID, tmID int64, units []importUnit) (identical func(importUnit) (int64, bool), cut bool, err error) {
	params, texts := sameTextParams(tenantID, tmID, units)
	rows, err := q.FindSameTextTMEntries(ctx, params)
	if err != nil {
		return nil, false, fmt.Errorf("find identical TM entries: %w", err)
	}
	type repeat struct {
		text int32
		tags tagKey
	}
	oldest := make(map[repeat]int64, len(rows))
	for _, r := range rows {
		k := repeat{r.Ord, tagsOf(r.SourceRichText, r.TargetRichText)}
		if id, ok := oldest[k]; !ok || r.EntryID < id {
			oldest[k] = r.EntryID
		}
	}
	return func(u importUnit) (int64, bool) {
		k := u.key()
		id, ok := oldest[repeat{texts[k.text], k.tags}]
		return id, ok
	}, len(rows) >= int(maxSameTextRows), nil
}

// duplicate is u left out as identical to entry entryID: of an earlier unit
// of the file when the entry is newer than the import's start.
func (w *importWriter) duplicate(u importUnit, entryID int64) skippedUnit {
	if entryID > w.watermark {
		return u.skipped(SkipDuplicateInFile)
	}
	return u.skipped(SkipDuplicateInTM)
}

// checkCut names a check that read only part of the TM's entries: the log
// line, the error-tracking notice and class, and the stable event of each.
type checkCut struct{ log, notice, class, event string }

var (
	duplicateCheckCut = checkCut{
		"TM import duplicate check cut short: the TM holds too many tag variants of the batch's texts",
		"TM import duplicate check cut short", errtrack.ClassTMDuplicateCheckCut, "tm-import-duplicate-check-cut",
	}
	conflictCheckCut = checkCut{
		"TM import conflict check cut short: the TM holds too many entries with one of the batch's sources",
		"TM import conflict check cut short", errtrack.ClassTMConflictCheckCut, "tm-import-conflict-check-cut",
	}
)

// reportCut says that a check read only part of the TM's entries, in the log
// and to error tracking: the import goes on, so this is the only sign.
func (w *importWriter) reportCut(ctx context.Context, c checkCut) {
	logging.Warn(ctx, nil, c.log, c.event, w.attrs()...)
	errtrack.Capture(ctx, nil, errtrack.CaptureOptions{
		Class: c.class, Message: c.notice,
		Subsystem: "translationmemory", Event: c.event,
		Extra: map[string]any{"tm_id": w.tmID},
	})
}

func (w *importWriter) logFailure(ctx context.Context, err error, u importUnit) {
	if w.failedLogged >= maxLoggedFailures {
		return
	}
	w.failedLogged++
	logging.Warn(ctx, err, "TM import entry skipped", "tm-import-entry-skipped",
		w.attrs(logging.Label("entry_index", strconv.Itoa(int(u.pos))))...)
}

// maxSameTextRows caps the rows one duplicate check reads back, so a TM with
// a great many tag variants of one text cannot fill the server's memory. A
// variable so a test can lower it.
var maxSameTextRows int32 = 10_000

// sameTextParams asks for the TM's entries with the texts of units, each
// text once however many units share it. texts gives a text's place in the
// query's arrays, from 1.
func sameTextParams(tenantID, tmID int64, units []importUnit) (p db.FindSameTextTMEntriesParams, texts map[textKey]int32) {
	p = db.FindSameTextTMEntriesParams{TenantID: tenantID, TmID: tmID, MaxRows: maxSameTextRows}
	texts = make(map[textKey]int32, len(units))
	rich := make(map[string]bool, 2*len(units))
	for _, u := range units {
		for _, r := range []string{u.SourceRichText, u.TargetRichText} {
			if !rich[r] {
				rich[r] = true
				p.RichTexts = append(p.RichTexts, r)
			}
		}
		t := u.key().text
		if _, ok := texts[t]; ok {
			continue
		}
		p.SourceLanguages = append(p.SourceLanguages, t.sourceLang)
		p.TargetLanguages = append(p.TargetLanguages, t.targetLang)
		p.SourceTexts = append(p.SourceTexts, t.source)
		p.TargetTexts = append(p.TargetTexts, t.target)
		texts[t] = int32(len(p.SourceTexts))
	}
	return p, texts
}

// insertUnits inserts units as TM entries in one multi-row INSERT, stamped
// by unitUsers and unitDates; importer is the label of the user who imports.
// They take the column's origin, 'import'.
func insertUnits(ctx context.Context, tx pgx.Tx, tmID int64, units []importUnit, importer string) error {
	// Columns: tm_id, source_language, target_language, source_text, target_text,
	//          created_by, updated_by, tu_id, created_at, updated_at,
	//          source_rich_text, target_rich_text
	// (source_hash + target_hash are computed inline via md5() — no extra args.)
	const paramsPerRow = 12
	var b strings.Builder
	b.WriteString("INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text, source_hash, target_hash, created_by, updated_by, tu_id, created_at, updated_at, source_rich_text, target_rich_text) VALUES ")

	now := time.Now()
	args := make([]any, 0, len(units)*paramsPerRow)
	for i, e := range units {
		if i > 0 {
			b.WriteString(", ")
		}
		base := i * paramsPerRow
		// Positional placeholders: scalars, then md5() of the text positions
		// already used (4=source_text, 5=target_text), then the rich-text
		// positions (11=source_rich, 12=target_rich) wrapped in NULLIF for
		// "" → NULL conversion (matches the InsertTM single-row query).
		fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, md5($%d), md5($%d), $%d, $%d, $%d, $%d, $%d, NULLIF($%d, ''), NULLIF($%d, ''))",
			base+1, base+2, base+3, base+4, base+5, base+4, base+5, base+6, base+7, base+8, base+9, base+10, base+11, base+12)
		creator, updater := unitUsers(e, importer)
		createdAt, updatedAt := unitDates(e, now)
		args = append(args,
			tmID, e.SourceLang, e.TargetLang, e.SourceText, e.TargetText,
			creator, updater, e.TUId, createdAt, updatedAt,
			e.SourceRichText, e.TargetRichText,
		)
	}
	_, err := tx.Exec(ctx, b.String(), args...)
	return err
}

// maxReportUnits caps the units one import keeps for its report. A variable
// so a test can lower it.
var maxReportUnits = 100_000

// reportChunk is how many report rows one INSERT carries.
const reportChunk = 1000

// importReport keeps the units an import left out, for the download.
type importReport struct {
	s        *Service
	importID int64
	attrs    func(...slog.Attr) []slog.Attr
	kept     int
	// partial: some units did not fit under the cap or could not be stored.
	partial bool
}

// keep stores units for the report, up to the cap.
func (r *importReport) keep(ctx context.Context, units []skippedUnit) {
	for chunk := range slices.Chunk(units, reportChunk) {
		if room := maxReportUnits - r.kept; len(chunk) > room {
			chunk, r.partial = chunk[:room], true
		}
		if len(chunk) == 0 {
			return
		}
		p := db.InsertTMImportUnitsParams{ImportID: r.importID}
		for _, u := range chunk {
			p.Positions = append(p.Positions, u.pos)
			p.UnitIds = append(p.UnitIds, u.id)
			p.Reasons = append(p.Reasons, u.reason)
			p.FileStatuses = append(p.FileStatuses, u.status)
			p.SourceLanguages = append(p.SourceLanguages, u.sourceLang)
			p.TargetLanguages = append(p.TargetLanguages, u.targetLang)
			p.SourceTexts = append(p.SourceTexts, u.source)
			p.TargetTexts = append(p.TargetTexts, u.target)
			p.SourceRichTexts = append(p.SourceRichTexts, u.sourceRich)
			p.TargetRichTexts = append(p.TargetRichTexts, u.targetRich)
		}
		if err := r.s.queries.InsertTMImportUnits(ctx, p); err != nil {
			r.partial = true
			logging.Warn(ctx, err, "TM import report rows not stored", "tm-import-report-failed", r.attrs()...)
			continue
		}
		r.kept += len(chunk)
	}
}
