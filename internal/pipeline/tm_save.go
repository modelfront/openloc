package pipeline

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/translationmemory"
)

// TMReasonSaveToTM is the history reason of an entry the on-demand Save to TM
// overwrote.
const TMReasonSaveToTM = "save_to_tm"

// TMSaveOptions is what a manager picks when running Save to TM.
type TMSaveOptions struct {
	// IncludeUnconfirmed also writes translated segments nobody confirmed.
	IncludeUnconfirmed bool
}

// TMSaveSkipped counts the segments Save to TM left out, by reason.
type TMSaveSkipped struct {
	Empty        int `json:"empty"`         // no source text or no target text
	Unconfirmed  int `json:"unconfirmed"`   // translated, not confirmed, option off
	AutoApproved int `json:"auto_approved"` // approved by an AI step or the assistant, project setting off
	NoWriteTM    int `json:"no_write_tm"`   // would be written, but the language pair has no write TM
}

// TMSaveSummary is the result of one Save to TM run.
type TMSaveSummary struct {
	Written   int `json:"written"`   // segments new to, or changed in, at least one write TM
	Unchanged int `json:"unchanged"` // segments every write TM already held with the same target
	TMWrites  int `json:"tm_writes"` // (segment × TM) writes, unchanged ones included
	// NoWriteTMLanguages are the target languages with no write TM, whose
	// segments are counted in Skipped.NoWriteTM.
	NoWriteTMLanguages []string      `json:"no_write_tm_languages"`
	Skipped            TMSaveSkipped `json:"skipped"`
}

// SaveFileToTM writes a file's segments in the given target languages to the
// project's write TMs as confirmed entries, without touching the workflow.
// Approved segments a person confirmed, here or in an imported bilingual file,
// are always written. Machine approvals (an AI step, the assistant) only when
// the effective TM profile's tm_save_auto_approved setting is on, and unconfirmed
// translations only with opts.IncludeUnconfirmed. Job completion keeps its own,
// stricter rule (SaveApprovedToTM).
//
// The written entries replace this project's pending entries for the same
// sources. An error after trying every segment means some did not reach every
// write TM; the summary still counts what was done.
func (s *Service) SaveFileToTM(ctx context.Context, tenantID, fileID int64, targetLangs []string, opts TMSaveOptions) (TMSaveSummary, error) {
	var sum TMSaveSummary
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return sum, fmt.Errorf("get file: %w", err)
	}
	project, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: tenantID})
	if err != nil {
		return sum, fmt.Errorf("get project: %w", err)
	}
	profile, err := s.queries.GetTMScopeSettingsProfile(ctx, project.SettingsProfileID)
	if err != nil {
		return sum, fmt.Errorf("get settings profile: %w", err)
	}
	sum.NoWriteTMLanguages = []string{}
	var firstErr error
	for _, lang := range targetLangs {
		rows, err := s.queries.ListTranslationsForTMSave(ctx, db.ListTranslationsForTMSaveParams{FileID: fileID, TargetLanguage: lang})
		if err != nil {
			return sum, fmt.Errorf("list translations for TM save: %w", err)
		}
		g := tmWriteGroup{projectID: project.ID, settingsProfileID: project.SettingsProfileID, fileID: fileID,
			sourceLang: project.SourceLanguage, targetLang: lang, status: db.TmEntryStatusConfirmed}
		for _, row := range rows {
			if row.ActiveText == nil || !tmPair(row.SourceText, *row.ActiveText) {
				sum.Skipped.Empty++
				continue
			}
			switch tmSaveKind(row) {
			case tmSaveUnconfirmed:
				if !opts.IncludeUnconfirmed {
					sum.Skipped.Unconfirmed++
					continue
				}
			case tmSaveMachineApproved:
				if !profile.TmSaveAutoApproved {
					sum.Skipped.AutoApproved++
					continue
				}
			}
			g.rows = append(g.rows, newTMEntryWrite(row.ID, row.SegmentID, row.SourceText, *row.ActiveText, row.SourceRichText, row.ActiveRichText))
		}
		if len(g.rows) == 0 {
			continue
		}
		writeTMs, err := s.queries.LookupSettingsWriteTMs(ctx, db.LookupSettingsWriteTMsParams{
			SettingsProfileID: project.SettingsProfileID, SourceLanguage: g.sourceLang, TargetLanguage: lang,
		})
		if err != nil {
			return sum, fmt.Errorf("lookup write TMs: %w", err)
		}
		if len(writeTMs) == 0 {
			sum.Skipped.NoWriteTM += len(g.rows)
			sum.NoWriteTMLanguages = append(sum.NoWriteTMLanguages, lang)
			continue
		}
		unchanged, err := s.countUnchangedInTMs(ctx, writeTMs, g)
		if err != nil {
			return sum, err
		}
		// Unchanged rows are written too: the write promotes this project's
		// pending entry for the source and links the entry to the project.
		res, err := s.writeGroupsToTM(ctx, []tmWriteGroup{g}, TMReasonSaveToTM)
		sum.TMWrites += res.TMSavedCount
		sum.Written += len(g.rows) - unchanged
		sum.Unchanged += unchanged
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return sum, firstErr
}

// countUnchangedInTMs counts the group's segments that every write TM already
// holds as a confirmed entry with the same target. A source repeated in the
// group ends up with its last row's target (the write keeps document order),
// so every row of that source takes the last row's answer. Tags count only when
// the row has them: the write keeps the stored tags when it sends none.
func (s *Service) countUnchangedInTMs(ctx context.Context, writeTMs []int64, g tmWriteGroup) (int, error) {
	last := make(map[string]tmEntryWrite, len(g.rows))
	hashes := make([]string, 0, len(g.rows))
	for _, r := range g.rows {
		h := translationmemory.ContextHash(r.source)
		if _, seen := last[h]; !seen {
			hashes = append(hashes, h)
		}
		last[h] = r
	}
	existing, err := s.queries.ListConfirmedTMEntryHashes(ctx, db.ListConfirmedTMEntryHashesParams{
		TmIds: writeTMs, SourceLanguage: g.sourceLang, TargetLanguage: g.targetLang, SourceHashes: hashes,
	})
	if err != nil {
		return 0, fmt.Errorf("list TM entry hashes: %w", err)
	}
	upToDate := make(map[string]int, len(existing)) // source hash → TMs holding the final target
	for _, e := range existing {
		r := last[e.SourceHash]
		if e.TargetHash != translationmemory.ContextHash(r.target) {
			continue
		}
		if r.targetRich != "" && (e.TargetRichText == nil || *e.TargetRichText != r.targetRich) {
			continue
		}
		upToDate[e.SourceHash]++
	}
	n := 0
	for _, r := range g.rows {
		if upToDate[translationmemory.ContextHash(r.source)] == len(writeTMs) {
			n++
		}
	}
	return n, nil
}

type tmSaveRowKind int

const (
	tmSavePersonApproved tmSaveRowKind = iota
	tmSaveMachineApproved
	tmSaveUnconfirmed
)

// tmSaveKind sorts a translated segment: approved by a person (here or in an
// imported bilingual file) or by a step's scope when the step started,
// approved by a machine (an AI step or the assistant), or not confirmed.
func tmSaveKind(row db.ListTranslationsForTMSaveRow) tmSaveRowKind {
	switch row.Status {
	case db.TranslationStatusAutoApproved:
		return tmSaveMachineApproved
	case db.TranslationStatusApproved:
		if row.ConfirmedVia == "assistant" {
			return tmSaveMachineApproved
		}
		return tmSavePersonApproved
	default:
		return tmSaveUnconfirmed
	}
}
