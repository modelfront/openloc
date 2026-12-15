package job

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mtrouter"
)

// JobResources says which resources the job's project sets up for its
// language pair. The editor's Resources panel tells "nothing set up" apart
// from "set up, but nothing found for this segment".
type JobResources struct {
	TM        bool `json:"tm"`
	TermBase  bool `json:"term_base"`
	MT        bool `json:"mt"`
	QAProfile bool `json:"qa_profile"`
}

// jobResources resolves each flag through the lookups the pipeline, the
// editor and QA use, so the panel never claims a resource they would not use.
func (s *Service) jobResources(ctx context.Context, tenantID, settingsProfileID int64, sourceLang, targetLang string) (JobResources, error) {
	profile, err := s.queries.GetSettingsProfile(ctx, settingsProfileID)
	if err != nil {
		return JobResources{}, fmt.Errorf("settings profile: %w", err)
	}
	tms, err := s.queries.LookupSettingsTMs(ctx, db.LookupSettingsTMsParams{
		SettingsProfileID: settingsProfileID, SourceLanguage: sourceLang, TargetLanguage: targetLang,
	})
	if err != nil {
		return JobResources{}, fmt.Errorf("lookup TMs: %w", err)
	}
	termBase, err := s.queries.HasSettingsTermBaseForPair(ctx, db.HasSettingsTermBaseForPairParams{
		SettingsProfileID: settingsProfileID, SourceLanguage: sourceLang, TargetLanguage: targetLang,
	})
	if err != nil {
		return JobResources{}, fmt.Errorf("lookup term bases: %w", err)
	}
	mt := false
	if profile.MtRouterID != nil {
		ref, err := mtrouter.ResolveEngine(ctx, s.queries, tenantID, *profile.MtRouterID, targetLang)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// The router was deleted: no MT, as for the pipeline.
		case err != nil:
			return JobResources{}, fmt.Errorf("resolve MT router: %w", err)
		default:
			mt = ref.IsSet()
		}
	}
	return JobResources{
		TM:        len(tms) > 0,
		TermBase:  termBase,
		MT:        mt,
		QAProfile: profile.QaProfileID != nil,
	}, nil
}
