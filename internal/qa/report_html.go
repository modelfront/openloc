package qa

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
	"openloc/internal/ptr"
	"openloc/internal/segnum"
)

//go:embed report.html.tmpl
var reportTemplateText string

var reportTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"lang":  langcode.Label,
	"count": plural,
	"excluded": func(n int, label string) map[string]any {
		return map[string]any{"N": n, "Label": label}
	},
}).Parse(reportTemplateText))

// reportPageSize is how many segments with findings an HTML report reads per
// query.
var reportPageSize = 500

// HTMLReport is a QA report on files of one project in one target language,
// written as one self-contained HTML page. It shows the stored findings, so
// it is prepared right after a QA run.
type HTMLReport struct {
	ProjectName    string
	SourceLanguage string
	TargetLanguage string
	QAProfile      string
	// Scope says which segments were checked; ScopeExcludes names what the
	// scope leaves out when every file shares one scope.
	Scope         string
	ScopeExcludes string
	CheckedAt     string
	Files         []HTMLReportFile
	Total         HTMLReportCounts

	queries  db.Querier
	tenantID int64
	// viewTasks keeps the findings to the rows these filtered view tasks
	// hold; nil keeps every row.
	viewTasks []int64
}

// HTMLReportFile is one file's section of a report.
type HTMLReportFile struct {
	ID     int64
	Name   string
	Counts HTMLReportCounts
	// ScopeExcludes names what the file's QA scope leaves out (Scope.Label).
	ScopeExcludes string
}

// HTMLReportCounts counts rows and findings. Segments are the rows in the QA
// scope and Excluded the rows it leaves out; every other count is of rows in
// scope. An ignored finding leaves its severity and counts as ignored; Clean
// rows have no open finding.
type HTMLReportCounts struct {
	Segments, Excluded, Clean, Errors, Warnings, Infos, Ignored int
}

// Findings is every finding counted, ignored ones included.
func (c HTMLReportCounts) Findings() int { return c.Errors + c.Warnings + c.Infos + c.Ignored }

func (c *HTMLReportCounts) add(o HTMLReportCounts) {
	c.Segments += o.Segments
	c.Excluded += o.Excluded
	c.Clean += o.Clean
	c.Errors += o.Errors
	c.Warnings += o.Warnings
	c.Infos += o.Infos
	c.Ignored += o.Ignored
}

type htmlReportSegment struct {
	Number   string
	Source   string
	Target   string
	Findings []htmlReportFinding
}

type htmlReportFinding struct {
	Severity  string
	CheckType string
	Message   string
	Ignored   bool
}

// SeverityLabel is the severity as the report shows it.
func (f htmlReportFinding) SeverityLabel() string {
	switch f.Severity {
	case "error":
		return "Error"
	case "warning":
		return "Warning"
	case "info":
		return "Info"
	}
	return f.Severity
}

// PrepareHTMLReport reads the head of a report on fileIDs, which belong to one
// project: the project, the languages, the QA profile and every count.
// viewTasks, when not nil, keeps the report to the rows those filtered view
// tasks hold (its counts and its findings) and to the files that hold one. The files must come from a
// tenant-scoped lookup; the queries pin the tenant too.
func (s *Service) PrepareHTMLReport(ctx context.Context, tenantID int64, targetLanguage string, fileIDs []int64, viewTasks []int64, now time.Time) (*HTMLReport, error) {
	if len(fileIDs) == 0 {
		return nil, fmt.Errorf("QA report: no files")
	}
	head, err := s.queries.GetQAReportHeader(ctx, db.GetQAReportHeaderParams{FileID: fileIDs[0], TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("get report header: %w", err)
	}
	rows, err := s.queries.ListQAReportFiles(ctx, db.ListQAReportFilesParams{
		TargetLanguage: targetLanguage, FileIds: fileIDs, TenantID: tenantID, ViewTaskIds: viewTasks,
	})
	if err != nil {
		return nil, fmt.Errorf("list report files: %w", err)
	}
	if len(rows) != len(fileIDs) {
		return nil, fmt.Errorf("list report files: found %d of %d", len(rows), len(fileIDs))
	}
	rep := &HTMLReport{
		ProjectName:    head.ProjectName,
		SourceLanguage: head.SourceLanguage,
		TargetLanguage: targetLanguage,
		QAProfile:      ptr.Deref(head.QaProfileName),
		CheckedAt:      now.UTC().Format("2006-01-02 15:04 UTC"),
		Files:          make([]HTMLReportFile, 0, len(rows)),
		queries:        s.queries,
		tenantID:       tenantID,
		viewTasks:      viewTasks,
	}
	labels := map[string]bool{}
	for _, r := range rows {
		// A file with no row of the view tasks is not in their editor either.
		if viewTasks != nil && r.Segments+r.Excluded == 0 {
			continue
		}
		c := HTMLReportCounts{
			Segments: int(r.Segments), Excluded: int(r.Excluded), Clean: int(r.Segments - r.OpenSegments),
			Errors: int(r.Errors), Warnings: int(r.Warnings), Infos: int(r.Infos), Ignored: int(r.Ignored),
		}
		scope, err := ParseScope(r.Scope)
		if err != nil {
			return nil, fmt.Errorf("read QA scope: %w", err)
		}
		rep.Files = append(rep.Files, HTMLReportFile{ID: r.FileID, Name: r.FileName, Counts: c, ScopeExcludes: scope.Label()})
		labels[scope.Label()] = true
		rep.Total.add(c)
	}
	rep.Scope, rep.ScopeExcludes = reportScope(labels)
	return rep, nil
}

// reportScope is the report's scope line and, when the files share one scope,
// what it leaves out.
func reportScope(labels map[string]bool) (line, excludes string) {
	if len(labels) > 1 {
		return "Differs by file", ""
	}
	for l := range labels {
		excludes = l
	}
	if excludes == "" {
		return "All segments", ""
	}
	return "All segments except " + excludes, excludes
}

// Write streams the page to w, reading each file's findings a page at a time.
// An error part way leaves w with a cut page; the caller must not send it as
// a finished one.
func (r *HTMLReport) Write(ctx context.Context, w io.Writer) error {
	if err := reportTemplate.ExecuteTemplate(w, "head", r); err != nil {
		return err
	}
	for _, f := range r.Files {
		if err := reportTemplate.ExecuteTemplate(w, "file-start", map[string]any{"File": f, "Many": len(r.Files) > 1}); err != nil {
			return err
		}
		if f.Counts.Findings() > 0 {
			if err := r.writeFindings(ctx, w, f.ID); err != nil {
				return err
			}
		}
		if err := reportTemplate.ExecuteTemplate(w, "file-end", f); err != nil {
			return err
		}
	}
	return reportTemplate.ExecuteTemplate(w, "foot", r)
}

// writeFindings writes a file's findings, one table row per segment. A page
// holds whole segments, so each row is written once its page is read.
func (r *HTMLReport) writeFindings(ctx context.Context, w io.Writer, fileID int64) error {
	params := db.ListQAReportRowsPageParams{
		FileID: fileID, TargetLanguage: r.TargetLanguage, TenantID: r.tenantID,
		AfterPosition: math.MinInt32, PageSize: int32(reportPageSize), ViewTaskIds: r.viewTasks,
	}
	for {
		page, err := r.queries.ListQAReportRowsPage(ctx, params)
		if err != nil {
			return fmt.Errorf("list report rows: %w", err)
		}
		segments := 0
		for i := 0; i < len(page); {
			row := page[i]
			seg := htmlReportSegment{
				Number: segnum.Label(row.Position, row.SubPosition),
				Source: row.SourceText, Target: row.TargetText,
			}
			for ; i < len(page) && page[i].SegmentID == row.SegmentID; i++ {
				f := page[i]
				seg.Findings = append(seg.Findings, htmlReportFinding{
					Severity: f.Severity, CheckType: f.CheckType, Message: f.Message, Ignored: f.Ignored,
				})
			}
			// A segment the report's view tasks do not hold is passed over;
			// the page still counts it, so the next page starts after it.
			if row.Held {
				if err := reportTemplate.ExecuteTemplate(w, "segment", &seg); err != nil {
					return err
				}
			}
			segments++
			params.AfterPosition, params.AfterSubPosition, params.AfterSegmentID = row.Position, row.SubPosition, row.SegmentID
		}
		if segments < reportPageSize {
			return nil
		}
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
