package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/segmentprompt"
	"openloc/internal/terminology"
	"openloc/internal/translationmemory"
)

// Building the per-segment user message. The system prompt names which optional
// context each segment carries; this file resolves those values for a batch and
// internal/segmentprompt does the pure JSON work.
//
// Resolution is FIELD-DRIVEN: only the context the prompt asked for is
// resolved, so a prompt without terms runs no glossary query and one
// without tm_match runs no TM lookup. That is what keeps a feature with several
// possible context sources cheap for the common two-field case.
//
// Shared by both LLM paths — QE+APE (aistep_llm.go) and AI-as-MT
// (resolveAIMTEngine) — so the lazy-fetch rules exist in exactly one place.

// segPromptRow is one segment to build a body for. TargetText is empty on the
// MT path (nothing is translated yet).
type segPromptRow struct {
	TranslationID int64
	// SourceText and TargetText are what the model reads, with inline tags
	// as chip labels.
	SourceText string
	TargetText string
	// PlainSource is the source without tags, the text the TM lookup matches
	// on — as the TM phase does, since TM entries hold no chip labels. Empty
	// means SourceText has no tags.
	PlainSource string
	// stored is the row as saved, the texts the QA checks read. Set on the
	// review path only: MT has no translation to check.
	stored segmentprompt.QASegment
}

// indexWait runs a wait once and keeps its result.
type indexWait struct {
	once sync.Once
	err  error
}

// segPromptRenderer builds a batch of per-segment bodies.
type segPromptRenderer struct {
	svc      *Service
	fields   segmentprompt.Fields
	tenantID int64
	// indexWait is the run's one wait for the TM index, shared by batches
	// rendered at once; later batches search as it is. Nil never waits: an
	// editor's MT preview reads the index as it is.
	indexWait *indexWait

	// Lookup inputs, populated only for the fields that need them.
	tmIDs                  []int64
	sourceLang, targetLang string
	tmCfg                  tmMatchConfig
	settingsProfileID      int64
	projectDomain          string
	// tmMatchLimit is how many TM matches each segment carries.
	tmMatchLimit int

	// jobID is the job the QA checks run for; 0 off a job (MT preview).
	jobID int64
	// qaOnce prepares the step's QA check, shared by batches rendered at once,
	// so the rules and the glossary load once per step.
	qaOnce sync.Once
	qaFn   segmentprompt.QAFindingsFunc
	qaErr  error
}

// newSegPromptRenderer resolves what an engine row's system prompt asks for.
// Never nil: every LLM row sends a segment body now, because the source text is
// implied rather than chosen.
func (s *Service) newSegPromptRenderer(
	ctx context.Context, tenantID, jobID int64, prompt db.AiPrompt, mode string,
	project db.Project, targetLang string,
) *segPromptRenderer {
	fields := segmentprompt.FieldsFor(mode, prompt.SegmentContext)
	r := &segPromptRenderer{
		svc:               s,
		fields:            fields,
		tenantID:          tenantID,
		sourceLang:        project.SourceLanguage,
		targetLang:        targetLang,
		settingsProfileID: project.SettingsProfileID,
		projectDomain:     s.systemLabelValue(ctx, tenantID, project, "domain"),
		tmMatchLimit:      max(int(prompt.TmMatchLimit), 1),
		indexWait:         &indexWait{},
		jobID:             jobID,
	}
	if fields.Has(segmentprompt.KeyTMMatch) {
		var assignments []db.LookupSettingsTMsRow
		r.tmIDs, assignments = s.resolveAssignedTMs(ctx, project.SettingsProfileID, project.SourceLanguage, targetLang)
		r.tmCfg = s.resolveTMMatchConfig(ctx, tenantID, project.SettingsProfileID, project.SourceLanguage, targetLang, assignments)
		r.tmCfg.projectID = project.ID
	}
	return r
}

// RenderBatch builds one body per row, index-aligned. Per-field lookups are
// batched across the whole slice (one query for every row's comments, one for
// every row's notes, one for every row's terms) — only tm_match is inherently
// per-row, since it is a similarity search on each source text.
//
// A row whose body resolved to nothing gets a nil entry, so the caller's
// built-in fallback applies instead of an empty `{}` reaching the model.
func (r *segPromptRenderer) RenderBatch(ctx context.Context, rows []segPromptRow) ([]json.RawMessage, error) {
	if r == nil || len(rows) == 0 {
		return nil, nil
	}
	matches, err := r.lookupTMMatches(ctx, rows)
	if err != nil {
		return nil, err
	}
	terms := r.fetchTerms(ctx, rows)
	findings, err := r.qaFindings(ctx, rows)
	if err != nil {
		return nil, err
	}

	out := make([]json.RawMessage, len(rows))
	for i, row := range rows {
		vals := segmentprompt.Values{
			SourceText: row.SourceText,
			TargetText: row.TargetText,
			Terms:      termsAt(terms, i),
			QAFindings: findings[row.stored.TranslationID],
		}
		if m, ok := matches[i]; ok {
			vals.TMMatches = m
		}
		body := segmentprompt.Build(r.fields, vals)
		if segmentprompt.Blank(body) {
			continue
		}
		out[i] = body
	}
	return out, nil
}

// fetchTerms batch-loads the glossary entries matching each row's source
// text, index-aligned with rows: a row may carry no translation id (a text
// translated without a project), so its position is its identity.
//
// One query for the whole batch, not one per segment: every row's n-grams go in
// as a single token set, and the returned terms are mapped back by matching
// each row's own tokens. The alternative — the per-segment lookup the CAT
// sidebar and the QA checker use — would be the batch size queries per request.
func (r *segPromptRenderer) fetchTerms(ctx context.Context, rows []segPromptRow) [][]segmentprompt.Term {
	if !r.fields.Has(segmentprompt.KeyTerms) {
		return nil
	}
	// Per-row token sets, and their union for the query.
	rowTokens := make([]map[string]bool, len(rows))
	seen := make(map[string]bool)
	var all []string
	for i, row := range rows {
		set := make(map[string]bool)
		for _, tok := range terminology.TokenizeSourceText(ctx, row.SourceText, terminology.MaxTermWords) {
			set[tok] = true
			if !seen[tok] {
				seen[tok] = true
				all = append(all, tok)
			}
		}
		rowTokens[i] = set
	}
	if len(all) == 0 {
		return nil
	}

	found, err := r.svc.queries.LookupSettingsTermsByTokens(ctx, db.LookupSettingsTermsByTokensParams{
		SettingsProfileID: r.settingsProfileID,
		SourceLanguage:    r.sourceLang,
		TargetLanguage:    r.targetLang,
		Tokens:            all,
		ProjectDomain:     r.projectDomain,
	})
	if err != nil {
		logging.Warn(ctx, err, "could not load glossary terms — the terms field is omitted",
			"prompt.segment_terms_load_failed")
		return nil
	}

	out := make([][]segmentprompt.Term, len(rows))
	for i := range rows {
		tokens := rowTokens[i]
		// A term matched the batch, not necessarily this row — the query was
		// asked for every row's tokens at once.
		var dedupe map[string]bool
		for _, t := range found {
			if !tokens[strings.ToLower(t.SourceTerm)] {
				continue
			}
			key := t.SourceTerm + "\x00" + t.TargetTerm
			if dedupe == nil {
				dedupe = make(map[string]bool)
			}
			if dedupe[key] {
				continue
			}
			dedupe[key] = true
			out[i] = append(out[i], segmentprompt.Term{
				Source: t.SourceTerm, Target: t.TargetTerm, Status: t.Status,
				Definition: strings.TrimSpace(t.Definition),
				Domain:     strings.TrimSpace(t.Domain),
				Notes:      strings.TrimSpace(t.Notes),
			})
		}
	}
	return out
}

// qaFindings runs the job's QA checks on each row's stored translation, keyed
// by translation id, when the prompt asks for them. A check that cannot run is
// an error, as a failed TM search is: the model never gets a body that
// silently lacks the findings it asked for.
func (r *segPromptRenderer) qaFindings(ctx context.Context, rows []segPromptRow) (map[int64][]segmentprompt.QAFinding, error) {
	if !r.fields.Has(segmentprompt.KeyQA) || r.jobID == 0 {
		return nil, nil
	}
	r.qaOnce.Do(func() {
		if r.svc.qaFindings == nil {
			r.qaErr = errors.New("QA checks are not wired")
			return
		}
		r.qaFn, r.qaErr = r.svc.qaFindings.PromptFindings(ctx, r.jobID, r.tenantID)
	})
	if r.qaErr != nil {
		return nil, fmt.Errorf("prepare QA checks: %w", r.qaErr)
	}
	segs := make([]segmentprompt.QASegment, 0, len(rows))
	for _, row := range rows {
		if row.stored.TranslationID != 0 {
			segs = append(segs, row.stored)
		}
	}
	if len(segs) == 0 {
		return nil, nil
	}
	found, err := r.qaFn(ctx, segs)
	if err != nil {
		return nil, fmt.Errorf("run QA checks: %w", err)
	}
	return found, nil
}

// termsAt is row i's terms; none when the prompt asks for no terms.
func termsAt(terms [][]segmentprompt.Term, i int) []segmentprompt.Term {
	if i < len(terms) {
		return terms[i]
	}
	return nil
}

// lookupTMMatches returns the best fuzzy TM matches for each row, by row
// index, with their scores after penalties, when the prompt asks for them;
// rows with no TM or no hit clearing the threshold are left out. The whole
// batch is one search. A search that cannot run is an error: the model never
// gets a body that silently lacks the match it asked for.
//
// Callers send BOTH halves. The source is the one the model cannot
// otherwise see, and the delta between it and the current source is where a
// fuzzy-match defect lives — a TM source reading "Turn off the device"
// against a segment reading "Do NOT turn off the device" means the inherited
// translation is wrong in the most dangerous possible way, and nothing else
// in the prompt reveals it. The target comes along because the pair is what
// a TM match IS: without it the model cannot tell whether the translation it
// is judging came from this entry or from somewhere else.
func (r *segPromptRenderer) lookupTMMatches(ctx context.Context, rows []segPromptRow) (map[int][]segmentprompt.TMMatch, error) {
	if !r.fields.Has(segmentprompt.KeyTMMatch) || len(r.tmIDs) == 0 {
		return nil, nil
	}
	queries := make([]string, len(rows))
	for i, row := range rows {
		queries[i] = row.PlainSource
		if queries[i] == "" {
			queries[i] = row.SourceText
		}
	}
	if w := r.indexWait; w != nil {
		w.once.Do(func() { w.err = r.svc.waitForTMIndex(ctx, r.tmIDs) })
		if w.err != nil {
			return nil, w.err
		}
	}
	passing, err := r.svc.fuzzyPassing(ctx, r.tenantID, r.tmIDs, r.tmCfg, queries)
	if err != nil {
		logging.Error(ctx, err, "fuzzy TM search for the prompt's TM match failed", "tm-search-unavailable", logging.Count(len(r.tmIDs)))
		return nil, err
	}
	out := make(map[int][]segmentprompt.TMMatch, len(rows))
	for i, lookup := range queries {
		for _, h := range topHits(passing[i], r.tmMatchLimit) {
			out[i] = append(out[i], segmentprompt.TMMatch{
				Source: h.hit.SourceText,
				Target: h.hit.TargetText,
				Score:  int(translationmemory.HitPercent(lookup, h.hit, h.score, nil)),
			})
		}
	}
	return out, nil
}

func translationIDs(rows []segPromptRow) []int64 {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.TranslationID
	}
	return ids
}

// resolveTMMatchConfig reads the profile's TM threshold and penalties, so the
// tm_match field resolves "the TM suggestion" exactly the way the TM phase and
// the editor sidebar do. Falls back to the same 0.75 threshold the TM phase
// uses, and to the default penalties — dropping them on a failed read would
// over-report a penalised hit as a clean one.
func (s *Service) resolveTMMatchConfig(
	ctx context.Context, tenantID, settingsProfileID int64, sourceLang, targetLang string,
	assignments []db.LookupSettingsTMsRow,
) tmMatchConfig {
	cfg := tmMatchConfig{
		tenantID:       tenantID,
		sourceLang:     sourceLang,
		targetLang:     targetLang,
		fuzzyThreshold: translationmemory.DefaultFuzzyThreshold,
		penalties:      translationmemory.DefaultPenalties(),
	}
	profile, err := s.queries.GetTMScopeSettingsProfile(ctx, settingsProfileID)
	if err == nil {
		cfg.fuzzyThreshold = translationmemory.FuzzyThreshold(profile.FuzzyThreshold)
		cfg.penalties = translationmemory.PenaltiesFromProfile(profile)
	}
	return cfg.withTMs(assignments)
}
