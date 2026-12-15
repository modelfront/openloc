package qa

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
)

// CheckRow is one row CheckAndPersist checks: its proposed target and its
// source from the job's own segment.
type CheckRow struct {
	ID                 int64
	Source, SourceRich string
	Target, TargetRich string
	// MaxLength is the segment's limit from the file; 0 when it has none.
	MaxLength int
}

// CheckAndPersist is Check followed by Persist for many rows of the job: the
// glossary is loaded once per checker, the other targets of the rows' sources
// and their stored ignores once per call, and every row's findings are
// replaced in one transaction. The results are keyed by row id.
func (c *JobChecker) CheckAndPersist(ctx context.Context, rows []CheckRow) (map[int64]CheckResult, error) {
	out, w, err := c.check(ctx, rows)
	if err != nil || w == nil {
		return out, err
	}
	if err := c.s.inTx(ctx, func(q db.Querier) error { return w.persist(ctx, q) }); err != nil {
		return nil, err
	}
	return out, nil
}

// Check is CheckAndPersist without the write: the rows' stored findings stay
// as they are.
func (c *JobChecker) Check(ctx context.Context, rows []CheckRow) (map[int64]CheckResult, error) {
	out, _, err := c.check(ctx, rows)
	return out, err
}

// check runs the rules on rows. The write is nil when nothing should be
// persisted: no QA profile, or no rows.
func (c *JobChecker) check(ctx context.Context, rows []CheckRow) (map[int64]CheckResult, *issueWrite, error) {
	out := make(map[int64]CheckResult, len(rows))
	if !c.js.profileAssigned {
		for _, r := range rows {
			out[r.ID] = CheckResult{ProfileAssigned: false}
		}
		return out, nil, nil
	}
	if len(rows) == 0 {
		return out, nil, nil
	}

	lk := batchLookups{}
	if !c.js.rs.empty() {
		terms, err := c.loadTerms(ctx)
		if err != nil {
			return nil, nil, err
		}
		lk.terms = terms
		if c.js.rs.enabled("consistency") {
			qr := make([]qaRow, len(rows))
			for i, r := range rows {
				qr[i] = qaRow{id: r.ID, source: r.Source}
			}
			others, err := c.s.loadOtherTargets(ctx, c.js.sc, qr)
			if err != nil {
				return nil, nil, err
			}
			lk.others = others
		}
	}

	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	ignoredRows, err := c.s.queries.ListIgnoredQAResultsForTranslations(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("list stored QA results: %w", err)
	}
	ignored := make(map[int64]map[string]string)
	for _, ig := range ignoredRows {
		if ignored[ig.TranslationID] == nil {
			ignored[ig.TranslationID] = map[string]string{}
		}
		ignored[ig.TranslationID][ig.CheckType] = ig.Message
	}

	w := &issueWrite{}
	for _, r := range rows {
		var issues []Issue
		if !c.js.rs.empty() {
			issues = c.s.checkSegment(ctx, c.js.rs, c.js.sc, lk, qaRow{id: r.ID, source: r.Source, target: r.Target,
				sourceRich: r.SourceRich, targetRich: r.TargetRich, maxLength: r.MaxLength})
		}
		w.add(r.ID, issues)
		out[r.ID] = CheckResult{Issues: applyIgnored(issues, ignored[r.ID]), ProfileAssigned: true}
	}
	return out, w, nil
}

// loadTerms is the checker's glossary, loaded by the first check that needs
// it. A failed load is retried by the next check.
func (c *JobChecker) loadTerms(ctx context.Context) (*termIndex, error) {
	if !c.termsLoaded {
		terms, err := c.s.loadRunTerms(ctx, c.js)
		if err != nil {
			return nil, err
		}
		c.terms, c.termsLoaded = terms, true
	}
	return c.terms, nil
}
