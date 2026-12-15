package translationmemory

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/placeable"
	"openloc/internal/termdomain"
	"openloc/internal/terminology"
)

// TermScope says whose termbases a TM match's terms come from: the settings
// profile's assigned termbases for the language pair, with the project's
// domain. A zero SettingsProfileID means no termbases.
type TermScope struct {
	SettingsProfileID      int64
	SourceLang, TargetLang string
	ProjectDomain          string
}

// SwapTerms loads, in one query, the terms of texts for placeable.Adapt: the
// editor's term lookup over every text at once. Where a source term names
// concepts of several domains, the project's domain wins, as in the editor.
// A source term marked forbidden is no term here, as in QA.
func SwapTerms(ctx context.Context, q db.Querier, scope TermScope, texts []string) (*placeable.Terms, error) {
	if scope.SettingsProfileID == 0 || len(texts) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	var tokens []string
	for _, t := range texts {
		for _, tok := range terminology.TokenizeSourceText(ctx, t, terminology.MaxTermWords) {
			if !seen[tok] {
				seen[tok] = true
				tokens = append(tokens, tok)
			}
		}
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	rows, err := q.LookupSettingsTermsByTokens(ctx, db.LookupSettingsTermsByTokensParams{
		SettingsProfileID: scope.SettingsProfileID,
		SourceLanguage:    scope.SourceLang,
		TargetLanguage:    scope.TargetLang,
		Tokens:            tokens,
		ProjectDomain:     scope.ProjectDomain,
	})
	if err != nil {
		return nil, fmt.Errorf("look up terms: %w", err)
	}
	in := make([]termdomain.Row, len(rows))
	for i, r := range rows {
		in[i] = termdomain.Row{ConceptID: r.ConceptID, SourceTerm: r.SourceTerm, Domain: r.Domain, DomainMatch: r.DomainMatch}
	}
	terms := &placeable.Terms{}
	for i, m := range termdomain.Scope(in) {
		r := rows[i]
		if m.Off || r.SourceStatus == "forbidden" {
			continue
		}
		terms.Add(r.ConceptID, r.SourceTerm, r.TargetTerm, r.Status == "approved")
	}
	return terms, nil
}
