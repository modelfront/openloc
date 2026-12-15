package translationmemory

import (
	"encoding/csv"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/tmx"
)

// importReportHeader is the CSV report's columns, in order.
var importReportHeader = []string{"Position in file", "Unit ID", "Reason", "File status", "Source", "Target"}

// importReasonLabels is how the report words each reason.
var importReasonLabels = map[string]string{
	SkipKeptExisting:    "Conflict: kept the existing entry",
	SkipHeldForReview:   "Conflict: held for review",
	SkipDuplicateInTM:   "Duplicate of a TM entry",
	SkipDuplicateInFile: "Duplicate within the file",
	SkipNotConfirmed:    "Not confirmed",
	SkipLocked:          "Locked",
	SkipNoTranslation:   "No translation",
	SkipNoSource:        "No source",
	SkipUnreadable:      "Unreadable row",
	SkipFailed:          "Failed",
}

// The <prop> types a TMX report gives each unit.
const (
	propSkipReason = "x-skip-reason"
	propFileStatus = "x-file-status"
	propPosition   = "x-position-in-file"
)

// tmxAnySourceLang is the TMX header's srclang for a file that names no one
// source language.
const tmxAnySourceLang = "*all*"

// importReportBatch is how many report rows one read carries. A variable so
// a test can lower it.
var importReportBatch int32 = 1000

// importReportFormat is the file format of an import's report.
type importReportFormat string

const (
	reportCSV importReportFormat = "csv"
	reportTMX importReportFormat = "tmx"
)

// parseImportReportFormat reads a report request's ?format=; none is CSV.
func parseImportReportFormat(s string) (importReportFormat, bool) {
	switch importReportFormat(s) {
	case "", reportCSV:
		return reportCSV, true
	case reportTMX:
		return reportTMX, true
	}
	return "", false
}

func (f importReportFormat) contentType() string {
	if f == reportTMX {
		return "application/xml; charset=utf-8"
	}
	return "text/csv; charset=utf-8"
}

// HandleDownloadImportReport handles GET
// /api/tms/{tmID}/imports/{importID}/report?format=csv|tmx: the units the
// import left out, in file order, as a download. CSV (the default) is a table
// to read; TMX holds the same units to correct and import again. For managers
// and above (the route's gate), on an import of a TM of their organization.
func (h *Handler) HandleDownloadImportReport(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	importID, err := httputil.ParseID(r, "importID")
	if err != nil {
		httputil.BadRequest(w, "invalid import ID")
		return
	}
	format, ok := parseImportReportFormat(r.URL.Query().Get("format"))
	if !ok {
		httputil.BadRequest(w, "format must be csv or tmx")
		return
	}
	imp, err := h.queries.GetTMImportOfTM(r.Context(), db.GetTMImportOfTMParams{
		ID: importID, TmID: tmID, TenantID: auth.TenantIDFromContext(r.Context()),
	})
	if httputil.DBError(w, err, "import") {
		return
	}

	// The first rows are read before anything is sent, so a report that
	// cannot be read is an error and never an empty download.
	first, err := h.importReportRows(r, imp, 0, 0)
	if err != nil {
		logging.Error(r.Context(), err, "TM import report could not be read", "tm-import-report-read-failed",
			logging.TMID(tmID), logging.TMImportID(importID))
		httputil.ServerError(w, "read", "import report")
		return
	}
	w.Header().Set("Content-Type", format.contentType())
	httputil.SetAttachmentFilename(w, importReportName(imp.FileName, format))
	write := h.writeImportReportCSV
	if format == reportTMX {
		write = h.writeImportReportTMX
	}
	if err := write(r, w, imp, first); err != nil {
		// The download has started: the status cannot change any more.
		logging.Error(r.Context(), err, "TM import report download failed", "tm-import-report-download-failed",
			logging.TMID(tmID), logging.TMImportID(importID))
	}
}

// importReportRows reads the import's report rows after the given row.
func (h *Handler) importReportRows(r *http.Request, imp db.TmImport, afterPos int32, afterID int64) ([]db.TmImportUnit, error) {
	return h.queries.ListTMImportUnitsBatch(r.Context(), db.ListTMImportUnitsBatchParams{
		TenantID: imp.TenantID, ImportID: imp.ID, AfterPosition: afterPos, AfterID: afterID, BatchLimit: importReportBatch,
	})
}

// eachReportBatch hands visit the import's report rows in file order, one
// read at a time. rows is the first read; the rest are read as visit goes.
func (h *Handler) eachReportBatch(r *http.Request, imp db.TmImport, rows []db.TmImportUnit, visit func([]db.TmImportUnit) error) error {
	for {
		if err := visit(rows); err != nil {
			return err
		}
		if len(rows) < int(importReportBatch) {
			return nil
		}
		last := rows[len(rows)-1]
		var err error
		if rows, err = h.importReportRows(r, imp, last.Position, last.ID); err != nil {
			return err
		}
	}
}

// importReportName names the report after the imported file.
func importReportName(fileName string, format importReportFormat) string {
	return strings.TrimSuffix(fileName, filepath.Ext(fileName)) + " - units not imported." + string(format)
}

// writeImportReportCSV streams the import's report rows as CSV, behind a
// UTF-8 BOM (Excel reads a CSV without one as Latin-1).
func (h *Handler) writeImportReportCSV(r *http.Request, w io.Writer, imp db.TmImport, rows []db.TmImportUnit) error {
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(importReportHeader); err != nil {
		return err
	}
	err := h.eachReportBatch(r, imp, rows, func(rows []db.TmImportUnit) error {
		for _, u := range rows {
			line := []string{
				strconv.Itoa(int(u.Position)), httputil.CSVText(u.UnitID), importReasonLabels[u.Reason],
				httputil.CSVText(u.FileStatus), httputil.CSVText(u.SourceText), httputil.CSVText(u.TargetText),
			}
			if err := cw.Write(line); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// writeImportReportTMX streams the import's report rows as a TMX file: one
// unit per row, in its own language pair and with its inline tags, and the
// reason it was left out as a <prop>. A unit without a translation keeps an
// empty target to fill in.
func (h *Handler) writeImportReportTMX(r *http.Request, w io.Writer, imp db.TmImport, rows []db.TmImportUnit) error {
	srcLang := tmxAnySourceLang
	if len(rows) > 0 && rows[0].SourceLanguage != "" {
		srcLang = rows[0].SourceLanguage
	}
	if err := tmx.WriteHeader(w, srcLang); err != nil {
		return err
	}
	err := h.eachReportBatch(r, imp, rows, func(rows []db.TmImportUnit) error {
		entries := make([]tmx.Entry, len(rows))
		for i, u := range rows {
			entries[i] = importReportEntry(u)
		}
		return tmx.WriteEntries(w, entries)
	})
	if err != nil {
		return err
	}
	return tmx.WriteFooter(w)
}

// importReportEntry is a report row as a TMX unit.
func importReportEntry(u db.TmImportUnit) tmx.Entry {
	e := tmx.Entry{
		SourceLang: u.SourceLanguage, TargetLang: u.TargetLanguage,
		SourceText: u.SourceText, TargetText: u.TargetText,
		SourceRichText: u.SourceRichText, TargetRichText: u.TargetRichText,
		TUId:  u.UnitID,
		Props: []tmx.Prop{{Type: propSkipReason, Value: importReasonLabels[u.Reason]}},
	}
	if u.FileStatus != "" {
		e.Props = append(e.Props, tmx.Prop{Type: propFileStatus, Value: u.FileStatus})
	}
	e.Props = append(e.Props, tmx.Prop{Type: propPosition, Value: strconv.Itoa(int(u.Position))})
	return e
}
