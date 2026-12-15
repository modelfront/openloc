package project

import (
	"context"
	"fmt"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/settings"
)

// SettingsNames are the names of what a project's settings point at, each
// keyed by id, so a read-only view (a portal customer's) renders them
// without an org-wide list. A user is named by display name only, never by
// email: a user without one reads as "". A row of another org is left out;
// a retired one keeps its name.
type SettingsNames struct {
	TMs        map[int64]string `json:"tms"`
	TermBases  map[int64]string `json:"term_bases"`
	QAProfiles map[int64]string `json:"qa_profiles"`
	Templates  map[int64]string `json:"templates"`
	Users      map[int64]string `json:"users"`
	AIRouters  map[int64]string `json:"ai_routers"`
	Vendors    map[int64]string `json:"vendors"`
}

// settingsNames resolves the names behind a project's settings in one
// tenant-scoped query.
func settingsNames(ctx context.Context, q db.Querier, tenantID int64, project db.Project, qaProfileID *int64,
	tms []db.SettingsTmAssignment, terms []db.SettingsTerminologyAssignment, steps []settings.StepWithDeadlines,
) (SettingsNames, error) {
	p := db.ListProjectSettingsNamesParams{TenantID: tenantID}
	for _, a := range tms {
		p.TmIds = append(p.TmIds, a.TmID)
	}
	for _, a := range terms {
		p.TermBaseIds = append(p.TermBaseIds, a.TermBaseID)
	}
	if qaProfileID != nil {
		p.QaProfileIds = []int64{*qaProfileID}
	}
	if project.TemplateID != nil {
		p.TemplateIds = []int64{*project.TemplateID}
	}
	for _, s := range steps {
		if s.DefaultAssignee != nil {
			p.UserIds = append(p.UserIds, *s.DefaultAssignee)
		}
		if s.AiRouterID != nil {
			p.AiRouterIds = append(p.AiRouterIds, *s.AiRouterID)
		}
		if s.DefaultVendorTenantID != nil {
			p.VendorIds = append(p.VendorIds, *s.DefaultVendorTenantID)
		}
	}
	rows, err := q.ListProjectSettingsNames(ctx, p)
	if err != nil {
		return SettingsNames{}, fmt.Errorf("list settings names: %w", err)
	}
	out := SettingsNames{
		TMs: map[int64]string{}, TermBases: map[int64]string{}, QAProfiles: map[int64]string{},
		Templates: map[int64]string{}, Users: map[int64]string{}, AIRouters: map[int64]string{}, Vendors: map[int64]string{},
	}
	byKind := map[string]map[int64]string{
		"tm": out.TMs, "term_base": out.TermBases, "qa_profile": out.QAProfiles, "template": out.Templates,
		"user": out.Users, "ai_router": out.AIRouters, "vendor": out.Vendors,
	}
	for _, r := range rows {
		name := r.Name
		if r.Kind == "user" {
			name = auth.LabelName(name)
		}
		if m, ok := byKind[r.Kind]; ok {
			m[r.ID] = name
		}
	}
	return out, nil
}
