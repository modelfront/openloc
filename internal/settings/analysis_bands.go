package settings

import (
	"context"
	"encoding/json"
	"fmt"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
)

// SetAnalysisBands stores a project's or template's own analysis bands with
// their weights; nil follows the organization's. The caller has validated
// the setup.
func SetAnalysisBands(ctx context.Context, q db.Querier, profileID int64, s *analysisbands.Setup) (db.SettingsProfile, error) {
	var raw []byte
	if s != nil {
		var err error
		if raw, err = json.Marshal(s); err != nil {
			return db.SettingsProfile{}, fmt.Errorf("encode analysis bands: %w", err)
		}
	}
	row, err := q.SetSettingsProfileAnalysisBands(ctx, db.SetSettingsProfileAnalysisBandsParams{ID: profileID, AnalysisBands: raw})
	if err != nil {
		return db.SettingsProfile{}, fmt.Errorf("set analysis bands: %w", err)
	}
	return row, nil
}

// CopyAnalysisBands gives the profile profileID the own analysis bands of
// src. A src that follows the organization leaves the profile as it is,
// following too; the profile returned is then nil.
func CopyAnalysisBands(ctx context.Context, q db.Querier, profileID int64, src db.SettingsProfile) (*db.SettingsProfile, error) {
	own, err := analysisbands.ParseOwn(src.AnalysisBands)
	if err != nil || own == nil {
		return nil, err
	}
	row, err := SetAnalysisBands(ctx, q, profileID, own)
	if err != nil {
		return nil, err
	}
	return &row, nil
}
