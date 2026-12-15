package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/limiter"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/projectevents"
	"openloc/internal/reviewdoc"
)

// Batch download for the project Files tab.
//
// The single-item cases are deliberately NOT routed here: one job's deliverable
// goes through GET /api/jobs/{jobID}/export and one file's original through
// GET /api/files/{fileID}/download, both of which sit on linguist-reachable
// route groups. This endpoint lives under the manager-gated /api/projects group
// and exists to turn a multi-select into ONE download instead of N browser
// downloads (which Chrome/Safari prompt on or block). It still handles a
// one-item request correctly — a direct API caller shouldn't get a pointless
// single-entry ZIP — the UI just never needs that path.

// maxDownloadItems caps the ids one batch may name.
const maxDownloadItems = 100

// maxDownloadBytes caps the uncompressed size of one batch. The archive is
// spooled to a temporary file, so this bounds disk, not memory.
var maxDownloadBytes int64 = 1 << 30

var errDownloadBusy = &downloadError{http.StatusServiceUnavailable,
	"Too many downloads are being prepared right now. Try again in a moment."}

// downloadSlots holds one slot per archive being built or sent. Each spools
// up to maxDownloadBytes to the pod's temporary disk (6 GiB in the kube
// template), so three at once use at most half of it and leave the rest for
// upload spools and logs. One tenant holds at most two, so another tenant's
// download always has a slot to wait for. A request waits 5 s for a slot
// before errDownloadBusy.
var downloadSlots = limiter.New(3, 2, 5*time.Second, errDownloadBusy)

// minSendRate is the slowest client a finished archive is sent to: 256 KiB/s
// (about 2 Mbit/s). The send gets sendGrace plus the archive's size at that
// rate, so a 1 GiB archive has about 69 minutes; a reader that stalls or
// drips slower loses the connection and frees its slot.
const (
	minSendRate = 256 << 10
	sendGrace   = time.Minute
)

// sendDeadlineFor is how long sending size bytes may take; a test shortens it.
var sendDeadlineFor = sendDeadline

func sendDeadline(size int64) time.Duration {
	return sendGrace + time.Duration(size/minSendRate)*time.Second
}

type downloadRequest struct {
	// Format: "source" (deliverable in the uploaded format), "xliff"
	// (bilingual hand-off), "sdlxliff" (the SDLXLIFF for Trados),
	// "review_docx" / "review_xlsx" (the Word or Excel review file) or
	// "original" (the untouched upload).
	Format string `json:"format"`
	// JobIDs drives every format but original (a deliverable is per file+target language).
	JobIDs []int64 `json:"job_ids"`
	// FileIDs drives original (the upload has no target language).
	FileIDs []int64 `json:"file_ids"`
}

// downloadItem is one checked artifact, built only when build is called.
type downloadItem struct {
	build func(ctx context.Context) (name string, data []byte, err error)
	// events are emitted only once the whole batch succeeded: one per job, so
	// a multilingual workbook records each language it carries.
	events []projectevents.Event
}

var errDownloadTooLarge = &downloadError{http.StatusRequestEntityTooLarge,
	"These files are too large for one download. Select fewer files."}

// HandleProjectDownload returns the requested artifacts: the file itself for
// one item, a ZIP for several.
//
// Every id is checked against the tenant and the project before any bytes are
// read. Then each artifact is built and compressed in turn into a temporary
// file, so the server holds one artifact at a time. The response starts only
// once the whole archive is built: a failure on any item is a clean JSON
// error, never a cut-off ZIP under a 200.
func (h *Handler) HandleProjectDownload(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}

	var req downloadRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}

	tenantID := auth.TenantIDFromContext(r.Context())
	project, err := h.queries.GetProject(r.Context(), db.GetProjectParams{
		ID: projectID, TenantID: tenantID,
	})
	if httputil.DBError(w, err, "project") {
		return
	}

	items, err := h.planDownload(r, project, req)
	if err != nil {
		writeDownloadError(w, err)
		return
	}
	h.serveDownload(w, r, project.ID, items, req.Format, fmt.Sprintf("%s_%s.zip", project.Name, req.Format))
}

// serveDownload sends the one artifact of items as it is, or all of them as
// one ZIP named zipName, and records each once it is sent.
func (h *Handler) serveDownload(w http.ResponseWriter, r *http.Request, projectID int64, items []downloadItem, format, zipName string) {
	if len(items) == 1 {
		name, data, err := items[0].build(r.Context())
		if err == nil && int64(len(data)) > maxDownloadBytes {
			err = errDownloadTooLarge
		}
		if err != nil {
			writeDownloadError(w, err)
			return
		}
		h.emitDownloadEvents(r.Context(), items)
		w.Header().Set("Content-Type", downloadContentType(format))
		httputil.SetAttachmentFilename(w, name)
		w.Write(data)
		return
	}

	release, err := downloadSlots.Acquire(r.Context(), auth.TenantIDFromContext(r.Context()), 1)
	if err != nil {
		writeDownloadError(w, err)
		return
	}
	defer release()

	spool, size, err := spoolArchive(r.Context(), items, maxDownloadBytes)
	if err != nil {
		var de *downloadError
		if !errors.As(err, &de) {
			logging.Error(r.Context(), err, "download archive build failed", "download-zip-failed", logging.ProjectID(projectID))
		}
		writeDownloadError(w, err)
		return
	}
	defer spool.Close()

	h.emitDownloadEvents(r.Context(), items)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	httputil.SetAttachmentFilename(w, zipName)
	// A writer that cannot take a deadline (a test recorder) sends without one.
	// net/http clears the deadline once the response ends, so on a kept-alive
	// connection it does not reach the next response.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(sendDeadlineFor(size))); err != nil && !errors.Is(err, http.ErrNotSupported) {
		logging.Warn(r.Context(), err, "download send deadline not set", "download-deadline-failed", logging.ProjectID(projectID))
	}
	if _, err := io.Copy(w, spool); err != nil {
		logging.Warn(r.Context(), err, "download archive send failed", "download-send-failed", logging.ProjectID(projectID))
	}
}

// spoolArchive builds the archive into a temporary file and returns it rewound,
// with its size. The file is unlinked as soon as it is created, so its content
// lives only as long as the open handle: a process killed mid-download leaves
// nothing on disk. Reading an unlinked file through its handle works on Linux
// and macOS, where the server runs; on Windows the unlink fails and so does
// the download.
func spoolArchive(ctx context.Context, items []downloadItem, maxBytes int64) (*os.File, int64, error) {
	spool, err := os.CreateTemp("", "openloc-download-*.zip")
	if err != nil {
		return nil, 0, fmt.Errorf("create spool: %w", err)
	}
	if err := os.Remove(spool.Name()); err != nil {
		spool.Close()
		os.Remove(spool.Name())
		return nil, 0, fmt.Errorf("unlink spool: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			spool.Close()
		}
	}()
	if err := writeArchive(ctx, spool, items, maxBytes); err != nil {
		return nil, 0, err
	}
	size, err := spool.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, fmt.Errorf("measure spool: %w", err)
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, 0, fmt.Errorf("rewind spool: %w", err)
	}
	ok = true
	return spool, size, nil
}

// writeArchive builds and compresses one item at a time into out, so at most
// one artifact is in memory. It stops with errDownloadTooLarge once the
// uncompressed total passes maxBytes.
func writeArchive(ctx context.Context, out io.Writer, items []downloadItem, maxBytes int64) error {
	zw := NewZipWriterTo(out)
	var total int64
	for _, it := range items {
		name, data, err := it.build(ctx)
		if err != nil {
			return err
		}
		if total += int64(len(data)); total > maxBytes {
			return errDownloadTooLarge
		}
		if err := zw.Add(name, data); err != nil {
			return err
		}
	}
	return zw.Close()
}

// emitDownloadEvents records each delivered artifact. Emitting per item
// (rather than one batch event) keeps the History tab rendering unchanged for
// job.exported.
func (h *Handler) emitDownloadEvents(ctx context.Context, items []downloadItem) {
	actorID, actorName := projectevents.ActorFromContext(ctx)
	for _, it := range items {
		for _, ev := range it.events {
			ev.ActorID, ev.ActorName = actorID, actorName
			projectevents.Emit(ctx, h.queries, ev)
		}
	}
}

// downloadError carries the HTTP status a build failure should map to, so
// planDownload can report "you asked for someone else's job" (404)
// separately from "the export blew up" (500).
type downloadError struct {
	status  int
	message string
}

func (e *downloadError) Error() string { return e.message }

func writeDownloadError(w http.ResponseWriter, err error) {
	var de *downloadError
	if errors.As(err, &de) {
		httputil.Error(w, de.status, de.message)
		return
	}
	httputil.ServerError(w, "build", "download")
}

// uniqueIDs drops repeated ids, keeping the first occurrence of each.
func uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// planDownload checks the request and every id in it, and returns the items
// to build. It reads no file contents.
func (h *Handler) planDownload(r *http.Request, project db.Project, req downloadRequest) ([]downloadItem, error) {
	ids := req.JobIDs
	switch req.Format {
	case "source", "xliff", "sdlxliff", string(reviewdoc.FormatDOCX), string(reviewdoc.FormatXLSX):
		if len(ids) == 0 {
			return nil, &downloadError{http.StatusBadRequest, "job_ids is required for format " + req.Format}
		}
	case "original":
		ids = req.FileIDs
		if len(ids) == 0 {
			return nil, &downloadError{http.StatusBadRequest, "file_ids is required for format original"}
		}
	default:
		return nil, &downloadError{http.StatusBadRequest, fmt.Sprintf("unsupported format %q (expected: %s, original)", req.Format, ExportFormatsList)}
	}
	if len(ids) > maxDownloadItems {
		return nil, &downloadError{http.StatusBadRequest, fmt.Sprintf("too many items: %d (max %d)", len(ids), maxDownloadItems)}
	}
	ids = uniqueIDs(ids)

	if req.Format == "original" {
		return h.planOriginals(r, project, ids)
	}
	return h.planExports(r, project, req.Format, ids)
}

func (h *Handler) planOriginals(r *http.Request, project db.Project, fileIDs []int64) ([]downloadItem, error) {
	tenantID := auth.TenantIDFromContext(r.Context())
	items := make([]downloadItem, 0, len(fileIDs))
	for _, fileID := range fileIDs {
		file, err := h.fileInProject(r, project, fileID)
		if err != nil {
			return nil, err
		}
		items = append(items, downloadItem{
			build: func(ctx context.Context) (string, []byte, error) {
				data, _, err := h.service.ExportOriginal(ctx, tenantID, file.ID)
				if err != nil {
					logging.Error(ctx, err, "original file download failed", "download-original-failed", logging.FileID(file.ID))
					return "", nil, &downloadError{http.StatusInternalServerError, "failed to download " + file.Name}
				}
				return file.Name, data, nil
			},
			events: []projectevents.Event{{
				ProjectID: project.ID,
				TenantID:  tenantID,
				Type:      projectevents.TypeFileDownloaded,
				FileID:    &file.ID,
				Details:   map[string]any{"file_name": file.Name},
			}},
		})
	}
	return items, nil
}

func (h *Handler) planExports(r *http.Request, project db.Project, format string, jobIDs []int64) ([]downloadItem, error) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)

	// Every job resolves first: a multilingual workbook gathers all of its
	// picked languages into one entry, wherever its jobs sit in the list.
	picks := make([]jobPick, 0, len(jobIDs))
	byFile := map[int64][]jobPick{}
	for _, jobID := range jobIDs {
		job, err := h.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
		if err != nil {
			return nil, &downloadError{http.StatusNotFound, "job " + strconv.FormatInt(jobID, 10) + " not found"}
		}
		// The job resolved inside the tenant, but the client also named a
		// project — never take its word for the pairing.
		file, err := h.fileInProject(r, project, job.FileID)
		if err != nil {
			return nil, err
		}
		p := jobPick{jobID: job.ID, lang: job.TargetLanguage, file: file}
		picks = append(picks, p)
		byFile[file.ID] = append(byFile[file.ID], p)
	}

	items := make([]downloadItem, 0, len(picks))
	combined := map[int64]bool{}
	for _, p := range picks {
		file := p.file
		if format == "source" && MultilingualWorkbook(file) {
			if combined[file.ID] {
				continue
			}
			combined[file.ID] = true
			var langs []string
			var events []projectevents.Event
			for _, q := range byFile[file.ID] {
				if !slices.Contains(langs, q.lang) {
					langs = append(langs, q.lang)
				}
				events = append(events, jobExportedEvent(tenantID, file, &q.jobID, q.lang, format))
			}
			items = append(items, downloadItem{
				build: func(ctx context.Context) (string, []byte, error) {
					data, name, err := h.service.ExportFileLanguages(ctx, tenantID, file.ID, langs)
					if err != nil {
						return "", nil, downloadExportError(ctx, file, p.jobID, format, err)
					}
					if len(langs) == 1 {
						name = langs[0] + "_" + name
					}
					return name, data, nil
				},
				events: events,
			})
			continue
		}

		items = append(items, downloadItem{
			build: func(ctx context.Context) (string, []byte, error) {
				var (
					data     []byte
					filename string
					err      error
				)
				review, isReview := reviewdoc.ParseFormat(format)
				switch {
				case format == "xliff":
					data, filename, err = h.service.ExportBilingualXLIFF(ctx, tenantID, file.ID, project.SourceLanguage, p.lang)
				case format == "sdlxliff":
					data, filename, err = h.service.ExportBilingualSDLXLIFF(ctx, tenantID, file.ID, project.SourceLanguage, p.lang)
				case isReview:
					data, filename, err = h.service.ExportReview(ctx, tenantID, file.ID, project.SourceLanguage, p.lang, review, true)
				default:
					var base string
					data, base, err = h.service.ExportFile(ctx, tenantID, file.ID, p.lang)
					filename = p.lang + "_" + base
				}
				if err != nil {
					return "", nil, downloadExportError(ctx, file, p.jobID, format, err)
				}
				return filename, data, nil
			},
			events: []projectevents.Event{jobExportedEvent(tenantID, file, &p.jobID, p.lang, format)},
		})
	}
	return items, nil
}

// jobPick is one requested job with its file.
type jobPick struct {
	jobID int64
	lang  string
	file  db.File
}

// downloadExportError maps a failed export: one file the user must fix stops
// the whole download, and the message names the file so they know which one.
func downloadExportError(ctx context.Context, file db.File, jobID int64, format string, err error) error {
	if msg, ok := UserExportMessage(err); ok {
		return &downloadError{http.StatusBadRequest, file.Name + ": " + msg}
	}
	if errors.Is(err, parser.ErrBusy) {
		return &downloadError{http.StatusServiceUnavailable, err.Error()}
	}
	logging.Error(ctx, err, "download export failed", "download-export-failed", logging.JobID(jobID), logging.Label("format", format))
	return &downloadError{http.StatusInternalServerError, "failed to export " + file.Name}
}

// fileInProject resolves a file inside the tenant AND asserts it belongs to the
// project named in the URL. A file id from another project is a 404, not a
// silent skip — the caller asked for something it can't have.
func (h *Handler) fileInProject(r *http.Request, project db.Project, fileID int64) (db.File, error) {
	tenantID := auth.TenantIDFromContext(r.Context())
	file, err := h.queries.GetFileTenant(r.Context(), db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil || file.ProjectID != project.ID {
		return db.File{}, &downloadError{http.StatusNotFound, "file " + strconv.FormatInt(fileID, 10) + " not found in this project"}
	}
	return file, nil
}

func downloadContentType(format string) string {
	if review, ok := reviewdoc.ParseFormat(format); ok {
		return review.ContentType()
	}
	switch format {
	case "xliff", "sdlxliff":
		return "application/x-xliff+xml"
	}
	return "application/octet-stream"
}
