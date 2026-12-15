package qa

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentprompt"
)

// PromptFindings is the QA check an AI prompt's segment context runs on one
// job: the project's rules on each segment's current translation, nothing
// saved, ignored findings left out. The job is looked up scoped to the tenant.
//
// The rules and the glossary load once, here. The returned func may be called
// by several batches at once, so each call gets its own checker over them and
// nothing it touches changes.
func (s *Service) PromptFindings(ctx context.Context, jobID, tenantID int64) (segmentprompt.QAFindingsFunc, error) {
	job, err := s.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("get job: %w", err)
	}
	js, err := s.resolveJobScope(ctx, job, tenantID)
	if err != nil {
		return nil, err
	}
	terms, err := s.loadRunTerms(ctx, js)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, segs []segmentprompt.QASegment) (map[int64][]segmentprompt.QAFinding, error) {
		checker := &JobChecker{s: s, js: js, terms: terms, termsLoaded: true}
		rows := make([]CheckRow, len(segs))
		for i, sg := range segs {
			rows[i] = CheckRow{ID: sg.TranslationID, Source: sg.Source, SourceRich: sg.SourceRich, Target: sg.Target, TargetRich: sg.TargetRich, MaxLength: sg.MaxLength}
		}
		results, err := checker.Check(ctx, rows)
		if err != nil {
			return nil, err
		}
		out := make(map[int64][]segmentprompt.QAFinding, len(results))
		for id, res := range results {
			for _, is := range res.Issues {
				if is.Ignored {
					continue
				}
				out[id] = append(out[id], segmentprompt.QAFinding{Check: is.CheckType, Severity: is.Severity, Message: is.Message})
			}
		}
		return out, nil
	}, nil
}
