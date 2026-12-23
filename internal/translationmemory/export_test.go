package translationmemory

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"openloc/internal/limiter"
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

// HoldImportSlots takes every import slot and makes an import wait at most
// wait for one, until release, which may be called more than once.
func HoldImportSlots(wait time.Duration) (release func()) { return importSlots.HoldForTesting(wait) }

// SetImportRefreshEvery sets how often a waiting import refreshes its row and
// its spool file, and returns a func that restores it.
func SetImportRefreshEvery(d time.Duration) func() {
	old := importRefreshEvery
	importRefreshEvery = d
	return func() { importRefreshEvery = old }
}

// SetImportSpoolRoom sets how many bytes the import spool takes and one
// tenant's share of them, with a short wait for room, lets one file take all of
// it, and returns a func that restores them.
func SetImportSpoolRoom(size, share int64) func() {
	oldRoom, oldMost := importSpoolRoom, maxFileRoom
	importSpoolRoom, maxFileRoom = limiter.New(size, share, 200*time.Millisecond, ErrImportSpoolFull), size
	return func() { importSpoolRoom, maxFileRoom = oldRoom, oldMost }
}

// SetXLIFFCheckWait sets how long a request waits to read an XLIFF file, and
// returns a func that restores it.
func SetXLIFFCheckWait(d time.Duration) func() {
	old := xliffCheckSlots.SetWait(d)
	return func() { xliffCheckSlots.SetWait(old) }
}

// HoldXLIFFCheck takes the tenant's place to read an XLIFF file in a request.
func HoldXLIFFCheck(tenantID int64) (release func(), err error) {
	return xliffCheckSlots.Acquire(context.Background(), tenantID, 1)
}

// SetUnsizedUploadRoom sets the step in which an upload of unknown length takes
// room and the most it takes, and returns a func that restores them.
func SetUnsizedUploadRoom(step, most int64) func() {
	oldStep, oldMost := importRoomStep, maxUnsizedUpload
	importRoomStep, maxUnsizedUpload = step, most
	return func() { importRoomStep, maxUnsizedUpload = oldStep, oldMost }
}

// MaxUnfinishedImports is how many unfinished imports a tenant may have.
const MaxUnfinishedImports = maxUnfinishedImports

// ReadImportFields reads an import form with no file and returns the fields it
// keeps.
func ReadImportFields(r *http.Request) (url.Values, error) {
	form, err := readImportForm(r, 1)
	return form.fields, err
}

// ErrBadImportForm is a request body that is not an import form.
var ErrBadImportForm = errBadImportForm

// SetMaxFileRoom sets the most room one file takes. SetImportSpoolRoom's
// restore undoes it.
func SetMaxFileRoom(n int64) { maxFileRoom = n }

// SetUploadPace sets the time an upload has for every step of bytes, and
// returns a func that restores it.
func SetUploadPace(step int64, d time.Duration) func() {
	oldBytes, oldTime := uploadStepBytes, uploadStepTime
	uploadStepBytes, uploadStepTime = step, d
	return func() { uploadStepBytes, uploadStepTime = oldBytes, oldTime }
}
