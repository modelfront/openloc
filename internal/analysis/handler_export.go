package analysis

import (
	"bytes"
	"net/http"
	"time"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleExport implements GET /api/analyses/{analysisID}/export?format=csv|xlsx.
// Same audience as viewing the analysis (managers, and a customer on their
// own portal request; see load). The file is built in memory first, so a
// failure is a clean 500 rather than half a download.
func (h *Handler) HandleExport(w http.ResponseWriter, r *http.Request) {
	format, ok := ParseExportFormat(r)
	if !ok {
		httputil.BadRequest(w, "format must be csv or xlsx")
		return
	}
	a, breakdowns, ok := h.load(w, r)
	if !ok {
		return
	}
	ServeExport(w, r, a, breakdowns, format)
}

// ParseExportFormat reads the ?format= of an export request.
func ParseExportFormat(r *http.Request) (ExportFormat, bool) {
	return parseExportFormat(r.URL.Query().Get("format"))
}

// ServeExport writes a completed analysis with the given breakdown rows as a
// file. The client's export and the vendor's, which has only the vendor's
// rows, share it.
func ServeExport(w http.ResponseWriter, r *http.Request, a db.Analysis, breakdowns []db.JobAnalysis, format ExportFormat) {
	if a.Status != db.AnalysisStatusCompleted {
		httputil.Error(w, http.StatusConflict, "the analysis is not finished, so there is nothing to export yet")
		return
	}

	now := time.Now()
	table, err := exportTableOf(a, breakdowns)
	var buf bytes.Buffer
	if err == nil {
		if format == exportXLSX {
			err = writeXLSX(&buf, a, table, now)
		} else {
			err = writeCSV(&buf, table)
		}
	}
	if err != nil {
		logging.Error(r.Context(), err, "building analysis export failed", "analysis.export_failed", logging.AnalysisID(a.ID))
		httputil.ServerError(w, "export", "analysis")
		return
	}

	w.Header().Set("Content-Type", format.contentType())
	httputil.SetAttachmentFilename(w, exportFilename(a.Name, format, now))
	if _, err := buf.WriteTo(w); err != nil {
		logging.Warn(r.Context(), err, "writing analysis export failed", "analysis.export_write_failed", logging.AnalysisID(a.ID))
	}
}

// exportTableOf is the export table of analysis a, with the weights it ran
// with when it has them.
func exportTableOf(a db.Analysis, breakdowns []db.JobAnalysis) (exportTable, error) {
	if a.AnalysisBands == nil {
		return exportRows(breakdowns, nil)
	}
	setup, err := analysisbands.Parse(a.AnalysisBands)
	if err != nil {
		return exportTable{}, err
	}
	return exportRows(breakdowns, &setup)
}
