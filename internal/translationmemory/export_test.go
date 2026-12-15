package translationmemory

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"openloc/internal/tmx"
)

// SetSearchTimeouts lets the external tests force the entry-search time limits.
func SetSearchTimeouts(s *Service, count, page time.Duration) {
	s.countTimeout = count
	s.searchTimeout = page
}

// SetImportBatchHook runs f after each batch an import writes, and returns a
// func that removes it.
func SetImportBatchHook(f func(importID int64)) func() {
	importBatchHook = f
	return func() { importBatchHook = nil }
}

// ImportSpoolDir is where TMX uploads wait for their import.
func ImportSpoolDir() string { return importSpoolDir() }

// SetMaxReportUnits lowers the cap on the units an import keeps for its
// report, and returns a func that restores it.
func SetMaxReportUnits(n int) func() {
	old := maxReportUnits
	maxReportUnits = n
	return func() { maxReportUnits = old }
}

// SetImportReportBatch sets how many report rows one read carries, and
// returns a func that restores it.
func SetImportReportBatch(n int32) func() {
	old := importReportBatch
	importReportBatch = n
	return func() { importReportBatch = old }
}

// SetMaxSameTextRows lowers the cap on the rows one duplicate check reads
// back, and returns a func that restores it.
func SetMaxSameTextRows(n int32) func() {
	old := maxSameTextRows
	maxSameTextRows = n
	return func() { maxSameTextRows = old }
}

// WriteImportUnits runs units through the checks and writes of an import
// that began when watermark was the newest entry id, with ConflictBoth. It
// returns the number of units added and, by unit id, the reason each other
// was left out. The units go in the order of their ids.
func WriteImportUnits(ctx context.Context, s *Service, tenantID, tmID, watermark int64, entries map[string]tmx.Entry) (added int, left map[string]string, err error) {
	w := importWriter{s: s, tenantID: tenantID, tmID: tmID, watermark: watermark, onConflict: ConflictBoth,
		attrs: func(a ...slog.Attr) []slog.Attr { return a }}
	var units []importUnit
	for _, id := range slices.Sorted(maps.Keys(entries)) {
		units = append(units, importUnit{Entry: entries[id], id: id, pos: int32(len(units) + 1)})
	}
	res, err := w.writeUnits(ctx, units)
	left = make(map[string]string, len(res.left))
	for _, u := range res.left {
		left[u.id] = u.reason
	}
	return len(res.added), left, err
}

// SetMaxSameSourceRows lowers how many entries one conflict check reads per
// source, and returns a func that restores it.
func SetMaxSameSourceRows(n int32) func() {
	old := maxSameSourceRows
	maxSameSourceRows = n
	return func() { maxSameSourceRows = old }
}

// SetMaxXLIFFImportSize lowers the XLIFF upload cap, and returns a func that
// restores it.
func SetMaxXLIFFImportSize(n int64) func() {
	old := maxXLIFFImportSize
	maxXLIFFImportSize = n
	return func() { maxXLIFFImportSize = old }
}

// SetResolveChunk sets how many conflicts one transaction decides, and how
// many transactions one call with all runs, and returns a func that
// restores both.
func SetResolveChunk(n int32, rounds int) func() {
	oldChunk, oldRounds := resolveChunk, resolveRounds
	resolveChunk, resolveRounds = n, rounds
	return func() { resolveChunk, resolveRounds = oldChunk, oldRounds }
}
