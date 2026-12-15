package pipeline

import (
	"cmp"
	"context"
	"slices"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/placeable"
	"openloc/internal/timing"
	"openloc/internal/translationmemory"
)

// fuzzyWindow is how many segments the TM phase looks up in one search: one
// _msearch to the index and one Postgres read per TM.
const fuzzyWindow = 200

// IndexWaiter waits until the TM search index holds every queued change of
// some TMs (implemented by *tmsearch.Indexer).
type IndexWaiter interface {
	WaitIndexed(ctx context.Context, tmIDs []int64) error
}

// SetTMSearch wires the TM search index: f finds fuzzy candidates, w waits
// for the TMs' queued changes before a TM phase searches. Returns s for
// chaining.
func (s *Service) SetTMSearch(f translationmemory.CandidateFinder, w IndexWaiter) *Service {
	s.tmFinder, s.tmIndex = f, w
	return s
}

// waitForTMIndex holds a fuzzy search until the index has every change of the
// TMs queued so far, so an import followed at once by pre-translation never
// searches a half-filled index.
func (s *Service) waitForTMIndex(ctx context.Context, tmIDs []int64) error {
	if s.tmIndex == nil {
		return nil
	}
	return s.tmIndex.WaitIndexed(ctx, tmIDs)
}

// scoredHit is one passing TM candidate with its rescored score.
type scoredHit struct {
	hit   translationmemory.Candidate
	score float64
}

// fuzzyPassing looks up every query in every TM of tmIDs in one search and
// returns, per query and per TM (in tmIDs order), the candidates that clear
// the threshold, best score first. Scored through translationmemory.HitScore,
// the scoring the editor's TM panel uses too.
//
// Penalties are charged before the threshold test, so a penalised candidate
// has to clear a slightly higher bar than a clean one, and loses the tiebreak
// against an equally similar unpenalised hit. A search that cannot run is an
// error (tmsearch.UnavailableError), never "no match".
func (s *Service) fuzzyPassing(ctx context.Context, tenantID int64, tmIDs []int64, cfg tmMatchConfig, queries []string) ([][][]scoredHit, error) {
	ctx, done := timing.Start(ctx, timing.StageTMFuzzyLookup)
	lookups := make([]translationmemory.CandidateLookup, 0, len(queries)*len(tmIDs))
	for _, q := range queries {
		for _, tmID := range tmIDs {
			lookups = append(lookups, translationmemory.CandidateLookup{TMID: tmID, SourceLang: cfg.sourceLang, TargetLang: cfg.targetLang, Query: q, ProjectID: cfg.projectID,
				Reversed: cfg.reversed[tmID]})
		}
	}
	found, err := translationmemory.FindCandidates(ctx, s.queries, s.tmFinder, tenantID, lookups, translationmemory.FuzzyCandidateLimit)
	if err != nil {
		done(err)
		return nil, err
	}
	out := make([][][]scoredHit, len(queries))
	for qi, q := range queries {
		out[qi] = make([][]scoredHit, len(tmIDs))
		for ti, tmID := range tmIDs {
			var passing []scoredHit
			for _, hit := range found[qi*len(tmIDs)+ti] {
				score := translationmemory.HitScore(s.scorer, cfg.penalties, q, tmID, cfg.sourceLang, cfg.targetLang, hit)
				if score >= float64(cfg.fuzzyThreshold) {
					passing = append(passing, scoredHit{hit: hit, score: score})
				}
			}
			// Stable, so equal scores keep the candidates' similarity order:
			// the first of two equal candidates wins.
			slices.SortStableFunc(passing, func(a, b scoredHit) int { return cmp.Compare(b.score, a.score) })
			out[qi][ti] = passing
		}
	}
	done(nil)
	return out, nil
}

// bestHit is the best passing hit of one query, trying the TMs in their
// configured priority order: the first TM with a passing candidate wins, so
// TM priority beats a better score in a lower TM.
func bestHit(perTM [][]scoredHit) (scoredHit, bool) {
	for _, hits := range perTM {
		if len(hits) > 0 {
			return hits[0], true
		}
	}
	return scoredHit{}, false
}

// topHits returns up to n passing hits in the order bestHit ranks them: TMs in
// priority order, best score first within a TM. A hit whose target repeats one
// already taken is skipped: the same translation twice tells the model
// nothing new.
func topHits(perTM [][]scoredHit, n int) []scoredHit {
	var out []scoredHit
	seen := map[string]bool{}
	for _, hits := range perTM {
		for _, h := range hits {
			if len(out) >= n {
				return out
			}
			if seen[h.hit.TargetText] {
				continue
			}
			seen[h.hit.TargetText] = true
			out = append(out, h)
		}
	}
	return out
}

// fuzzySwapTerms loads, in one query, the terms placeable.Adapt may swap in
// a window's best hits: the terms of every row whose hit's source differs
// from its own, and of those hits. On a failed lookup the hits keep their own
// terms; the fill goes on.
func (s *Service) fuzzySwapTerms(ctx context.Context, cfg tmMatchConfig, rows []db.ListTMTargetableByFileRow, passing [][][]scoredHit) *placeable.Terms {
	var texts []string
	for i, row := range rows {
		if best, found := bestHit(passing[i]); found && best.hit.SourceText != row.SourceText {
			texts = append(texts, row.SourceText, best.hit.SourceText)
		}
	}
	terms, err := translationmemory.SwapTerms(ctx, s.queries, cfg.terms, texts)
	if err != nil {
		logging.Warn(ctx, err, "fuzzy TM fill: could not load the terms; hits keep their own terms", "tm-match-terms-failed",
			logging.Langs(cfg.sourceLang, cfg.targetLang)...)
		return nil
	}
	return terms
}
