package translationmemory

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
	"openloc/internal/strdist"
	"openloc/internal/tmsearch"
)

// FuzzyCandidateLimit is how many candidates of one TM a fuzzy lookup
// rescores: the most trigram-similar ones.
const FuzzyCandidateLimit = 30

// Candidate is one TM entry a fuzzy lookup found for a query: Stage 1's
// answer, rescored by HitScore.
type Candidate struct {
	db.GetTMEntriesByIDsRow
	// Score is the pg_trgm trigram similarity of the entry's source to the
	// query: the order candidates come in, and the score of an input the
	// Scorer declines.
	Score float64
	// Reversed: the entry comes from a TM used in the reverse language pair.
	// Its sides are swapped into the project's direction (reversedEntry), so
	// SourceText is what matched and TargetText is the suggestion.
	Reversed bool
}

// CandidateFinder finds the entry ids of fuzzy candidates: the TM search
// index (tmsearch.Client).
type CandidateFinder interface {
	Find(ctx context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error)
}

// CandidateLookup is one query in one TM, for a language pair matched on base
// codes. ProjectID is the project looking: its own pending entries are
// candidates too; 0 finds confirmed entries only. Reversed looks in a TM used
// in the reverse pair; SourceLang and TargetLang stay the project's.
type CandidateLookup struct {
	TMID                   int64
	SourceLang, TargetLang string
	Query                  string
	ProjectID              int64
	Reversed               bool
}

// FindCandidates runs the lookups in tenant tenantID and returns each one's
// candidates, at most limit, most trigram-similar first. The index finds the
// ids; the rows come from Postgres, re-checked against the TM, the tenant, the
// language pair and the lookup's project (visibleTo), and only those at least
// FindRecallThreshold similar to the query stay, so a stale or wrong hit never
// becomes a candidate. tmIDs in lookups must be ones the caller resolved
// tenant-scoped.
//
// A nil finder, an unreachable index, or one still being built is a
// tmsearch.UnavailableError: never an empty answer.
func FindCandidates(ctx context.Context, q db.Querier, f CandidateFinder, tenantID int64, lookups []CandidateLookup, limit int) ([][]Candidate, error) {
	out := make([][]Candidate, len(lookups))
	if len(lookups) == 0 {
		return out, nil
	}
	if f == nil {
		return nil, tmsearch.Unavailable(nil)
	}
	search := make([]tmsearch.Lookup, len(lookups))
	for i, l := range lookups {
		search[i] = tmsearch.Lookup{TenantID: tenantID, TMID: l.TMID, SourceLang: l.SourceLang, TargetLang: l.TargetLang, Query: l.Query, ProjectID: l.ProjectID, Reversed: l.Reversed}
	}
	hits, err := f.Find(ctx, search)
	if err != nil {
		return nil, tmsearch.Unavailable(err)
	}
	rows, err := entriesByTM(ctx, q, tenantID, lookups, hits)
	if err != nil {
		return nil, err
	}
	for i, l := range lookups {
		wantSrc, wantTgt := baseLang(l.SourceLang), baseLang(l.TargetLang)
		var cands []Candidate
		for _, h := range hits[i] {
			row, ok := rows[l.TMID][h.EntryID]
			if !ok || !visibleTo(row, l.ProjectID) {
				continue
			}
			if l.Reversed {
				row = reversedEntry(row)
			}
			if baseLang(row.SourceLanguage) != wantSrc || baseLang(row.TargetLanguage) != wantTgt {
				continue
			}
			// In float32, as pg_trgm's similarity() is: an entry exactly at
			// the threshold (3/10) passes, and equal scores tie the same way.
			if s := float32(strdist.TrigramSimilarity(l.Query, row.SourceText)); s >= FindRecallThreshold {
				cands = append(cands, Candidate{GetTMEntriesByIDsRow: row, Score: float64(s), Reversed: l.Reversed})
			}
		}
		slices.SortStableFunc(cands, func(a, b Candidate) int {
			if c := cmp.Compare(b.Score, a.Score); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		out[i] = cands[:min(len(cands), limit)]
	}
	return out, nil
}

// entriesByTM reads the rows behind every hit, one query per TM.
func entriesByTM(ctx context.Context, q db.Querier, tenantID int64, lookups []CandidateLookup, hits [][]tmsearch.Hit) (map[int64]map[int64]db.GetTMEntriesByIDsRow, error) {
	idsByTM := map[int64][]int64{}
	for i, l := range lookups {
		for _, h := range hits[i] {
			idsByTM[l.TMID] = append(idsByTM[l.TMID], h.EntryID)
		}
	}
	rows := make(map[int64]map[int64]db.GetTMEntriesByIDsRow, len(idsByTM))
	for tmID, ids := range idsByTM {
		slices.Sort(ids)
		found, err := q.GetTMEntriesByIDs(ctx, db.GetTMEntriesByIDsParams{Ids: slices.Compact(ids), TmID: tmID, TenantID: tenantID})
		if err != nil {
			return nil, fmt.Errorf("read TM %d candidates: %w", tmID, err)
		}
		byID := make(map[int64]db.GetTMEntriesByIDsRow, len(found))
		for _, r := range found {
			byID[r.ID] = r
		}
		rows[tmID] = byID
	}
	return rows, nil
}

func baseLang(code string) string { return langcode.BaseLang(langcode.Normalize(code)) }
