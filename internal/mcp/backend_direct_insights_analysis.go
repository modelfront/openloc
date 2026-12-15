package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/analysis"
	"openloc/internal/analysisbands"
	"openloc/internal/analytics"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/invite"
	"openloc/internal/ptr"
)

// InsightDeps is what the analysis and invite tools need beyond the Querier.
// Every field is optional: with no enqueuer a saved analysis stays pending,
// and with no invite service the invite tool refuses. Invites is the process's
// one invite.Service, shared with the REST handlers for its email budget.
type InsightDeps struct {
	AnalysisEnqueuer analysis.Enqueuer
	Invites          *invite.Service
}

// WithInsightDeps attaches InsightDeps to a backend built by this package.
func WithInsightDeps(b Backend, d InsightDeps) Backend {
	if direct, ok := b.(*directBackend); ok {
		direct.insight = d
	}
	return b
}

// insightRole is the caller's role in the current org.
func insightRole(ctx context.Context) string {
	if c, ok := auth.ClaimsFromContext(ctx); ok {
		return c.Role
	}
	return ""
}

// insightNotFound maps a tenant-scoped miss onto the opaque errNotFound.
func insightNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	return err
}

// --- Analysis ---------------------------------------------------------------

func (b *directBackend) GetProjectAnalysis(ctx context.Context, in GetProjectAnalysisIn) (SavedAnalysis, error) {
	tenantID, _ := scope(ctx)
	if _, err := b.q.GetProject(ctx, db.GetProjectParams{ID: in.ProjectID, TenantID: tenantID}); err != nil {
		return SavedAnalysis{}, insightNotFound(err)
	}
	a, rows, ok, err := b.latestSavedAnalysis(ctx, tenantID, in.ProjectID, nil)
	if err != nil {
		return SavedAnalysis{}, err
	}
	if !ok {
		return SavedAnalysis{}, invalidf("this project has no completed saved analysis yet; start one with %s", toolSaveAnalysis)
	}
	return b.fullAnalysisView(ctx, a, rows)
}

// latestSavedAnalysis is the newest completed saved analysis of a project,
// a vendor's included, with its rows; with jobID, the newest that counts the
// job, with that job's rows only. ok is false when there is none.
func (b *directBackend) latestSavedAnalysis(ctx context.Context, tenantID, projectID int64, jobID *int64) (db.Analysis, []db.JobAnalysis, bool, error) {
	id, err := b.q.GetLatestCompletedAnalysisID(ctx, db.GetLatestCompletedAnalysisIDParams{ProjectID: projectID, TenantID: tenantID, JobID: jobID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Analysis{}, nil, false, nil
	}
	if err != nil {
		return db.Analysis{}, nil, false, fmt.Errorf("find latest analysis: %w", err)
	}
	a, rows, err := analysis.Get(ctx, b.q, tenantID, id)
	if err != nil {
		return db.Analysis{}, nil, false, fmt.Errorf("load latest analysis: %w", err)
	}
	if jobID != nil {
		rows = slices.DeleteFunc(rows, func(r db.JobAnalysis) bool { return r.JobID == nil || *r.JobID != *jobID })
	}
	return a, rows, true, nil
}

// fullAnalysisView is one analysis as the manager tools show it: named for
// the vendor that ran it, with its rows and weights.
func (b *directBackend) fullAnalysisView(ctx context.Context, a db.Analysis, rows []db.JobAnalysis) (SavedAnalysis, error) {
	v := savedAnalysisView(a)
	if a.VendorTenantID != nil {
		vendor, err := b.q.GetTenant(ctx, *a.VendorTenantID)
		if err != nil {
			return SavedAnalysis{}, fmt.Errorf("get analysis vendor: %w", err)
		}
		v.VendorName = vendor.Name
	}
	if err := withBreakdowns(&v, a, rows); err != nil {
		return SavedAnalysis{}, err
	}
	return v, nil
}

func savedAnalysisView(a db.Analysis) SavedAnalysis {
	ids := a.JobIds
	if ids == nil {
		ids = []int64{}
	}
	return SavedAnalysis{
		ID:           a.ID,
		ProjectID:    a.ProjectID,
		Name:         a.Name,
		Status:       string(a.Status),
		JobIDs:       ids,
		IsAuto:       a.IsAuto,
		ErrorMessage: ptr.Deref(a.ErrorMessage),
		CreatedAt:    tsString(a.CreatedAt),
		CompletedAt:  tsString(a.CompletedAt),
	}
}

// withBreakdowns adds an analysis's rows to its view, and its weights when it
// ran with them.
func withBreakdowns(v *SavedAnalysis, a db.Analysis, rows []db.JobAnalysis) error {
	weights, err := analysisWeights(a)
	if err != nil {
		return err
	}
	v.Weights = weights
	v.Breakdowns, err = breakdownViews(rows, weights != nil)
	return err
}

// analysisWeights is the setup an analysis ran with; nil before weights applied.
func analysisWeights(a db.Analysis) (*analysisbands.Setup, error) {
	if a.AnalysisBands == nil {
		return nil, nil
	}
	setup, err := analysisbands.Parse(a.AnalysisBands)
	if err != nil {
		return nil, err
	}
	return &setup, nil
}

// breakdownViews is a saved analysis's per-job rows as the tools show them;
// weighted adds their weighted words.
func breakdownViews(rows []db.JobAnalysis, weighted bool) ([]SavedAnalysisBreakdown, error) {
	out := make([]SavedAnalysisBreakdown, 0, len(rows))
	for _, r := range rows {
		bands, err := analysisbands.Of(r)
		if err != nil {
			return nil, err
		}
		fuzzy := make([]FuzzyBandWords, len(bands))
		fuzzyWeighted := make([]FuzzyBandWords, len(bands))
		var fuzzyTotal int32
		for i, b := range bands {
			name := fmt.Sprintf("fuzzy_%d_%d", b.Min, b.Max)
			fuzzy[i] = FuzzyBandWords{Band: name, Words: b.Words}
			fuzzyWeighted[i] = FuzzyBandWords{Band: name, Words: b.WeightedWords}
			fuzzyTotal += b.WeightedWords
		}
		v := SavedAnalysisBreakdown{
			JobID: r.JobID, JobName: r.JobNameSnapshot, TargetLanguage: r.TargetLanguage,
			Tm101Words: r.Tm101Words, Tm100Words: r.Tm100Words, FuzzyWords: fuzzy,
			NewWords: r.NewWords, RepeatedWords: r.RepetitionsWords,
		}
		if weighted {
			v.Weighted = &WeightedWords{
				Tm101: r.Tm101WeightedWords, Tm100: r.Tm100WeightedWords, Fuzzy: fuzzyWeighted,
				New: r.NewWeightedWords, Repetitions: r.RepetitionsWeightedWords,
				Total: r.Tm101WeightedWords + r.Tm100WeightedWords + fuzzyTotal + r.NewWeightedWords + r.RepetitionsWeightedWords,
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (b *directBackend) ListSavedAnalyses(ctx context.Context, in ListSavedAnalysesIn) (SavedAnalysisList, error) {
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		return b.listVendorAnalyses(ctx, in)
	}
	tenantID, _ := scope(ctx)
	if in.AnalysisID != 0 {
		a, breakdowns, err := analysis.Get(ctx, b.q, tenantID, in.AnalysisID)
		if err != nil {
			return SavedAnalysisList{}, insightNotFound(err)
		}
		if a.ProjectID != in.ProjectID {
			return SavedAnalysisList{}, errNotFound
		}
		v, err := b.fullAnalysisView(ctx, a, breakdowns)
		if err != nil {
			return SavedAnalysisList{}, err
		}
		return SavedAnalysisList{Analyses: []SavedAnalysis{v}, Count: 1}, nil
	}
	rows, err := analysis.List(ctx, b.q, tenantID, in.ProjectID)
	if err != nil {
		return SavedAnalysisList{}, insightNotFound(err)
	}
	out := make([]SavedAnalysis, 0, len(rows))
	for _, a := range rows {
		v := savedAnalysisView(db.Analysis{
			ID: a.ID, ProjectID: a.ProjectID, Name: a.Name, Status: a.Status, JobIds: a.JobIds, IsAuto: a.IsAuto,
			ErrorMessage: a.ErrorMessage, CreatedAt: a.CreatedAt, CompletedAt: a.CompletedAt,
		})
		v.VendorName = ptr.Deref(a.VendorName)
		out = append(out, v)
	}
	return SavedAnalysisList{Analyses: out, Count: len(out)}, nil
}

func (b *directBackend) SaveAnalysis(ctx context.Context, in SaveAnalysisIn) (SavedAnalysis, error) {
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		return b.saveVendorAnalysis(ctx, in)
	}
	tenantID, userID := scope(ctx)
	a, err := analysis.Create(ctx, b.q, b.insight.AnalysisEnqueuer, tenantID, userID,
		analysis.CreateInput{ProjectID: in.ProjectID, Name: in.Name, JobIDs: in.JobIDs})
	var inputErr analysis.InputError
	switch {
	case err == nil:
		return savedAnalysisView(a), nil
	case errors.As(err, &inputErr):
		return SavedAnalysis{}, invalidf("%s", inputErr.Msg)
	default:
		return SavedAnalysis{}, insightNotFound(err)
	}
}

func (b *directBackend) PreviewDeleteSavedAnalysis(ctx context.Context, in DeleteSavedAnalysisIn) (Preview, error) {
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		return b.previewDeleteVendorAnalysis(ctx, in)
	}
	tenantID, _ := scope(ctx)
	a, breakdowns, err := analysis.Get(ctx, b.q, tenantID, in.AnalysisID)
	if err != nil {
		return Preview{}, insightNotFound(err)
	}
	return Preview{
		Summary: fmt.Sprintf("Delete the saved analysis “%s” (%s).", a.Name, a.Status),
		Effects: []string{fmt.Sprintf("Its %d per-job breakdown rows leave the Analyses tab. The project's live analysis is not affected.", len(breakdowns))},
	}, nil
}

func (b *directBackend) DeleteSavedAnalysis(ctx context.Context, in DeleteSavedAnalysisIn) (SavedAnalysisDeleted, error) {
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		return b.deleteVendorAnalysis(ctx, in)
	}
	tenantID, _ := scope(ctx)
	if err := analysis.Delete(ctx, b.q, tenantID, nil, in.AnalysisID); err != nil {
		return SavedAnalysisDeleted{}, insightNotFound(err)
	}
	return SavedAnalysisDeleted{AnalysisID: in.AnalysisID, Deleted: true}, nil
}

// --- Analytics --------------------------------------------------------------

func (b *directBackend) GetProductivity(ctx context.Context, in GetProductivityIn) (ProductivityReport, error) {
	tenantID, _ := scope(ctx)
	out := ProductivityReport{Scope: in.Scope, Rows: []analytics.ProductivityEntry{}, Steps: []analytics.StepProductivityEntry{}}
	switch in.Scope {
	case "org":
		from, to := analytics.DefaultProductivityRange(time.Now())
		if in.From != "" {
			t, err := time.Parse("2006-01-02", in.From)
			if err != nil {
				return ProductivityReport{}, invalidf("'from' must be YYYY-MM-DD")
			}
			from = t
		}
		if in.To != "" {
			t, err := time.Parse("2006-01-02", in.To)
			if err != nil {
				return ProductivityReport{}, invalidf("'to' must be YYYY-MM-DD")
			}
			to = t
		}
		rows, err := analytics.OrgProductivity(ctx, b.q, tenantID, from, to)
		if err != nil {
			return ProductivityReport{}, err
		}
		out.Rows, out.From, out.To = rows, from.Format("2006-01-02"), to.Format("2006-01-02")
	case "project", "project_by_step":
		if in.ProjectID == 0 {
			return ProductivityReport{}, invalidf("project_id is required for scope %s", in.Scope)
		}
		if in.Scope == "project" {
			rows, err := analytics.ProjectProductivity(ctx, b.q, tenantID, in.ProjectID)
			if err != nil {
				return ProductivityReport{}, insightNotFound(err)
			}
			out.Rows = rows
		} else {
			steps, err := analytics.ProjectStepProductivity(ctx, b.q, tenantID, in.ProjectID)
			if err != nil {
				return ProductivityReport{}, insightNotFound(err)
			}
			out.Steps = steps
		}
	default:
		return ProductivityReport{}, invalidf("scope must be org, project or project_by_step")
	}
	return out, nil
}
