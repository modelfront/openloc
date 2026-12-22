package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/httputil"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/mt"
	"openloc/internal/parser"
	"openloc/internal/segmentation"
	"openloc/internal/segmentationapi"
)

// TextInput is a text to translate on the spot, with a settings profile's
// segmentation, TMs, term bases and MT router, and no project.
type TextInput struct {
	TenantID          int64
	SettingsProfileID int64
	SourceLang        string
	TargetLang        string
	Text              string
	// Domain narrows the term lookup as a project's domain label does.
	Domain string
}

// TextOutput is the translated text and how it was made.
type TextOutput struct {
	Text string
	// EngineName is the MT engine that translated the segments the TMs did
	// not cover; empty when the TMs covered all of them.
	EngineName string
	// AIEngine: that engine is an AI engine, not an MT engine.
	AIEngine bool
	// Segments, TMSegments: how many segments the text had, and how many of
	// them an exact TM match translated.
	Segments, TMSegments int
}

// ErrNoTextEngine is returned when the settings profile has no MT engine for
// the target language and the TMs did not cover the whole text.
var ErrNoTextEngine = errors.New("no machine translation engine for this language")

// TranslateText translates a text without storing anything: it is split
// as a TXT file would be, each segment takes an exact TM match (100%, no
// penalty) when there is one, and the rest go to the profile's MT engine, as
// the MT phase sends them. Nothing reaches a TM, and no project, file or
// segment row is made; an AI engine's tokens are recorded without a project.
// It counts one use of TM when a match translated a segment, and one of MT
// when the engine translated one.
func (s *Service) TranslateText(ctx context.Context, in TextInput) (TextOutput, error) {
	ctx = llmdebug.WithMeta(ctx, llmdebug.Meta{Step: "text"})
	p, segs, err := s.splitText(ctx, in)
	if err != nil {
		return TextOutput{}, err
	}
	out := TextOutput{Segments: len(segs)}
	translated := make(map[string]string, len(segs))

	// Exact TM matches, in the profile's TM priority order.
	sources := make([]string, len(segs))
	for i, seg := range segs {
		sources[i] = seg.Text
	}
	tmIDs, assignments := s.resolveAssignedTMs(ctx, in.SettingsProfileID, in.SourceLang, in.TargetLang)
	if len(tmIDs) > 0 {
		cfg := s.resolveTMMatchConfig(ctx, in.TenantID, in.SettingsProfileID, in.SourceLang, in.TargetLang, assignments)
		for _, tmID := range tmIDs {
			hits, err := s.lookupExactTM(ctx, tmID, cfg, sources)
			if err != nil {
				logging.Warn(ctx, err, "TM lookup for a text failed; translating with MT", "text-tm-lookup-failed", logging.TMID(tmID))
				continue
			}
			for _, seg := range segs {
				if _, done := translated[seg.Key]; done {
					continue
				}
				if h, ok := hits[seg.Text]; ok && h.clean() {
					translated[seg.Key] = h.hit.TargetText
					out.TMSegments++
				}
			}
		}
	}

	// The rest through the MT engine. Each row gets its position as its id:
	// an AI engine names the segments of a batch by id.
	var rows []db.ListUntranslatedByFileRow
	var keys []string
	for i, seg := range segs {
		if _, done := translated[seg.Key]; !done {
			rows = append(rows, db.ListUntranslatedByFileRow{ID: int64(i + 1), SourceText: seg.Text})
			keys = append(keys, seg.Key)
		}
	}
	if len(rows) > 0 {
		engine, results, err := s.translateTextRows(ctx, in, rows)
		if err != nil {
			return TextOutput{}, err
		}
		out.EngineName, out.AIEngine = engine.Name, engine.AIEngineID != 0
		for i, r := range results {
			// An empty answer keeps the source, as the MT phase leaves such a
			// segment untranslated.
			if r.Text == "" {
				r.Text = rows[i].SourceText
			}
			translated[keys[i]] = r.Text
		}
	}

	rebuilt, err := p.Reconstruct([]byte(in.Text), translated)
	if err != nil {
		return TextOutput{}, fmt.Errorf("rebuild text: %w", err)
	}
	out.Text = string(rebuilt)
	if out.TMSegments > 0 {
		s.featureUse.AddRun(ctx, in.TenantID, featureuse.TM)
	}
	if len(rows) > 0 {
		s.featureUse.AddRun(ctx, in.TenantID, featureuse.MT)
	}
	return out, nil
}

// splitText splits the text with the profile's segmentation rules.
func (s *Service) splitText(ctx context.Context, in TextInput) (parser.Parser, []parser.Segment, error) {
	profile, err := s.queries.GetSettingsProfile(ctx, in.SettingsProfileID)
	if err != nil {
		return nil, nil, fmt.Errorf("get settings profile %d: %w", in.SettingsProfileID, err)
	}
	snapshot, err := segmentationapi.Resolve(ctx, s.queries, in.TenantID, profile.SegmentationProfileID, in.SourceLang)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve segmentation rules: %w", err)
	}
	segmenter, err := segmentation.Cached(snapshot.RuleSet)
	if err != nil {
		return nil, nil, fmt.Errorf("compile segmentation rules: %w", err)
	}
	p, err := parser.GetParserWith("txt", parser.ParseOptions{Segmenter: segmenter})
	if err != nil {
		return nil, nil, fmt.Errorf("text parser: %w", err)
	}
	segs, err := p.Parse([]byte(in.Text))
	if err != nil {
		return nil, nil, fmt.Errorf("split text: %w", err)
	}
	return p, segs, nil
}

// translateTextRows sends the rows to the engine the profile's MT router
// picks, a chunk at a time, and returns the engine (Name: the engine's own
// name) and one result per row.
func (s *Service) translateTextRows(ctx context.Context, in TextInput, rows []db.ListUntranslatedByFileRow) (engineRef, []mt.TranslateResult, error) {
	mtc := &aiMTContext{project: db.Project{SettingsProfileID: in.SettingsProfileID, SourceLanguage: in.SourceLang}, preview: true, domain: in.Domain}
	engine, _, _, attributed, skip, err := s.resolveMTEngine(ctx, in.TenantID, in.SettingsProfileID, in.SourceLang, in.TargetLang, mtc)
	var unusable *EngineUnusableError
	if errors.As(err, &unusable) {
		return engineRef{}, nil, httputil.NewClientError(unusable.Error())
	}
	if engine == nil && err != nil && skip == "" {
		return engineRef{}, nil, fmt.Errorf("resolve MT engine: %w", err)
	}
	if engine == nil {
		if err != nil {
			logging.Warn(ctx, err, "no MT engine for a text", "text-no-engine", logging.Langs(in.SourceLang, in.TargetLang)...)
		}
		return engineRef{}, nil, ErrNoTextEngine
	}
	if v := mt.ValidateAssignment(ctx, in.SourceLang, in.TargetLang, engine); v.Rejected {
		return engineRef{}, nil, httputil.NewClientError(mtUnsupportedMessage(engine.Name(), in.SourceLang, in.TargetLang))
	}
	resolvedSource, resolvedTarget := mt.ResolveLocalePair(ctx, in.SourceLang, in.TargetLang, engine)
	results := make([]mt.TranslateResult, 0, len(rows))
	for start := 0; start < len(rows); start += mtChunkSize {
		end := min(start+mtChunkSize, len(rows))
		res, err := retryPassing(ctx, textRetryBackoff, func() ([]mt.TranslateResult, error) {
			res, _, err := s.translateChunk(ctx, engine, nil, resolvedSource, in.TargetLang, resolvedTarget, rows[start:end], start+1, end, len(rows))
			return res, err
		})
		if errors.As(err, &unusable) {
			return engineRef{}, nil, httputil.NewClientError(unusable.Error())
		}
		if stopped := refusedEngine(err, attributed.Name); stopped != nil {
			return engineRef{}, nil, httputil.NewClientError(stopped.Error())
		}
		if err != nil {
			ai.NoteKeyResult(ctx, s.queries, attributed.Key, err)
			if vErr, ok := vendorFailure(err, mtProviderMessage); ok {
				return engineRef{}, nil, vErr
			}
			return engineRef{}, nil, fmt.Errorf("mt: %w", err)
		}
		results = append(results, res...)
	}
	ai.NoteKeyResult(ctx, s.queries, attributed.Key, nil)
	attributed.Name = engine.Name()
	return attributed, results, nil
}

// textRetries and textRetryBackoff: a text is translated while the user
// waits, with no task queue to retry it, so a provider's passing outage (a
// rate limit, a 5xx, a dropped connection) is tried again a few times here.
const (
	textRetries      = 2
	textRetryBackoff = 500 * time.Millisecond
)

// retryPassing runs call, and again after a growing pause while it fails
// with a provider error that passes (passingProviderError) and ctx is live.
// Any other error is returned at once.
func retryPassing[T any](ctx context.Context, backoff time.Duration, call func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		res, err := call()
		if err == nil || !passingProviderError(err) || attempt == textRetries || ctx.Err() != nil {
			return res, err
		}
		select {
		case <-ctx.Done():
			return res, err
		case <-time.After(backoff << attempt):
		}
	}
}

// passingProviderError reports a provider failure that may clear on its own:
// a rate limit, or an outage (a 5xx, a dropped connection). A rejected key or
// an exhausted quota does not.
func passingProviderError(err error) bool {
	var pe *ai.ProviderError
	if !errors.As(err, &pe) {
		return false
	}
	return pe.Kind == ai.ProviderErrRateLimit || !pe.UserFixable()
}
