package main

import (
	"context"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
)

// The word boundary demos land once each, and their data shows what they are
// for: quick-add can add terms, the ja→en lookup lists each sentence's own
// term, and en→ja QA passes
// the translation that uses ウィンドウ, flags the one that uses the forbidden 窓,
// and leaves 窓口 alone.
func TestHealWordsegDemo_SeedsOnceAndShowsWholeWordTerms(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	tenantID, userID := seedCoreData(ctx, q)
	healWordsegDemo(ctx, q, pool, tenantID, userID)
	healWordsegDemo(ctx, q, pool, tenantID, userID)

	for _, demo := range wordsegDemos {
		if got := projectsNamed(t, q, tenantID, demo.project); got != 1 {
			t.Fatalf("%d %q projects after two runs, want 1", got, demo.project)
		}
	}
	lookup := func(demo wordsegDemo, target, source string) []db.LookupSettingsTermsByTokensRow {
		t.Helper()
		p, ok := findProjectByName(ctx, q, tenantID, demo.project)
		if !ok {
			t.Fatalf("no project %q", demo.project)
		}
		rows, err := q.LookupSettingsTermsByTokens(ctx, db.LookupSettingsTermsByTokensParams{
			SettingsProfileID: p.SettingsProfileID, SourceLanguage: demo.source, TargetLanguage: target,
			Tokens: terminology.TokenizeSourceText(ctx, source, 4),
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	// Quick-add works on the demos: each pair's term base takes new terms.
	for _, demo := range wordsegDemos {
		p, ok := findProjectByName(ctx, q, tenantID, demo.project)
		if !ok {
			t.Fatalf("no project %q", demo.project)
		}
		for _, target := range demo.targets {
			bases, err := q.ListWritableTermBasesForPair(ctx, db.ListWritableTermBasesForPairParams{
				TenantID: tenantID, SettingsProfileID: p.SettingsProfileID, SourceLanguage: demo.source, TargetLanguage: target,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(bases) == 0 {
				t.Errorf("%q: no term base takes new terms for %s→%s, so quick-add is blocked", demo.project, demo.source, target)
			}
		}
	}

	jaEN := wordsegDemos[1]
	for i, want := range []string{"ウィンドウ", "ファイル", "窓口"} {
		var got []string
		for _, r := range lookup(jaEN, "en", jaEN.segments[i].source) {
			got = append(got, r.SourceTerm)
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("ja→en lookup for %q = %v, want [%s]", jaEN.segments[i].source, got, want)
		}
	}

	enJA := wordsegDemos[0]
	check := func(seg int) (terms, forbidden *qa.Issue) {
		s := enJA.segments[seg]
		var rows []qa.TermRow
		for _, r := range lookup(enJA, "ja", s.source) {
			rows = append(rows, qa.TermRow{ConceptID: r.ConceptID, SourceTerm: r.SourceTerm, TargetTerm: r.TargetTerm, Status: r.Status, SourceStatus: r.SourceStatus})
		}
		concepts := qa.GroupConcepts(rows)
		return qa.CheckTerminology(ctx, s.source, s.targets["ja"], concepts, "", "error"), qa.CheckForbiddenTerms(ctx, s.targets["ja"], concepts, "error")
	}
	if terms, forbidden := check(0); terms != nil || forbidden != nil {
		t.Errorf("ウィンドウ in running text: QA %+v %+v, want none", terms, forbidden)
	}
	if terms, forbidden := check(3); terms == nil || forbidden == nil {
		t.Errorf("the forbidden 窓 in running text: QA %+v %+v, want a terminology and a forbidden-term issue", terms, forbidden)
	}
	if _, forbidden := check(4); forbidden != nil {
		t.Errorf("窓口 holds 窓 as part of a longer word: QA %+v, want none", forbidden)
	}
}
