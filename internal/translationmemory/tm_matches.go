package translationmemory

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/label"
	"openloc/internal/logging"
	"openloc/internal/placeable"
	"openloc/internal/ptr"
	settingspkg "openloc/internal/settings"
)

// JobTMMatch is one fuzzy TM hit for a job's source segment.
type JobTMMatch struct {
	Score          float64 `json:"score"`
	SourceText     string  `json:"source_text"`
	TargetText     string  `json:"target_text"`
	SourceRichText *string `json:"source_rich_text"`
	TargetRichText *string `json:"target_rich_text"`
	TMName         string  `json:"tm_name"`
	TMID           int64   `json:"tm_id"`
	// Percent is what the Match column shows for this entry after
	// pre-translation or an insert: 101 for an in-context exact match.
	Percent int16 `json:"percent"`
	// Exact marks a byte-identical source with no penalty, the match
	// pre-translation approves; choosing it in the panel approves it too.
	Exact bool `json:"exact"`
	// When the entry was added and last changed, and by whom. A user is the
	// stored label ("Name <email>" for an editor change, a TMX
	// creationid/changeid for an import), without its email unless the caller
	// is a manager, and empty when no person is recorded — as for the creator
	// of every entry the editor wrote.
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedBy string    `json:"updated_by"`
	// Penalties explains how Percent falls short of the text similarity;
	// absent when nothing docked the match.
	Penalties []Penalty `json:"penalties,omitempty"`
	// Pending marks an entry confirmed in this project but not final yet:
	// only this project is offered it until its job completes.
	Pending bool `json:"pending"`
	// Reversed marks an entry of a TM used in the reverse language pair,
	// shown in the project's direction.
	Reversed bool `json:"reversed"`
	// PlaceablesReplaced is how many of the entry's placeables TargetText and
	// TargetRichText took from the segment (placeable.Adapt); absent when the
	// target is the entry's own.
	PlaceablesReplaced int `json:"placeables_replaced,omitempty"`
	// TMEntryID is the matched entry; the panel's insert token carries it.
	TMEntryID int64 `json:"-"`
}

// JobTMMatches returns the best fuzzy TM matches for sourceText across the TMs
// assigned to the job's project for its language pair, scored through the
// same HitScore / HitPercent as pre-translation. translationID names the
// segment looked up for (0: none), which lets an exact match score 101% in
// context. The job, file and project are resolved tenant-scoped;
// pgx.ErrNoRows when any is outside the tenant. A search that cannot run is a
// tmsearch.UnavailableError, never an empty list.
func (h *Handler) JobTMMatches(ctx context.Context, tenantID, jobID int64, sourceText string, translationID int64) ([]JobTMMatch, error) {
	job, err := h.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	file, err := h.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: job.FileID, TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	project, err := h.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: tenantID})
	if err != nil {
		return nil, err
	}

	tmAssignments, err := h.queries.LookupSettingsTMs(ctx, db.LookupSettingsTMsParams{
		SettingsProfileID: project.SettingsProfileID,
		SourceLanguage:    project.SourceLanguage,
		TargetLanguage:    job.TargetLanguage,
	})
	if err != nil {
		return nil, err
	}
	if len(tmAssignments) == 0 {
		return []JobTMMatch{}, nil
	}

	tmIDs := make([]int64, len(tmAssignments))
	for i, a := range tmAssignments {
		tmIDs[i] = a.TmID
	}
	tmNames := make(map[int64]string)
	for _, id := range tmIDs {
		coll, err := h.queries.GetTMCollection(ctx, db.GetTMCollectionParams{ID: id, TenantID: tenantID})
		if err == nil {
			tmNames[id] = coll.Name
		}
	}

	// TM-scope row (the linked TM profile's settings when the project follows
	// one), so the sidebar scores exactly like the pipeline. On a failed read
	// fall back to the default penalties rather than to none — dropping them
	// would over-report every variant match as clean.
	settings, err := h.queries.GetTMScopeSettingsProfile(ctx, project.SettingsProfileID)
	threshold := DefaultFuzzyThreshold
	penalties := DefaultPenalties()
	byTMOrder := false
	if err == nil {
		byTMOrder = settings.TmLookupOrder == settingspkg.TMLookupOrderTMOrder
		threshold = FuzzyThreshold(settings.FuzzyThreshold)
		penalties = PenaltiesFromProfile(settings)
	}
	penalties = penalties.WithTMs(tmAssignments)
	segment := h.segmentContext(ctx, tenantID, job, sourceText, translationID)
	withEmail := false
	if c, ok := auth.ClaimsFromContext(ctx); ok {
		withEmail = auth.IsManagerRole(c.Role)
	}

	lookups := make([]CandidateLookup, len(tmIDs))
	for i, tmID := range tmIDs {
		lookups[i] = CandidateLookup{TMID: tmID, SourceLang: project.SourceLanguage, TargetLang: job.TargetLanguage, Query: sourceText, ProjectID: project.ID,
			Reversed: tmAssignments[i].Reversed}
	}
	if h.catchUp != nil {
		// Without it the lookup still answers, only without the last
		// seconds' changes, as the index follows them anyway.
		if err := h.catchUp.CatchUp(ctx, tmIDs); err != nil && !errors.Is(err, context.Canceled) {
			logging.Warn(ctx, err, "TM matches: could not index the latest TM changes first", "tm-index-catch-up-failed",
				logging.JobID(jobID))
		}
	}
	found, err := FindCandidates(ctx, h.queries, h.finder, tenantID, lookups, FuzzyCandidateLimit)
	if err != nil {
		logging.Error(ctx, err, "TM matches: fuzzy TM search failed", "tm-search-unavailable", logging.JobID(jobID))
		return nil, err
	}

	terms := h.swapTerms(ctx, tenantID, jobID, project, job.TargetLanguage, sourceText, found)

	type dedupKey struct{ src, tgt string }
	matches := []JobTMMatch{}
	seen := make(map[dedupKey]bool)
	for i, tmID := range tmIDs {
		for _, hit := range found[i] {
			key := dedupKey{hit.SourceText, hit.TargetText}
			if seen[key] {
				continue
			}
			score, info := HitScoreInfo(h.scorer, penalties, sourceText, tmID, project.SourceLanguage, job.TargetLanguage, hit)
			if score < float64(threshold) {
				continue
			}
			seen[key] = true
			// The target pre-translation would write: a hit that differs only
			// in placeables and terms takes the segment's.
			adapted := placeable.Adapt(ctx, hit.SourceText, sourceText, project.SourceLanguage,
				hit.TargetText, ptr.Deref(hit.TargetRichText), terms)
			matches = append(matches, JobTMMatch{
				Score:              score,
				SourceText:         hit.SourceText,
				TargetText:         adapted.Text,
				SourceRichText:     hit.SourceRichText,
				TargetRichText:     ptr.NilIfZero(adapted.RichText),
				PlaceablesReplaced: adapted.Replaced,
				TMName:             tmNames[tmID],
				TMID:               tmID,
				TMEntryID:          hit.ID,
				Percent:            HitPercent(sourceText, hit, score, segment),
				Exact:              IsExactHit(sourceText, hit, score),
				Penalties:          penalties.Breakdown(info),
				CreatedAt:          hit.CreatedAt.Time,
				UpdatedAt:          hit.UpdatedAt.Time,
				CreatedBy:          entryUserLabel(hit.CreatedBy, withEmail),
				UpdatedBy:          entryUserLabel(hit.UpdatedBy, withEmail),
				Pending:            hit.Status == db.TmEntryStatusPending,
				Reversed:           hit.Reversed,
			})
		}
	}
	// Candidates were appended TM by TM in priority order, so a stable sort on
	// percent then score keeps ties in TM order (and a 101% above a 100%).
	// Under tm_order the TM position comes first, so the top row is the one
	// pre-translation would have picked.
	tmRank := make(map[int64]int, len(tmIDs))
	for i, id := range tmIDs {
		tmRank[id] = i
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if byTMOrder && matches[i].TMID != matches[j].TMID {
			return tmRank[matches[i].TMID] < tmRank[matches[j].TMID]
		}
		if matches[i].Percent != matches[j].Percent {
			return matches[i].Percent > matches[j].Percent
		}
		return matches[i].Score > matches[j].Score
	})
	if len(matches) > maxMatchesInResponse {
		matches = matches[:maxMatchesInResponse]
	}
	return matches, nil
}

// swapTerms is the terms placeable.Adapt may swap in the hits for sourceText,
// or nil when no hit's source differs from it. On a failed lookup the hits
// keep their own terms: the matches still answer.
func (h *Handler) swapTerms(ctx context.Context, tenantID, jobID int64, project db.Project, targetLang, sourceText string, found [][]Candidate) *placeable.Terms {
	texts := []string{sourceText}
	for _, hits := range found {
		for _, hit := range hits {
			if hit.SourceText != sourceText {
				texts = append(texts, hit.SourceText)
			}
		}
	}
	if len(texts) == 1 {
		return nil
	}
	domain, err := label.ProjectDomain(ctx, h.queries, tenantID, project.ID)
	if err == nil {
		var terms *placeable.Terms
		terms, err = SwapTerms(ctx, h.queries, TermScope{
			SettingsProfileID: project.SettingsProfileID,
			SourceLang:        project.SourceLanguage,
			TargetLang:        targetLang,
			ProjectDomain:     domain,
		}, texts)
		if err == nil {
			return terms
		}
	}
	logging.Warn(ctx, err, "TM matches: could not load the terms; matches keep their own terms", "tm-match-terms-failed",
		logging.JobID(jobID))
	return nil
}

// segmentContext is the neighbour context of the segment the panel looks up
// for, or nil (no 101%) when translationID is 0, belongs to another job, or
// its segment's source is not sourceText.
func (h *Handler) segmentContext(ctx context.Context, tenantID int64, job db.Job, sourceText string, translationID int64) *NeighborContext {
	if translationID <= 0 {
		return nil
	}
	t, err := h.queries.GetTranslationInFileTenant(ctx, db.GetTranslationInFileTenantParams{
		ID: translationID, FileID: job.FileID, TenantID: tenantID,
	})
	if err != nil || t.TargetLanguage != job.TargetLanguage {
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			logging.Warn(ctx, err, "TM matches: segment lookup failed, no in-context match", "tm-matches-context-failed", logging.TranslationID(translationID))
		}
		return nil
	}
	seg, err := h.queries.GetSegment(ctx, t.SegmentID)
	if err != nil {
		logging.Warn(ctx, err, "TM matches: segment source lookup failed, no in-context match", "tm-matches-context-failed", logging.TranslationID(translationID))
		return nil
	}
	if seg.SourceText != sourceText {
		return nil
	}
	nb, err := h.queries.GetSegmentNeighborSources(ctx, db.GetSegmentNeighborSourcesParams{
		SegmentID: t.SegmentID, TargetLanguage: t.TargetLanguage,
	})
	if err != nil {
		logging.Warn(ctx, err, "TM matches: neighbour lookup failed, no in-context match", "tm-matches-context-failed", logging.TranslationID(translationID))
		return nil
	}
	nc := NewNeighborContext(nb.PrevSource, nb.NextSource)
	return &nc
}

// entryUserLabel is a TM entry's stored user label as a caller sees it:
// without the email for a caller who may not see colleagues' emails.
func entryUserLabel(label string, withEmail bool) string {
	if withEmail {
		return label
	}
	return auth.LabelName(label)
}
