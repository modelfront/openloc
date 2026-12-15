package analysis

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"openloc/internal/analysisbands"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// LeverageBand holds one band's totals for the live job leverage.
type LeverageBand struct {
	Segments               int32 `json:"segments"`
	Words                  int32 `json:"words"`
	Characters             int32 `json:"characters"`
	SegmentsAutoApproved   int32 `json:"segments_auto_approved"`
	WordsAutoApproved      int32 `json:"words_auto_approved"`
	CharactersAutoApproved int32 `json:"characters_auto_approved"`
	// Needs-review subset — segments in this band with status='needs_review'.
	// The CAT-editor status bar surfaces this as "(N needs review)" so the
	// translator sees at a glance how many segments still need human
	// attention. Always a subset of the band totals; mutually exclusive
	// with the auto_approved subset (status is a single enum, can only
	// be one of needs_review / auto_approved / approved at any moment).
	SegmentsNeedsReview   int32 `json:"segments_needs_review"`
	WordsNeedsReview      int32 `json:"words_needs_review"`
	CharactersNeedsReview int32 `json:"characters_needs_review"`
}

// LeverageFuzzyBand is one of the project's fuzzy bands, the match percents
// it covers and its totals.
type LeverageFuzzyBand struct {
	Min int32 `json:"min"`
	Max int32 `json:"max"`
	LeverageBand
}

// Label is the band's name, such as "85–99%".
func (b LeverageFuzzyBand) Label() string {
	return analysisbands.Band{Min: b.Min, Max: b.Max}.Label()
}

// JobLeverage is the live band breakdown of one job.
type JobLeverage struct {
	JobID          int64        `json:"job_id"`
	TargetLanguage string       `json:"target_language"`
	Tm101          LeverageBand `json:"tm_101"`
	Tm100          LeverageBand `json:"tm_100"`
	// Fuzzy holds the project's fuzzy bands, highest first.
	Fuzzy       []LeverageFuzzyBand `json:"fuzzy"`
	New         LeverageBand        `json:"new"`
	Repetitions LeverageBand        `json:"repetitions"`
}

// LoadJobLeverage computes the live band breakdown of a job of projectID,
// with the bands a new saved analysis of the project would use. The caller
// has checked that the job belongs to tenantID.
func LoadJobLeverage(ctx context.Context, q db.Querier, tenantID, projectID, jobID int64, targetLanguage string) (JobLeverage, error) {
	setup, err := ProjectSetup(ctx, q, projectID, tenantID)
	if err != nil {
		return JobLeverage{}, err
	}
	cuts := setup.Cuts()
	bands, err := q.GetSavedAnalysisBands(ctx, db.GetSavedAnalysisBandsParams{FuzzyCuts: cuts, JobID: jobID})
	if err != nil {
		return JobLeverage{}, fmt.Errorf("compute leverage: %w", err)
	}
	// A second query for the needs-review subset: the totals group by
	// (band, is_auto_approved), and needs_review is a different status that
	// would not compose cleanly into the same GROUP BY.
	needsReview, err := q.GetJobLeverageNeedsReview(ctx, db.GetJobLeverageNeedsReviewParams{FuzzyCuts: cuts, JobID: jobID})
	if err != nil {
		return JobLeverage{}, fmt.Errorf("compute leverage needs-review: %w", err)
	}

	out := JobLeverage{JobID: jobID, TargetLanguage: targetLanguage}
	for _, f := range analysisbands.Empty(cuts) {
		out.Fuzzy = append(out.Fuzzy, LeverageFuzzyBand{Min: f.Min, Max: f.Max})
	}
	for _, b := range bands {
		target := out.band(b.Band, b.FuzzyMin)
		if target == nil {
			continue
		}
		target.Segments += b.Segments
		target.Words += b.Words
		target.Characters += b.Characters
		if b.IsAutoApproved {
			target.SegmentsAutoApproved += b.Segments
			target.WordsAutoApproved += b.Words
			target.CharactersAutoApproved += b.Characters
		}
	}
	for _, b := range needsReview {
		target := out.band(b.Band, b.FuzzyMin)
		if target == nil {
			continue
		}
		target.SegmentsNeedsReview += b.Segments
		target.WordsNeedsReview += b.Words
		target.CharactersNeedsReview += b.Characters
	}
	return out, nil
}

// band is the totals of a band as the queries name it.
func (l *JobLeverage) band(name string, fuzzyMin int32) *LeverageBand {
	switch name {
	case "tm_101":
		return &l.Tm101
	case "tm_100":
		return &l.Tm100
	case "fuzzy":
		for i := range l.Fuzzy {
			if l.Fuzzy[i].Min == fuzzyMin {
				return &l.Fuzzy[i].LeverageBand
			}
		}
	case "new":
		return &l.New
	}
	return nil
}

// HandleJobLeverage implements GET /api/jobs/{jobID}/leverage: the live band
// breakdown of ONE job (LoadJobLeverage), for the CAT-editor status bar.
// Repetitions stay zero here; the editor counts them itself.
func (h *Handler) HandleJobLeverage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)

	jobID, err := strconv.ParseInt(chi.URLParam(r, "jobID"), 10, 64)
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}

	// Tenant scope via the job → file → project → tenant chain, in the same
	// round-trip as the job context the response needs.
	jobCtx, err := h.queries.GetJobForAnalysis(ctx, jobID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httputil.NotFound(w, "job")
			return
		}
		httputil.ServerError(w, "load", "job")
		return
	}
	if jobCtx.TenantID != tenantID {
		httputil.NotFound(w, "job") // don't leak existence across tenants
		return
	}
	out, err := LoadJobLeverage(ctx, h.queries, tenantID, jobCtx.ProjectID, jobID, jobCtx.TargetLanguage)
	if err != nil {
		logging.Error(ctx, err, "computing job leverage failed", "analysis.leverage_failed", logging.JobID(jobID))
		httputil.ServerError(w, "compute", "leverage")
		return
	}
	httputil.Data(w, out)
}
