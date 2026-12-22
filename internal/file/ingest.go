package file

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/planlimit"
	"openloc/internal/projectarchive"
	"openloc/internal/projectevents"
	"openloc/internal/ptr"
	"openloc/internal/segmentationapi"
	"openloc/internal/sliceutil"
	"openloc/internal/timing"
	"openloc/internal/wordcount"
)

// ErrProjectCompleted refuses a new file for a completed project.
var ErrProjectCompleted = httputil.NewConflictError("This project is completed and accepts no new files. Set its status back to In progress first.")

// ErrNoText refuses a file with no text to translate when the caller asked
// for text (IngestOptions.RequireText).
var ErrNoText = httputil.NewClientError("This file has no text to translate.")

// ErrProjectChanged is a draft published while a file was being added to it:
// the file was written as a draft file, without jobs.
var ErrProjectChanged = httputil.NewConflictError("This project changed while the file was uploading. Upload it again.")

// IngestOptions are the upload dialog's choices.
type IngestOptions struct {
	// Analyze requests the automatic analysis once the jobs exist.
	Analyze bool
	// XLSXLayout is the uploader's column layout of an Excel workbook without
	// language codes in row 1; nil takes it from the filter profile's Excel
	// rules, else reads the workbook by its row 1.
	XLSXLayout *parser.XLSXLayout
	// XMLLimit is the uploader's answer to where a generic XML file stores
	// its character limit; the zero value is "nowhere". nil takes it from the
	// filter profile's XML options.
	XMLLimit *parser.XMLLimit
	// FilterProfileID overrides the project's filter profile for this file;
	// nil uses the project's choice for the file's format.
	FilterProfileID *int64
	// AcceptTrackedChanges takes a MadCap Flare file with tracked changes,
	// read as accepted; without it such a file is refused.
	AcceptTrackedChanges bool
	// VendorJobs, when set, collects the new jobs for a caller adding many
	// files, which tells the vendors once with NotifyVendorJobs; nil tells
	// them for this file alone.
	VendorJobs *[]int64
	// RequireText refuses a file with no text to translate, as a ClientError.
	RequireText bool
	// InTx runs in the transaction that writes the file, just before commit,
	// so the caller's own record of the file commits with it; an error rolls
	// the file back.
	InTx func(ctx context.Context, q *db.Queries, f db.File) error
}

// IngestResult is the stored file and any warnings: work that could not be
// queued after the file itself committed, and import notes.
type IngestResult struct {
	File     db.File
	Warnings []string
	// NotQueued are the jobs whose pre-translation could not be queued.
	NotQueued []int64
}

// Ingest adds a document to a project — the upload behind POST
// /api/projects/{id}/files and the MCP attach_uploaded_file tool. It detects
// the format, parses the segments, stores the source, and in one transaction
// writes the file, its segments and — unless the project is a draft — the
// translations, one job per target language and their step assignments. Work
// that runs after commit (pre-translation, predict-on-start, auto analysis)
// is best-effort and reported as warnings. A draft's files get their jobs at
// publish (MaterializeProjectFiles).
//
// project must come from a tenant-scoped lookup. An unsupported or unreadable
// file comes back as httputil.ClientError; a completed project as
// ErrProjectCompleted and a draft published mid-upload as ErrProjectChanged,
// both httputil.ConflictError; an archived project as projectarchive.ErrArchived;
// a file the plan's storage has no room for as *planlimit.Error.
func (h *Handler) Ingest(ctx context.Context, project db.Project, filename string, content []byte, opts IngestOptions) (IngestResult, error) {
	// Ingest is file-scoped but jobs are per target language, so the recorder
	// collects the stages once and is flushed per job at the end: every job's
	// timing row then starts at the user's upload.
	ctx, rec := timing.WithRecorder(ctx)

	// Checked again under a lock just before the commit
	// (checkStatusBeforeCommit); this early check only saves the parse and the
	// storage write.
	if project.ArchivedAt.Valid {
		return IngestResult{}, projectarchive.ErrArchived
	}
	if project.Status == db.ProjectStatusCompleted {
		return IngestResult{}, ErrProjectCompleted
	}
	if err := planlimit.NewFile(ctx, h.limits, project.TenantID, int64(len(content))); err != nil {
		return IngestResult{}, err
	}

	// Format detection needs the content: .xml is ambiguous between Android
	// string resources and generic XML until the root element is read. An
	// ending OpenLoc does not know is the format of the org's configuration
	// that names it.
	format, endingProfile, err := filterprofile.DetectFormat(ctx, h.queries, project.TenantID, filename, content)
	if err != nil {
		return IngestResult{}, err
	}
	if format == "" {
		if msg, ok := parser.UnsupportedFormatMessage(filename); ok {
			return IngestResult{}, httputil.NewClientError(msg)
		}
		return IngestResult{}, httputil.NewClientError("unsupported file format")
	}
	if err := checkTrackedChanges(format, content, opts.AcceptTrackedChanges); err != nil {
		return IngestResult{}, err
	}
	settingsProfile, err := h.queries.GetSettingsProfile(ctx, project.SettingsProfileID)
	if err != nil {
		return IngestResult{}, fmt.Errorf("get settings profile: %w", err)
	}
	// The file keeps the filter profile it is parsed with (a snapshot, not a
	// reference), so a later edit of the profile never re-reads it
	// differently. "Strings contain HTML" applies to the InlineHTMLFormat
	// formats only; every other file's strings are HTML.
	// A file whose ending only one of the org's configurations knows is read
	// with that configuration, unless the uploader picked another.
	filterID := opts.FilterProfileID
	if filterID == nil {
		filterID = endingProfile
	}
	filter, err := filterprofile.Resolve(ctx, h.queries, project.TenantID, project.SettingsProfileID, format, filterID)
	if err != nil {
		return IngestResult{}, err
	}
	filterJSON, err := encodeFilterSnapshot(filter)
	if err != nil {
		return IngestResult{}, err
	}
	// Formats without the "Strings contain HTML" setting are markup, except
	// regex text, whose strings are plain text.
	inlineHTML := filter.InlineHTML() || (!parser.InlineHTMLFormat(format) && format != filterprofile.FormatRegex)
	layout, err := ingestLayout(format, content, opts.XLSXLayout, filter)
	if err != nil {
		return IngestResult{}, err
	}
	layoutJSON, err := validateIngestLayout(format, content, layout)
	if err != nil {
		return IngestResult{}, err
	}
	xmlLimit, xmlLimitJSON, err := checkXMLLimit(format, opts.XMLLimit)
	if err != nil {
		return IngestResult{}, err
	}
	// The file keeps the rules it is split with (a snapshot, not a reference),
	// so a later edit of the project's profile never re-reads it differently.
	snapshot, err := segmentationapi.Resolve(ctx, h.queries, project.TenantID, settingsProfile.SegmentationProfileID, project.SourceLanguage)
	if err != nil {
		return IngestResult{}, fmt.Errorf("resolve segmentation rules: %w", err)
	}
	segmentationJSON, err := json.Marshal(snapshot)
	if err != nil {
		return IngestResult{}, fmt.Errorf("encode segmentation snapshot: %w", err)
	}
	parseOpts, err := parser.SnapshotOptions(inlineHTML, layout, snapshot)
	if err != nil {
		return IngestResult{}, fmt.Errorf("compile segmentation rules: %w", err)
	}
	p, err := parser.GetParserWith(format, withFilterOptions(parseOpts, filter, xmlLimit))
	if err != nil {
		logging.Warn(ctx, err, "parser lookup failed", "upload-parser-lookup-failed")
		return IngestResult{}, httputil.NewClientError(fmt.Sprintf("file format %q is not supported", format))
	}
	// One span covers all of ingest: parse, storage upload, word count, the
	// inserts and job creation (internal/timing/stages.go).
	ctx, doneIngest := timing.Start(ctx, timing.StageIngest, timing.Meta("format", string(format)))

	segments, err := parser.ParseContext(ctx, p, content, project.TenantID)
	if err != nil {
		doneIngest(err)
		if errors.Is(err, parser.ErrSidecarUnavailable) || errors.Is(err, parser.ErrBusy) {
			return IngestResult{}, fmt.Errorf("parse %s: %w", format, err)
		}
		logging.Warn(ctx, err, "upload parse failed", "upload-parse-failed")
		if msg, ok := parser.ImportMessage(err); ok {
			return IngestResult{}, httputil.NewClientError(msg)
		}
		return IngestResult{}, httputil.NewClientError(fmt.Sprintf("could not parse %s file — check that the file is well-formed", format))
	}
	if opts.RequireText && len(segments) == 0 {
		doneIngest(nil)
		return IngestResult{}, ErrNoText
	}

	// Storage is nil in tests without an object store.
	var storagePath string
	if h.storage != nil {
		storagePath, err = h.storage.Upload(ctx, project.ID, filename, bytes.NewReader(content))
		if err != nil {
			doneIngest(err)
			return IngestResult{}, fmt.Errorf("store file: %w", err)
		}
	}

	// A failed transaction leaves the stored object orphaned — cheap and
	// cleanable, unlike a file row without its source.
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		doneIngest(err)
		return IngestResult{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	txq := db.New(tx)

	words, err := wordcount.ForTenant(ctx, txq, project.TenantID)
	if err != nil {
		doneIngest(err)
		return IngestResult{}, err
	}
	fileRecord, err := txq.CreateFile(ctx, db.CreateFileParams{
		ProjectID:           project.ID,
		Name:                filename,
		Format:              db.FileFormat(format),
		StoragePath:         storagePath,
		SegmentCount:        int32(len(segments)),
		InlineHtml:          &inlineHTML,
		XlsxLayout:          layoutJSON,
		XmlLimit:            xmlLimitJSON,
		Segmentation:        segmentationJSON,
		FilterProfile:       filterJSON,
		CountNumbersAsWords: ptr.To(words.CountsNumbers()),
		SizeBytes:           ptr.To(int64(len(content))),
	})
	if err != nil {
		doneIngest(err)
		return IngestResult{}, fmt.Errorf("create file record: %w", err)
	}

	wordCount := 0
	for _, seg := range segments {
		wordCount += wordcount.CountWords(seg.Text, words)
	}
	segmentIDs, err := h.batchInsertSegments(ctx, tx, fileRecord.ID, segments, words)
	if err != nil {
		doneIngest(err)
		return IngestResult{}, fmt.Errorf("create segments: %w", err)
	}

	in := ingest{
		project: project, file: fileRecord, format: string(format), content: content,
		segments: segments, segmentIDs: segmentIDs, wordCount: wordCount,
		vendorJobs: opts.VendorJobs,
	}

	// A draft's target languages are still open, so everything from the
	// translations on waits for publish.
	var jobs []langJob
	var wfSteps []db.WorkflowStep
	var warnings []string
	draft := project.Status == db.ProjectStatusDraft
	if !draft {
		if jobs, wfSteps, warnings, err = h.materializeInTx(ctx, tx, in); err != nil {
			doneIngest(err)
			return IngestResult{}, fmt.Errorf("create jobs: %w", err)
		}
	}
	// Ingest ends here; everything after this is dispatch.
	doneIngest(nil)

	// The upload event commits atomically with the file and jobs it describes.
	if err := projectevents.EmitInTx(ctx, txq, uploadEvent(ctx, project, fileRecord, string(format), len(content), len(segments), jobs, draft, settingsProfile)); err != nil {
		return IngestResult{}, fmt.Errorf("record upload event: %w", err)
	}
	if opts.InTx != nil {
		if err := opts.InTx(ctx, txq, fileRecord); err != nil {
			return IngestResult{}, err
		}
	}
	if err := checkStatusBeforeCommit(ctx, txq, project, draft); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return IngestResult{}, fmt.Errorf("commit: %w", err)
	}

	res := IngestResult{File: fileRecord}
	if !draft {
		d := h.dispatch(ctx, in, jobs, wfSteps, settingsProfile, opts.Analyze, rec)
		res.Warnings, res.NotQueued = append(warnings, d.warnings...), d.notQueued
	}
	return res, nil
}

// afterIngestLock, when set by a test, runs right after the final status
// check, so a test can act while the upload holds its lock.
var afterIngestLock func(context.Context)

// checkStatusBeforeCommit reads the project's status under a share lock as
// the last statement before the commit, and refuses a project that is
// completed, or that stopped being a draft (draft says which kind of file
// this upload wrote).
//
// The lock is held only from here to the commit, never through the parse and
// the inserts. It orders this upload against project.Reevaluate, which takes
// a conflicting row lock before it counts jobs: if auto-complete got the row
// first, this check sees the completed project; if this upload did,
// auto-complete waits for the commit and counts the new jobs.
func checkStatusBeforeCommit(ctx context.Context, txq *db.Queries, project db.Project, draft bool) error {
	locked, err := txq.LockProjectStatusForIngest(ctx, db.LockProjectStatusForIngestParams{ID: project.ID, TenantID: project.TenantID})
	if err != nil {
		return fmt.Errorf("lock project: %w", err)
	}
	if locked.Archived {
		return projectarchive.ErrArchived
	}
	status := locked.Status
	if status == db.ProjectStatusCompleted {
		return ErrProjectCompleted
	}
	if (status == db.ProjectStatusDraft) != draft {
		return ErrProjectChanged
	}
	if afterIngestLock != nil {
		afterIngestLock(ctx)
	}
	return nil
}

// uploadEvent is the project.file_uploaded audit event.
func uploadEvent(ctx context.Context, project db.Project, f db.File, format string, size, segmentCount int, jobs []langJob, draft bool, profile db.SettingsProfile) projectevents.Event {
	jobDetails := make([]map[string]any, 0, len(jobs))
	for _, lj := range jobs {
		jobDetails = append(jobDetails, map[string]any{"job_id": lj.jobID, "target_language": lj.lang})
	}
	details := map[string]any{
		"file_name":     f.Name,
		"format":        format,
		"size_bytes":    size,
		"segment_count": segmentCount,
		"jobs":          jobDetails,
	}
	if draft {
		details["draft"] = true
	}
	// What this upload queues for auto pre-translate; the per-job outcomes
	// arrive as job.pipeline_completed/_failed system events from the worker.
	if !draft && (profile.TmOnUpload || profile.MtOnUpload) {
		details["pretranslate"] = map[string]any{"tm": profile.TmOnUpload, "mt": profile.MtOnUpload}
	}
	actorID, actorName := projectevents.ActorFromContext(ctx)
	return projectevents.Event{
		ProjectID: project.ID,
		TenantID:  project.TenantID,
		Type:      projectevents.TypeFileUploaded,
		ActorID:   actorID,
		ActorName: actorName,
		FileID:    &f.ID,
		Details:   details,
	}
}

// batchInsertSegments inserts segments in batches using multi-row INSERT ... RETURNING id,
// each with its word count under words. Returns the IDs in the same order as the input segments.
func (h *Handler) batchInsertSegments(ctx context.Context, dbtx db.DBTX, fileID int64, segments []parser.Segment, words wordcount.Options) ([]int64, error) {
	allIDs := make([]int64, 0, len(segments))

	for batch := range slices.Chunk(segments, segmentBatchSize) {

		var b strings.Builder
		b.WriteString("INSERT INTO segments (file_id, source_text, segment_key, position, context, string_id, notes, file_notes, max_length, word_count, source_rich_text) VALUES ")
		args := make([]any, 0, len(batch)*segmentInsertCols)
		for i, seg := range batch {
			if i > 0 {
				b.WriteString(", ")
			}
			base := i * segmentInsertCols
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)", base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9, base+10, base+11)
			var richText *string
			if seg.RichText != "" {
				richText = &seg.RichText
			}
			parser.ClipFileContext(&seg)
			// A nil slice would go in as NULL, which the columns refuse.
			notes, fileNotes := sliceutil.NonNil(seg.Notes), sliceutil.NonNil(seg.FileNotes)
			var maxLength *int32
			if seg.MaxLength > 0 {
				maxLength = ptr.To(int32(seg.MaxLength))
			}
			args = append(args, fileID, seg.Text, seg.Key, int32(seg.Position), seg.Context, seg.StringID, notes, fileNotes, maxLength, int32(wordcount.CountWords(seg.Text, words)), richText)
		}
		b.WriteString(" RETURNING id")

		rows, err := dbtx.Query(ctx, b.String(), args...)
		if err != nil {
			return nil, fmt.Errorf("batch insert segments: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			allIDs = append(allIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return allIDs, nil
}

// batchInsertTranslations inserts an empty needs_review translation for
// every segment × target language in batches using multi-row INSERT. A
// bilingual file's own targets are stamped afterwards (importTargets).
func (h *Handler) batchInsertTranslations(ctx context.Context, dbtx db.DBTX, segmentIDs []int64, targetLangs []string) error {
	type translationRow struct {
		segmentID int64
		lang      string
	}
	allRows := make([]translationRow, 0, len(segmentIDs)*len(targetLangs))
	for _, sid := range segmentIDs {
		for _, lang := range targetLangs {
			allRows = append(allRows, translationRow{segmentID: sid, lang: lang})
		}
	}

	const translationBatchSize = 1000 // 1000 rows * 3 cols = 3000 params
	for batch := range slices.Chunk(allRows, translationBatchSize) {
		var b strings.Builder
		b.WriteString("INSERT INTO translations (segment_id, target_language, status) VALUES ")
		args := make([]any, 0, len(batch)*3)
		for i, r := range batch {
			if i > 0 {
				b.WriteString(", ")
			}
			base := i * 3
			fmt.Fprintf(&b, "($%d, $%d, $%d)", base+1, base+2, base+3)
			args = append(args, r.segmentID, r.lang, string(db.TranslationStatusNeedsReview))
		}
		if _, err := dbtx.Exec(ctx, b.String(), args...); err != nil {
			return fmt.Errorf("batch insert translations: %w", err)
		}
	}
	return nil
}

// ingestLayout is the Excel column layout a new file is parsed with: the
// uploader's, else the one the filter profile's Excel rules give the
// workbook, else nil (row 1 reads it).
func ingestLayout(format string, content []byte, uploaded *parser.XLSXLayout, filter *filterprofile.Snapshot) (*parser.XLSXLayout, error) {
	if uploaded != nil || format != "xlsx" || filter == nil || filter.Options.XLSX == nil || filter.Options.XLSX.Empty() {
		return uploaded, nil
	}
	in, err := parser.InspectXLSX(content)
	if err != nil {
		return nil, httputil.NewClientError("could not read the xlsx file — check that the file is well-formed")
	}
	return filter.Options.XLSX.Layout(in), nil
}

// withFilterOptions adds a filter snapshot's HTML, XML, SVG, InDesign, JSON,
// regex text and tag pattern options to o, and the uploader's XML character
// limit in place of the snapshot's, as parser.FileOptions reads them back.
func withFilterOptions(o parser.ParseOptions, filter *filterprofile.Snapshot, xmlLimit *parser.XMLLimit) parser.ParseOptions {
	if filter != nil {
		o.HTML, o.XML, o.SVG, o.IDML, o.JSON, o.TagPatterns = filter.Options.HTML, filter.Options.XML, filter.Options.SVG, filter.Options.IDML, filter.Options.JSON, filter.Options.TagPatterns
		o.Regex = filter.Options.Regex
	}
	if xmlLimit != nil {
		o.XML = o.XML.WithLimit(*xmlLimit)
	}
	return o
}

// encodeFilterSnapshot is the files.filter_profile value; NULL for a format
// without filter profiles.
func encodeFilterSnapshot(s *filterprofile.Snapshot) ([]byte, error) {
	if s == nil {
		return nil, nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("encode filter profile snapshot: %w", err)
	}
	return raw, nil
}

// validateIngestLayout checks an upload's Excel column layout against the
// workbook and returns it as stored; nil without one.
func validateIngestLayout(format string, content []byte, layout *parser.XLSXLayout) ([]byte, error) {
	if layout == nil {
		return nil, nil
	}
	if format != "xlsx" {
		return nil, httputil.NewClientError("an Excel column layout applies to .xlsx files only")
	}
	return checkXLSXLayout(content, layout)
}

// checkXLSXLayout validates a layout against the workbook and encodes it for
// the file row. A layout the uploader can fix is a httputil.ClientError.
func checkXLSXLayout(content []byte, layout *parser.XLSXLayout) ([]byte, error) {
	layout.Normalize()
	if err := layout.Validate(content); err != nil {
		var le *parser.XLSXLayoutError
		if errors.As(err, &le) {
			return nil, httputil.NewClientError(le.Msg)
		}
		return nil, httputil.NewClientError("could not read the xlsx file — check that the file is well-formed")
	}
	raw, err := json.Marshal(layout)
	if err != nil {
		return nil, fmt.Errorf("encode xlsx layout: %w", err)
	}
	return raw, nil
}
