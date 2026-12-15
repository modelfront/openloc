package pipeline

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"openloc/internal/ai"
	"openloc/internal/aiprompt"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/segmentprompt"
)

// What an LLM run knows about its job beyond the segments: the project and
// file values for the prompt's tokens, and the document the prompt asks to
// send as context. Shared by both LLM paths (AI-as-MT and the AI step) so the
// two resolve them the same way.

// promptVars resolves the project and file tokens of a run. A failed label
// read leaves that value empty rather than failing the run: the tokens are
// wording, and the translation is the work.
func (s *Service) promptVars(ctx context.Context, tenantID int64, project db.Project, fileName string) ai.PromptVars {
	return ai.PromptVars{
		ProjectName:        project.Name,
		ProjectDescription: strings.TrimSpace(project.Description),
		FileName:           fileName,
		Customer:           s.systemLabelValue(ctx, tenantID, project, "customer"),
		Domain:             s.systemLabelValue(ctx, tenantID, project, "domain"),
		Labels:             s.projectLabelLines(ctx, tenantID, project.ID),
	}
}

// projectLabelLines renders a project's labels as "Name: value" lines, in the
// order the project page lists them.
func (s *Service) projectLabelLines(ctx context.Context, tenantID, projectID int64) string {
	labels, err := s.queries.ListProjectLabels(ctx, db.ListProjectLabelsParams{ProjectID: projectID, TenantID: tenantID})
	if err != nil {
		logging.Warn(ctx, err, "project labels for the prompt could not be read", "llm-prompt-labels-failed", logging.ProjectID(projectID))
		return ""
	}
	lines := make([]string, len(labels))
	for i, l := range labels {
		lines[i] = l.LabelName + ": " + l.LabelValue
	}
	return strings.Join(lines, "\n")
}

// contextID names a job row the way a path's batch does, so the model can
// find the batch's segments in the document.
type contextID func(r db.ListJobDocumentContextRow) string

// mtContextID is the AI-as-MT batch id: the translation row id.
func mtContextID(r db.ListJobDocumentContextRow) string {
	return strconv.FormatInt(r.TranslationID, 10)
}

// stepContextID is the AI step's batch id: the segment number the editor shows.
func stepContextID(r db.ListJobDocumentContextRow) string {
	return strconv.Itoa(int(r.Position) + 1)
}

// loadDocument reads the job as the prompt's document context, once per run.
// A prompt that sends none costs no query.
func (s *Service) loadDocument(ctx context.Context, tenantID, fileID int64, targetLang string, prompt db.AiPrompt, idOf contextID) (ai.Document, error) {
	settings := aiprompt.ContextOf(prompt)
	if settings.Mode == segmentprompt.DocumentNone || settings.Mode == "" {
		return ai.Document{}, nil
	}
	rows, err := s.queries.ListJobDocumentContext(ctx, db.ListJobDocumentContextParams{
		FileID: fileID, TargetLanguage: targetLang, TenantID: tenantID,
	})
	if err != nil {
		return ai.Document{}, fmt.Errorf("load document context: %w", err)
	}
	segs := make([]ai.ContextSegment, len(rows))
	for i, r := range rows {
		segs[i] = contextSegmentOf(r, idOf(r))
	}
	doc := ai.PlanDocument(settings, segs)
	if doc.Sections() > 1 {
		logging.Info(ctx, "file too large to send whole as LLM context; sending it in sections",
			"llm-file-context-sections", logging.FileID(fileID), logging.Count(doc.Sections()))
	}
	return doc, nil
}

// contextSegmentOf is one job row as document context. A translation carries
// where it came from and whether it is approved, so the model can trust an ICE
// match and treat a fuzzy one as a draft. A row without a translation carries
// neither, and one whose text a person changed carries no origin: origin
// records how the row was pre-translated and stays as it was through human
// edits, so it describes the text only while the text is still that output.
// A confirm without a change keeps it.
func contextSegmentOf(r db.ListJobDocumentContextRow, id string) ai.ContextSegment {
	seg := ai.ContextSegment{ID: id, Source: r.SourceText, Translation: ptr.Deref(r.ActiveText)}
	if seg.Translation == "" {
		return seg
	}
	seg.Approved = r.Locked || r.Status == db.TranslationStatusApproved || r.Status == db.TranslationStatusAutoApproved
	if !r.Origin.Valid || !r.TextFromOrigin {
		return seg
	}
	switch r.Origin.TranslationOrigin {
	case db.TranslationOriginTm:
		switch pct := ptr.Deref(r.TmMatchPercent); {
		case pct >= 101:
			seg.Origin = "ice"
		case pct == 100:
			seg.Origin = "exact"
		default:
			seg.Origin = "fuzzy"
		}
	case db.TranslationOriginMt:
		seg.Origin = "mt"
	case db.TranslationOriginApe:
		seg.Origin = "ape"
	case db.TranslationOriginFileImport:
		seg.Origin = "imported"
	}
	return seg
}
