package file

import (
	"context"
	"encoding/json"
	"fmt"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/translation"
)

// importedState is a bilingual file's account of one target, mapped onto the
// translation's columns. Upload and re-import both write it.
//
//   - Status: approved when the file confirms the target (auto_approved,
//     or the assistant's approval, when OpenLoc's export marked it so), else
//     needs_review. An imported confirmation is confirmed_via file_import,
//     which keeps it out of TM.
//   - Origin: the file's TM or MT origin (with the TM score); a translator's
//     own text has none; a file that does not say is file_import ("File").
//     A translator's edit of a TM or MT fill keeps that fill's origin and
//     score, with OriginEdited.
//   - Locked: as the file says, also when the target is not confirmed.
type importedState struct {
	Status         db.TranslationStatus
	ConfirmedVia   string
	Origin         db.NullTranslationOrigin
	TMMatchPercent *int16
	OriginEdited   bool
	Locked         bool
	// FromFile: the file had a status for the target and this import applied
	// it (translations.status_from_file), so an SDLXLIFF export may write it
	// back in full.
	FromFile bool
	// Details is the history row's payload: the file's own attributes.
	Details map[string]any
}

func importState(meta *parser.SegmentMeta) importedState {
	s := importedState{
		Status:       db.TranslationStatusNeedsReview,
		ConfirmedVia: translation.ConfirmedViaUser,
		Origin:       db.NullTranslationOrigin{TranslationOrigin: db.TranslationOriginFileImport, Valid: true},
		Details:      map[string]any{},
	}
	if meta == nil {
		return s
	}
	s.FromFile = true
	if meta.Confirmed {
		// OpenLoc's own export marks which kind of approval it was.
		switch meta.Approval {
		case "auto":
			s.Status, s.ConfirmedVia = db.TranslationStatusAutoApproved, translation.ConfirmedViaFileImport
		case "assistant":
			s.Status, s.ConfirmedVia = db.TranslationStatusApproved, translation.ConfirmedViaAssistant
		default:
			s.Status, s.ConfirmedVia = db.TranslationStatusApproved, translation.ConfirmedViaFileImport
		}
	}
	s.Locked = meta.Locked
	switch meta.Origin {
	case parser.MetaOriginTM:
		s.Origin.TranslationOrigin, s.TMMatchPercent = db.TranslationOriginTm, meta.MatchPercent
		s.OriginEdited = meta.Edited
	case parser.MetaOriginMT:
		s.Origin.TranslationOrigin = db.TranslationOriginMt
		s.OriginEdited = meta.Edited
	case parser.MetaOriginHuman:
		s.Origin = db.NullTranslationOrigin{}
	}
	if len(meta.Raw) > 0 {
		s.Details["attributes"] = meta.Raw
	}
	return s
}

// importRow is one element of ImportBilingualTargets' @rows.
type importRow struct {
	SegmentID      int64          `json:"segment_id"`
	Text           string         `json:"text"`
	RichText       *string        `json:"rich_text"`
	Status         string         `json:"status"`
	Origin         *string        `json:"origin"`
	TMMatchPercent *int16         `json:"tm_match_percent"`
	OriginEdited   bool           `json:"origin_edited"`
	Locked         bool           `json:"locked"`
	ConfirmedVia   string         `json:"confirmed_via"`
	StatusFromFile bool           `json:"status_from_file"`
	Details        map[string]any `json:"details"`
}

func newImportRow(segmentID int64, text, richText string, meta *parser.SegmentMeta) importRow {
	s := importState(meta)
	r := importRow{
		SegmentID: segmentID, Text: text, Status: string(s.Status),
		TMMatchPercent: s.TMMatchPercent, OriginEdited: s.OriginEdited, Locked: s.Locked, ConfirmedVia: s.ConfirmedVia,
		StatusFromFile: s.FromFile, Details: s.Details,
	}
	if richText != "" {
		r.RichText = &richText
	}
	if s.Origin.Valid {
		o := string(s.Origin.TranslationOrigin)
		r.Origin = &o
	}
	return r
}

// importTargets writes rows onto the lang translations, with their history,
// in one statement.
func importTargets(ctx context.Context, txq db.Querier, lang string, createdBy int64, rows []importRow) error {
	if len(rows) == 0 {
		return nil
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode %s targets: %w", lang, err)
	}
	if _, err := txq.ImportBilingualTargets(ctx, db.ImportBilingualTargetsParams{
		Rows: raw, TargetLanguage: lang, CreatedBy: createdBy,
	}); err != nil {
		return fmt.Errorf("import %s targets: %w", lang, err)
	}
	return nil
}

// copyTagOnlyTargets gives every tag-only segment the file left without a
// target its source tags as the target, in every target language
// (pipeline.CopyTagOnlyTargets, as pre-translation does). The lock comes
// from the file in the language its targets go to (fileLang).
func copyTagOnlyTargets(ctx context.Context, txq db.Querier, in ingest, fileLang string) error {
	var locked []int64
	for i, seg := range in.segments {
		if parser.TagOnly(seg.Text, seg.RichText) && !seg.HasTarget() && seg.Meta != nil && seg.Meta.Locked {
			locked = append(locked, in.segmentIDs[i])
		}
	}
	uploader := auth.UserIDFromContext(ctx)
	for _, lang := range in.project.TargetLanguages {
		var lockedHere []int64
		if lang == fileLang {
			lockedHere = locked
		}
		if err := pipeline.CopyTagOnlyTargets(ctx, txq, in.file.ID, lang, nil, lockedHere, &uploader); err != nil {
			return err
		}
	}
	return nil
}
