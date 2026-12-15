package mcp

import (
	"context"
	"errors"
	"fmt"

	"openloc/internal/analysis"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
)

// The saved-analysis tools in a vendor org: the analyses of a client project
// the vendor has tasks in, cut to the vendor's own jobs, and the vendor's
// own runs, which it alone may delete (vendorwork.Service).

// vendorAnalysisView is a vendor's view of one analysis: the client's and
// other vendors' runs carry their vendor's name, the vendor's own carry none.
func vendorAnalysisView(a db.GetVendorAnalysisRow) SavedAnalysis {
	v := savedAnalysisView(db.Analysis{
		ID: a.ID, ProjectID: a.ProjectID, Name: a.Name, Status: a.Status, JobIds: a.JobIds,
		ErrorMessage: a.ErrorMessage, CreatedAt: a.CreatedAt, CompletedAt: a.CompletedAt,
	})
	if !a.Own {
		v.VendorName = ptr.Deref(a.VendorName)
	}
	return v
}

func (b *directBackend) listVendorAnalyses(ctx context.Context, in ListSavedAnalysesIn) (SavedAnalysisList, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return SavedAnalysisList{}, err
	}
	if in.AnalysisID != 0 {
		a, rows, err := svc.GetAnalysis(ctx, in.AnalysisID)
		if err != nil {
			return SavedAnalysisList{}, serviceErr(err, "get vendor analysis")
		}
		if a.ProjectID != in.ProjectID {
			return SavedAnalysisList{}, errNotFound
		}
		v := vendorAnalysisView(a)
		if v.Breakdowns, err = breakdownViews(rows, false); err != nil {
			return SavedAnalysisList{}, err
		}
		return SavedAnalysisList{Analyses: []SavedAnalysis{v}, Count: 1}, nil
	}
	rows, err := svc.ListAnalyses(ctx, in.ProjectID)
	if err != nil {
		return SavedAnalysisList{}, serviceErr(err, "list vendor analyses")
	}
	out := make([]SavedAnalysis, 0, len(rows))
	for _, a := range rows {
		out = append(out, vendorAnalysisView(db.GetVendorAnalysisRow(a)))
	}
	return SavedAnalysisList{Analyses: out, Count: len(out)}, nil
}

func (b *directBackend) saveVendorAnalysis(ctx context.Context, in SaveAnalysisIn) (SavedAnalysis, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return SavedAnalysis{}, err
	}
	a, err := svc.CreateAnalysis(ctx, in.ProjectID, in.Name, in.JobIDs)
	var inputErr analysis.InputError
	switch {
	case err == nil:
		return savedAnalysisView(a), nil
	case errors.As(err, &inputErr):
		return SavedAnalysis{}, invalidf("%s", inputErr.Msg)
	default:
		return SavedAnalysis{}, serviceErr(err, "create vendor analysis")
	}
}

func (b *directBackend) previewDeleteVendorAnalysis(ctx context.Context, in DeleteSavedAnalysisIn) (Preview, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return Preview{}, err
	}
	a, rows, err := svc.GetAnalysis(ctx, in.AnalysisID)
	if err != nil {
		return Preview{}, serviceErr(err, "get vendor analysis")
	}
	if !a.Own {
		return Preview{}, invalidf("only your organization's own analyses can be deleted; this one is %s's", vendorAnalysisOwner(a))
	}
	return Preview{
		Summary: fmt.Sprintf("Delete your analysis “%s” (%s).", a.Name, a.Status),
		Effects: []string{fmt.Sprintf("Its %d per-job breakdown rows leave the project's Analyses tab, for you and for the client.", len(rows))},
	}, nil
}

func vendorAnalysisOwner(a db.GetVendorAnalysisRow) string {
	if a.VendorName != nil {
		return *a.VendorName
	}
	return "the client"
}

func (b *directBackend) deleteVendorAnalysis(ctx context.Context, in DeleteSavedAnalysisIn) (SavedAnalysisDeleted, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return SavedAnalysisDeleted{}, err
	}
	if err := svc.DeleteAnalysis(ctx, in.AnalysisID); err != nil {
		return SavedAnalysisDeleted{}, serviceErr(err, "delete vendor analysis")
	}
	return SavedAnalysisDeleted{AnalysisID: in.AnalysisID, Deleted: true}, nil
}
