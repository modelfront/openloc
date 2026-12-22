package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/label"
	"openloc/internal/langcode"
	"openloc/internal/pipeline"
	"openloc/internal/reviewdoc"
	"openloc/internal/sliceutil"
)

// --- Files ------------------------------------------------------------------

// fileRow is the tenant-scoped file lookup for file-taking tools. A linguist
// additionally needs an assignment to the file, as on the /api/files routes
// (auth.RequireLinguistFileAccess).
func (b *directBackend) fileRow(ctx context.Context, fileID int64) (db.File, error) {
	tenantID, _ := scope(ctx)
	f, err := b.q.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.File{}, errNotFound
		}
		return db.File{}, fmt.Errorf("get file: %w", err)
	}
	ok, err := auth.LinguistMayAccessFile(ctx, b.q, f.ID)
	if err != nil {
		return db.File{}, fmt.Errorf("check file assignment: %w", err)
	}
	if !ok {
		return db.File{}, errNotFound
	}
	return f, nil
}

func fileDetail(f db.File) FileDetail {
	return FileDetail{
		ID: f.ID, ProjectID: f.ProjectID, Name: f.Name, Format: string(f.Format), SegmentCount: f.SegmentCount,
		CreatedAt: tsString(f.CreatedAt), UpdatedAt: tsString(f.UpdatedAt), HasSource: f.StoragePath != "",
	}
}

func (b *directBackend) GetFile(ctx context.Context, in FileRef) (FileDetail, error) {
	f, err := b.fileRow(ctx, in.FileID)
	if err != nil {
		return FileDetail{}, err
	}
	return fileDetail(f), nil
}

func (b *directBackend) RenameFile(ctx context.Context, in RenameFileIn) (FileDetail, error) {
	tenantID, _ := scope(ctx)
	f, err := file.Rename(ctx, b.q, tenantID, in.FileID, in.Name)
	if err != nil {
		return FileDetail{}, serviceErr(err, "rename file")
	}
	return fileDetail(f), nil
}

func (b *directBackend) files() (*file.Handler, error) {
	if b.ops.Files == nil {
		return nil, invalidf("file handling is not available on this server")
	}
	return b.ops.Files, nil
}

// readUpload reads an assistant upload whole, refusing one past the project
// upload limit.
func (b *directBackend) readUpload(ctx context.Context, uploadID string) (db.ChatUpload, []byte, error) {
	row, body, err := b.openUpload(ctx, uploadID)
	if err != nil {
		return db.ChatUpload{}, nil, err
	}
	defer body.Close()
	content, err := io.ReadAll(io.LimitReader(body, file.MaxUploadSize+1))
	if err != nil {
		return db.ChatUpload{}, nil, fmt.Errorf("read upload: %w", err)
	}
	if len(content) > file.MaxUploadSize {
		return db.ChatUpload{}, nil, invalidf("the file is larger than the 50 MB upload limit")
	}
	return row, content, nil
}

func (b *directBackend) AttachUploadedFile(ctx context.Context, in AttachUploadedFileIn) (AttachedFileOut, error) {
	fh, err := b.files()
	if err != nil {
		return AttachedFileOut{}, err
	}
	p, err := b.project(ctx, in.ProjectID)
	if err != nil {
		return AttachedFileOut{}, err
	}
	accept, err := in.accept()
	if err != nil {
		return AttachedFileOut{}, err
	}
	return b.attachUpload(ctx, fh, p, in.UploadID, file.IngestOptions{
		Analyze:              in.Analyze,
		XLSXLayout:           in.XLSXLayout,
		XMLLimit:             in.XMLLimit,
		FilterProfileID:      in.FilterProfileID,
		AcceptTrackedChanges: accept,
	})
}

// accept reads the field: true for accept, an error for any other value.
func (t TrackedChangesConsent) accept() (bool, error) {
	accept, ok := file.ParseTrackedChanges(t.TrackedChanges)
	if !ok {
		return false, invalidf("%s", file.BadTrackedChanges)
	}
	return accept, nil
}

func (b *directBackend) attachUpload(ctx context.Context, fh *file.Handler, p db.Project, uploadID string, opts file.IngestOptions) (AttachedFileOut, error) {
	upload, content, err := b.readUpload(ctx, uploadID)
	if err != nil {
		return AttachedFileOut{}, err
	}
	return ingestIntoProject(ctx, fh, p, upload.Filename, content, opts)
}

// ingestIntoProject adds a document to a project as an upload on the project
// page does, and answers with the new file.
func ingestIntoProject(ctx context.Context, fh *file.Handler, p db.Project, filename string, content []byte, opts file.IngestOptions) (AttachedFileOut, error) {
	res, err := fh.Ingest(ctx, p, filename, content, opts)
	if err != nil {
		return AttachedFileOut{}, serviceErr(err, "attach file")
	}
	return AttachedFileOut{File: fileDetail(res.File), Draft: p.Status == db.ProjectStatusDraft, Warnings: sliceutil.NonNil(res.Warnings)}, nil
}

// reimport resolves the target and runs the re-import — dry-run for the
// preview, for real on confirm — so both validate identically. ifSnapshot is
// the preview's snapshot on confirm: the import writes nothing when an
// approval or a lock changed since.
func (b *directBackend) reimport(ctx context.Context, in ReimportXLIFFIn, dryRun bool, ifSnapshot string) (file.ReimportTarget, *file.ReimportResult, error) {
	fh, err := b.files()
	if err != nil {
		return file.ReimportTarget{}, nil, err
	}
	tenantID, _ := scope(ctx)
	t, err := fh.ResolveReimportTarget(ctx, tenantID, in.FileID, in.TargetLanguage)
	if err != nil {
		return file.ReimportTarget{}, nil, serviceErr(err, "resolve re-import")
	}
	upload, content, err := b.readUpload(ctx, in.UploadID)
	if err != nil {
		return file.ReimportTarget{}, nil, err
	}
	res, err := fh.ImportFile(ctx, t, upload.Filename, content, file.ReimportOptions{
		DryRun: dryRun, Force: in.Force, KeepLocks: in.KeepLocks,
		ConfirmChanged: in.ConfirmChanged, Reviewer: in.Reviewer, IfSnapshot: ifSnapshot,
	})
	if err != nil {
		var tooMany *file.TooManySegmentsError
		if errors.As(err, &tooMany) {
			return file.ReimportTarget{}, nil, invalidf("%s", tooMany.Error())
		}
		return file.ReimportTarget{}, nil, serviceErr(err, "re-import file")
	}
	return t, res, nil
}

func (b *directBackend) PreviewReimportXLIFF(ctx context.Context, in ReimportXLIFFIn) (Preview, error) {
	t, res, err := b.reimport(ctx, in, true, "")
	if err != nil {
		return Preview{}, err
	}
	kind := "XLIFF"
	if res.Format.IsReview() {
		kind = "review file"
	}
	p := Preview{Summary: fmt.Sprintf("Update the %s translations of “%s” from the attached %s: %s.",
		t.TargetLanguage, t.File.Name, kind, plural(res.Updated+res.StatusChanged, "segment changes", "segments change"))}
	if res.ForceRequired && !in.Force {
		var waits []string
		if res.SkippedApproved > 0 {
			waits = append(waits, "changes "+plural(res.SkippedApproved, "approved segment", "approved segments"))
		}
		if res.SkippedUnlock > 0 {
			waits = append(waits, "unlocks "+plural(res.SkippedUnlock, "locked segment", "locked segments"))
		}
		next := "Call again with force=true to apply it."
		switch {
		case in.KeepLocks:
			next = "Call again with force=true and keep_locks=true to apply it."
		case res.SkippedUnlock > 0 && res.SkippedApproved > 0:
			next = "Call again with force=true to apply it; add keep_locks=true to keep the locked segments locked."
		case res.SkippedUnlock > 0:
			next = "Call again with force=true to apply it, or with keep_locks=true to apply the rest and keep those segments locked."
		}
		p.Summary = fmt.Sprintf("Nothing would change in “%s”: the %s %s. %s",
			t.File.Name, kind, strings.Join(waits, " and "), next)
	}
	if res.StatusChanged > 0 {
		p.Effects = append(p.Effects, plural(res.StatusChanged, "segment with the same text takes the XLIFF's status", "segments with the same text take the XLIFF's status")+".")
	}
	if res.Locked > 0 {
		p.Effects = append(p.Effects, plural(res.Locked, "segment is locked", "segments are locked")+", as the XLIFF marks them.")
	}
	if res.Unlocked > 0 {
		p.Effects = append(p.Effects, plural(res.Unlocked, "locked segment is unlocked", "locked segments are unlocked")+": the XLIFF gives a status without a lock.")
	}
	if res.LocksNotApplied > 0 {
		p.Effects = append(p.Effects, plural(res.LocksNotApplied, "lock in the XLIFF is not applied", "locks in the XLIFF are not applied")+": only managers can lock.")
	}
	if res.SkippedLocked > 0 {
		p.Effects = append(p.Effects, plural(res.SkippedLocked, "locked segment is skipped", "locked segments are skipped")+".")
	}
	if res.SkippedHeld > 0 {
		p.Effects = append(p.Effects, plural(res.SkippedHeld, "segment another user has open is skipped", "segments another user has open are skipped")+".")
	}
	if res.ApprovedOverwritten > 0 {
		p.Effects = append(p.Effects, plural(res.ApprovedOverwritten, "approved segment is overwritten", "approved segments are overwritten")+".")
	}
	if res.MissingFromUpload > 0 {
		p.Effects = append(p.Effects, plural(res.MissingFromUpload, "segment is missing from the XLIFF and stays as it is", "segments are missing from the XLIFF and stay as they are")+".")
	}
	if res.ExtraInUpload > 0 {
		p.Effects = append(p.Effects, plural(res.ExtraInUpload, "unit in the XLIFF matches no segment and is ignored", "units in the XLIFF match no segment and are ignored")+".")
	}
	if res.Rejected > 0 {
		p.Effects = append(p.Effects, plural(res.Rejected, "row of the review file is not imported", "rows of the review file are not imported")+
			" (a tag is missing or out of order, or the row matches no segment).")
	}
	if res.Comments > 0 {
		p.Effects = append(p.Effects, plural(res.Comments, "reviewer comment is added", "reviewer comments are added")+".")
	}
	if res.Updated > 0 {
		switch {
		case res.Format.IsReview() && in.ConfirmChanged:
			p.Effects = append(p.Effects, "Changed segments are confirmed; the confirmation stays out of translation memory until a person confirms them in the editor.")
		case res.Format.IsReview():
			p.Effects = append(p.Effects, "Changed segments go back to needs review.")
		default:
			p.Effects = append(p.Effects, "Changed segments take the status the XLIFF gives them, or go back to needs review when it gives none.")
		}
	}
	p.State = res.Snapshot
	return p, nil
}

func (b *directBackend) ReimportXLIFF(ctx context.Context, in ReimportXLIFFIn) (ReimportOut, error) {
	_, res, err := b.reimport(ctx, in, false, previewState(ctx))
	if err != nil {
		return ReimportOut{}, err
	}
	return ReimportOut{
		Applied: res.Applied, Stale: res.Stale, ForceRequired: res.ForceRequired, Updated: res.Updated,
		StatusChanged: res.StatusChanged, Locked: res.Locked, Unlocked: res.Unlocked, LocksNotApplied: res.LocksNotApplied,
		SkippedLocked: res.SkippedLocked, SkippedHeld: res.SkippedHeld, SkippedApproved: res.SkippedApproved, SkippedUnlock: res.SkippedUnlock,
		ApprovedOverwritten: res.ApprovedOverwritten,
		UntouchedNoChange:   res.UntouchedNoChange, ExtraInUpload: res.ExtraInUpload,
		MissingFromUpload: res.MissingFromUpload,
		Rejected:          res.Rejected, RejectedRows: rejectedRowsOut(res.RejectedRows), Comments: res.Comments,
		SkippedLockedKeys: sliceutil.NonNil(res.SkippedLockedKeys), SkippedHeldKeys: sliceutil.NonNil(res.SkippedHeldKeys),
		SkippedApprovedKeys: sliceutil.NonNil(res.SkippedApprovedKeys), SkippedUnlockKeys: sliceutil.NonNil(res.SkippedUnlockKeys),
		LocksNotAppliedKeys: sliceutil.NonNil(res.LocksNotAppliedKeys),
		ExtraInUploadKeys:   sliceutil.NonNil(res.ExtraInUploadKeys), MissingFromUploadKeys: sliceutil.NonNil(res.MissingFromUploadKeys),
	}, nil
}

func rejectedRowsOut(rows []file.RejectedRow) []RejectedRowOut {
	out := make([]RejectedRowOut, len(rows))
	for i, r := range rows {
		out[i] = RejectedRowOut{Key: r.Key, Number: r.Number, Reason: r.Reason}
	}
	return out
}

func (b *directBackend) ExportFile(ctx context.Context, in ExportFileIn) (ExportFileOut, error) {
	f, err := b.fileRow(ctx, in.FileID)
	if err != nil {
		return ExportFileOut{}, err
	}
	tenantID, _ := scope(ctx)
	p, err := b.q.GetProject(ctx, db.GetProjectParams{ID: f.ProjectID, TenantID: tenantID})
	if err != nil {
		return ExportFileOut{}, fmt.Errorf("get project: %w", err)
	}
	lang := langcode.Normalize(in.TargetLanguage)
	if !slices.Contains(p.TargetLanguages, lang) {
		return ExportFileOut{}, invalidf("target_language must be one of the project's target languages: %v", p.TargetLanguages)
	}
	// A linguist reads only a language assigned to them, as on the export route.
	ok, err := auth.LinguistMayAccessFileLanguage(ctx, b.q, f.ID, lang)
	if err != nil {
		return ExportFileOut{}, fmt.Errorf("verify language assignment: %w", err)
	}
	if !ok {
		return ExportFileOut{}, invalidf("this language is not assigned to you")
	}
	q := url.Values{"lang": {lang}}
	var filename string
	xliff := false
	review, isReview := reviewdoc.ParseFormat(in.Format)
	switch {
	case in.Format == "" || in.Format == "source":
		filename = pipeline.SourceExportFilename(f.Name, lang)
	case in.Format == "xliff":
		xliff = true
		q.Set("format", "xliff")
		filename = pipeline.BilingualXLIFFFilename(f.Name, lang)
	case in.Format == "sdlxliff":
		q.Set("format", "sdlxliff")
		filename = pipeline.SDLXLIFFFilename(f.Name, lang)
	case isReview:
		q.Set("format", in.Format)
		filename = pipeline.ReviewFilename(f.Name, lang, review)
	default:
		return ExportFileOut{}, invalidf("format must be one of %s", pipeline.ExportFormatsList)
	}
	out := ExportFileOut{DownloadOut: DownloadOut{DownloadPath: fmt.Sprintf("/api/files/%d/export?%s", f.ID, q.Encode()), Filename: filename}}
	if in.IncludeContent && isReview {
		out.ContentError = fmt.Sprintf("a review file is a %s file, not text; give the user the download_path link", review.App())
		return out, nil
	}
	if in.IncludeContent && in.Format == "sdlxliff" {
		out.ContentError = "an SDLXLIFF is for Trados, not for reading here; give the user the download_path link"
		return out, nil
	}
	if in.IncludeContent {
		if out.Content, out.ContentError, err = b.exportContent(ctx, f, p.SourceLanguage, lang, xliff); err != nil {
			return ExportFileOut{}, err
		}
	}
	return out, nil
}

func (b *directBackend) DownloadSource(ctx context.Context, in FileRef) (DownloadOut, error) {
	f, err := b.fileRow(ctx, in.FileID)
	if err != nil {
		return DownloadOut{}, err
	}
	if f.StoragePath == "" {
		return DownloadOut{}, invalidf("the original upload was not stored for this file")
	}
	return DownloadOut{DownloadPath: fmt.Sprintf("/api/files/%d/download", f.ID), Filename: f.Name}, nil
}

// --- Labels -----------------------------------------------------------------

func labelOut(l label.Label) LabelOut {
	out := LabelOut{ID: l.ID, Name: l.Name, System: l.System, InUse: l.InUse, Values: make([]LabelValueOut, 0, len(l.Values))}
	for _, v := range l.Values {
		out.Values = append(out.Values, LabelValueOut{ID: v.ID, Value: v.Value, InUse: v.InUse})
	}
	return out
}

func (b *directBackend) ListLabels(ctx context.Context, _ ListLabelsIn) (LabelsOut, error) {
	tenantID, _ := scope(ctx)
	labels, err := label.List(ctx, b.q, tenantID)
	if err != nil {
		return LabelsOut{}, err
	}
	out := LabelsOut{Labels: make([]LabelOut, 0, len(labels))}
	for _, l := range labels {
		out.Labels = append(out.Labels, labelOut(l))
	}
	return out, nil
}

func (b *directBackend) CreateLabel(ctx context.Context, in CreateLabelIn) (LabelOut, error) {
	if err := b.needPool("creating a label"); err != nil {
		return LabelOut{}, err
	}
	tenantID, _ := scope(ctx)
	l, err := label.Create(ctx, b.pool, tenantID, in.Name, in.Values)
	if err != nil {
		return LabelOut{}, serviceErr(err, "create label")
	}
	return labelOut(l), nil
}

func (b *directBackend) AddLabelValue(ctx context.Context, in AddLabelValueIn) (LabelValueOut, error) {
	tenantID, _ := scope(ctx)
	v, err := label.AddValue(ctx, b.q, tenantID, in.LabelID, in.Value)
	if err != nil {
		return LabelValueOut{}, serviceErr(err, "add label value")
	}
	return LabelValueOut{ID: v.ID, Value: v.Value}, nil
}

func (b *directBackend) PreviewDeleteLabel(ctx context.Context, in DeleteLabelIn) (Preview, error) {
	tenantID, _ := scope(ctx)
	if err := label.CheckDeletable(ctx, b.q, tenantID, in.LabelID); err != nil {
		return Preview{}, serviceErr(err, "check label")
	}
	def, err := b.q.GetLabelDefinition(ctx, db.GetLabelDefinitionParams{ID: in.LabelID, TenantID: tenantID})
	if err != nil {
		return Preview{}, serviceErr(err, "get label")
	}
	return Preview{
		Summary: fmt.Sprintf("Delete the label “%s” and its values.", def.Name),
		Effects: []string{"No project uses it; it disappears from the project and template forms."},
	}, nil
}

func (b *directBackend) DeleteLabel(ctx context.Context, in DeleteLabelIn) (DeletedOut, error) {
	tenantID, _ := scope(ctx)
	if err := label.Delete(ctx, b.q, tenantID, in.LabelID); err != nil {
		return DeletedOut{}, serviceErr(err, "delete label")
	}
	return DeletedOut{Deleted: true}, nil
}

func (b *directBackend) PreviewDeleteLabelValue(ctx context.Context, in DeleteLabelValueIn) (Preview, error) {
	tenantID, _ := scope(ctx)
	v, count, err := label.ValueForDelete(ctx, b.q, tenantID, in.ValueID)
	if err != nil {
		return Preview{}, serviceErr(err, "check label value")
	}
	def, err := b.q.GetLabelDefinition(ctx, db.GetLabelDefinitionParams{ID: v.LabelDefinitionID, TenantID: tenantID})
	if err != nil {
		return Preview{}, serviceErr(err, "get label")
	}
	effect := "No project uses it; it is no longer offered on the project and template forms."
	if count > 0 {
		effect = fmt.Sprintf("Set on %d project(s); it is removed from them, and from any template that presets it.", count)
	}
	return Preview{
		Summary: fmt.Sprintf("Delete the value “%s” from the label “%s”.", v.Value, def.Name),
		Effects: []string{effect},
	}, nil
}

func (b *directBackend) DeleteLabelValue(ctx context.Context, in DeleteLabelValueIn) (DeletedOut, error) {
	tenantID, _ := scope(ctx)
	if err := b.needPool("deleting a label value"); err != nil {
		return DeletedOut{}, err
	}
	if err := label.DeleteValue(ctx, b.pool, tenantID, in.ValueID); err != nil {
		return DeletedOut{}, serviceErr(err, "delete label value")
	}
	return DeletedOut{Deleted: true}, nil
}
