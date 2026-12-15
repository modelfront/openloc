package translationmemory_test

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/strdist"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tmsearch"
	"openloc/internal/translationmemory"
)

// parityFixtures is testdata/fuzzy_parity/fixtures.json: synthetic entries
// (short and long text, punctuation-only and number differences, zh, ja, th,
// an over-cap pair, and distractors in another TM and language pair) and
// queries against them.
type parityFixtures struct {
	Entries []struct {
		TM, Src, Tgt, Source string
	} `json:"entries"`
	Queries []struct {
		Src, Tgt, Query string
	} `json:"queries"`
}

// pgTrgmCandidates is the candidate search the index replaces, run in
// Postgres: every entry whose pg_trgm similarity reaches the recall
// threshold, the 30 most similar, ids with their similarity.
const pgTrgmCandidates = `
SELECT id, similarity(source_text, $1)::float8 AS score
FROM translation_memory
WHERE tm_id = $2
  AND SPLIT_PART(source_language, '-', 1) = SPLIT_PART($3::text, '-', 1)
  AND SPLIT_PART(target_language, '-', 1) = SPLIT_PART($4::text, '-', 1)
  AND similarity(source_text, $1) >= $5
ORDER BY score DESC, id
LIMIT $6`

// The index finds every candidate pg_trgm found, and the candidates the
// lookup keeps are pg_trgm's own, with the same similarity, so the rescored
// best match is the same. Run against every fixture query. Text with a
// combining mark outside Unicode's Alphabetic set (Thai tone marks) keeps the
// same candidates and best match, but not the same similarity values: see
// marksSplitWordsInPg.
//
// Anti-tautology: with tmsearch.CandidateCount at 3 this test fails (the
// index's top 3 by BM25 miss candidates pg_trgm keeps).
func TestIntegrationFuzzyParity_IndexMatchesPgTrgm(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	raw, err := os.ReadFile("testdata/fuzzy_parity/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx parityFixtures
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	tenant := testutil.SeedTenant(t, q, "parity")
	tms := map[string]int64{
		"main":  testutil.SeedTM(t, q, tenant.ID, "Main").ID,
		"other": testutil.SeedTM(t, q, tenant.ID, "Other").ID,
	}
	for _, e := range fx.Entries {
		if _, err := q.InsertTM(ctx, db.InsertTMParams{
			TmID: tms[e.TM], SourceLanguage: e.Src, TargetLanguage: e.Tgt, SourceText: e.Source, TargetText: "t", CreatedBy: "test",
		}); err != nil {
			t.Fatal(err)
		}
	}
	ts := apptest.SetupTMSearch(t, pool)
	ts.Sync(t)

	mainTM := tms["main"]
	for _, fq := range fx.Queries {
		t.Run(fq.Src+":"+fq.Query[:min(len(fq.Query), 40)], func(t *testing.T) {
			pg := pgCandidates(t, ctx, pool, fq.Query, mainTM, fq.Src, fq.Tgt)

			hits, err := ts.Client.Find(ctx, []tmsearch.Lookup{{TenantID: tenant.ID, TMID: mainTM, SourceLang: fq.Src, TargetLang: fq.Tgt, Query: fq.Query}})
			if err != nil {
				t.Fatal(err)
			}
			var found []int64
			for _, h := range hits[0] {
				found = append(found, h.EntryID)
			}
			for _, c := range pg {
				if !slices.Contains(found, c.id) {
					t.Errorf("the index missed entry %d (pg_trgm similarity %.3f) in its top %d", c.id, c.score, tmsearch.CandidateCount)
				}
			}

			cands, err := translationmemory.FindCandidates(ctx, q, ts.Client, tenant.ID,
				[]translationmemory.CandidateLookup{{TMID: mainTM, SourceLang: fq.Src, TargetLang: fq.Tgt, Query: fq.Query}},
				translationmemory.FuzzyCandidateLimit)
			if err != nil {
				t.Fatal(err)
			}
			if marksSplitWordsInPg(fq.Query) {
				var kept []int64
				for _, c := range cands[0] {
					kept = append(kept, c.ID)
				}
				for _, c := range pg {
					if !slices.Contains(kept, c.id) {
						t.Errorf("lookup dropped pg_trgm candidate %d", c.id)
					}
				}
			} else {
				if len(cands[0]) != len(pg) {
					t.Fatalf("lookup kept %d candidates, pg_trgm %d", len(cands[0]), len(pg))
				}
				for i, c := range cands[0] {
					if c.ID != pg[i].id || math.Abs(c.Score-pg[i].score) > 1e-5 {
						t.Errorf("candidate %d: entry %d at %.5f, pg_trgm entry %d at %.5f", i, c.ID, c.Score, pg[i].id, pg[i].score)
					}
				}
			}

			scorer, pen := translationmemory.LevenshteinScorer{}, translationmemory.DefaultPenalties()
			best := func(ids []int64, score func(int64) float64) (int64, float64) {
				var bestID int64
				bestScore := -1.0
				for _, id := range ids {
					if s := score(id); s > bestScore {
						bestID, bestScore = id, s
					}
				}
				return bestID, bestScore
			}
			byID := map[int64]translationmemory.Candidate{}
			var ids []int64
			for _, c := range cands[0] {
				byID[c.ID], ids = c, append(ids, c.ID)
			}
			score := func(id int64) float64 {
				return translationmemory.HitScore(scorer, pen, fq.Query, mainTM, fq.Src, fq.Tgt, byID[id])
			}
			var pgIDs []int64
			for _, c := range pg {
				pgIDs = append(pgIDs, c.id)
			}
			gotID, gotScore := best(ids, score)
			wantID, wantScore := best(pgIDs, score)
			if gotID != wantID || gotScore != wantScore {
				t.Errorf("best rescored match: entry %d at %.4f, pg_trgm's %d at %.4f", gotID, gotScore, wantID, wantScore)
			}
		})
	}
}

// The Go trigram similarity the lookup orders and filters by is pg_trgm's,
// on every fixture pair, CJK and the over-cap texts included; a pair with a
// non-Alphabetic combining mark differs by design (marksSplitWordsInPg).
func TestIntegrationFuzzyParity_TrigramSimilarityMatchesPgTrgm(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	raw, err := os.ReadFile("testdata/fuzzy_parity/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx parityFixtures
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	var queries, sources []string
	for _, fq := range fx.Queries {
		for _, e := range fx.Entries {
			queries, sources = append(queries, fq.Query), append(sources, e.Source)
		}
	}
	rows, err := pool.Query(context.Background(), `SELECT similarity(q, s)::float8 FROM unnest($1::text[], $2::text[]) AS p(q, s)`, queries, sources)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var want float64
		if err := rows.Scan(&want); err != nil {
			t.Fatal(err)
		}
		if marksSplitWordsInPg(queries[i]) || marksSplitWordsInPg(sources[i]) {
			i++
			continue
		}
		if got := strdist.TrigramSimilarity(queries[i], sources[i]); math.Abs(got-want) > 1e-5 {
			t.Errorf("similarity(%q, %q): Go %.6f, pg_trgm %.6f", queries[i], sources[i][:min(len(sources[i]), 60)], got, want)
		}
		i++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if i != len(queries) {
		t.Fatalf("compared %d pairs, want %d", i, len(queries))
	}
}

type pgCandidate struct {
	id    int64
	score float64
}

func pgCandidates(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, tmID int64, src, tgt string) []pgCandidate {
	t.Helper()
	rows, err := pool.Query(ctx, pgTrgmCandidates, query, tmID, src, tgt,
		translationmemory.FindRecallThreshold, translationmemory.FuzzyCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []pgCandidate
	for rows.Next() {
		var c pgCandidate
		if err := rows.Scan(&c.id, &c.score); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// marksSplitWordsInPg reports text whose words pg_trgm cuts differently: it
// takes word characters from the database's C library, which follows Unicode's
// Alphabetic property, so a combining mark outside it (Thai tone marks such as
// U+0E49) ends a word there. strdist and the index keep every combining mark
// inside its word, independent of the database's C library.
func marksSplitWordsInPg(s string) bool {
	for _, r := range s {
		if unicode.IsMark(r) && !unicode.Is(unicode.Other_Alphabetic, r) {
			return true
		}
	}
	return false
}
