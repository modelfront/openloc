package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Setup is what a portal user picks for a request: an org setup. ID is the
// template id; its languages limit the request's.
type Setup struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
	// Kind is KindAI or KindHuman.
	Kind string `json:"kind"`
	// Automated reports whether a step runs on its own, AI or machine
	// translation; a human setup with one is AI and human.
	Automated bool `json:"automated"`
	// Text reports whether the setup also translates pasted text.
	Text bool `json:"text"`
	// Engines are the engines its MT router and its AI steps' routers may
	// use, one per provider.
	Engines []Engine `json:"engines"`
	Languages
}

// Engine is one engine a setup may use: its provider (an MT engine's type or
// an AI vendor, the keys the app's provider marks use) and its name.
type Engine struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

// use is what a setup is picked for.
type use int

const (
	forFiles use = iota
	forText
)

// humanAllowed reports whether the caller may use a setup with a human step:
// a manager always, a customer by their own right or, without one, the org's
// domain setting.
func (s *Service) humanAllowed(ctx context.Context, tenantID, userID int64) (bool, error) {
	if claims, ok := auth.ClaimsFromContext(ctx); ok && auth.IsManagerRole(claims.Role) {
		return true, nil
	}
	human, err := s.q.GetPortalRights(ctx, db.GetPortalRightsParams{TenantID: tenantID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get portal rights: %w", err)
	}
	return human, nil
}

// offered returns the org setups the caller may pick, in the admin's order: a
// human one only with the right to it.
func (s *Service) offered(ctx context.Context, tenantID, userID int64) ([]OrgSetup, error) {
	org, err := s.orgSetups(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	human, err := s.humanAllowed(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if human {
		return org, nil
	}
	return slices.DeleteFunc(org, func(o OrgSetup) bool { return o.Kind == KindHuman }), nil
}

// ListSetups returns the setups the user may pick, in the admin's order.
func (s *Service) ListSetups(ctx context.Context, tenantID, userID int64) ([]Setup, error) {
	org, err := s.offered(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	engines, err := s.setupEngines(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Setup, 0, len(org))
	for _, o := range org {
		out = append(out, Setup{ID: o.TemplateID, Name: o.Label, IsDefault: o.IsDefault, Kind: o.Kind, Automated: o.Automated, Text: o.Text,
			Engines: engines.of(o.TemplateID), Languages: o.Languages})
	}
	return out, nil
}

// engineMap holds the engines of each published setup, by template id.
type engineMap map[int64][]Engine

// of returns a setup's engines, an empty list when it has none.
func (m engineMap) of(templateID int64) []Engine {
	if list := m[templateID]; list != nil {
		return list
	}
	return []Engine{}
}

// setupEngines returns the engines each published setup's MT router and its
// AI steps' routers may use, one per provider: an org may run several engines
// of one vendor.
func (s *Service) setupEngines(ctx context.Context, tenantID int64) (engineMap, error) {
	rows, err := s.q.ListPortalSetupEngines(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list setup engines: %w", err)
	}
	engines := engineMap{}
	for _, r := range rows {
		list := engines[r.TemplateID]
		if slices.ContainsFunc(list, func(e Engine) bool { return e.Provider == r.Provider }) {
			continue
		}
		engines[r.TemplateID] = append(list, Engine{Provider: r.Provider, Name: r.Name})
	}
	return engines, nil
}

// resolveSetup picks the template a request uses: setupID when it is one the
// caller may pick, and with setupID 0 their last choice, else the org
// default, else the first one that fits. A setup the caller may not pick
// reads as not found.
func (s *Service) resolveSetup(ctx context.Context, tenantID, userID, setupID int64, u use) (db.Template, error) {
	org, err := s.offered(ctx, tenantID, userID)
	if err != nil {
		return db.Template{}, err
	}
	if setupID != 0 {
		i := slices.IndexFunc(org, func(o OrgSetup) bool { return o.TemplateID == setupID })
		if i < 0 {
			return db.Template{}, httputil.NewClientError("portal setup not found")
		}
		if err := usable(org[i], u); err != nil {
			return db.Template{}, err
		}
		return s.template(ctx, tenantID, setupID)
	}
	last, err := s.q.GetPortalUserPref(ctx, db.GetPortalUserPrefParams{TenantID: tenantID, UserID: userID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return db.Template{}, fmt.Errorf("get last setup: %w", err)
	}
	// The last choice first, then the org default, then the admin's order.
	slices.SortStableFunc(org, func(a, b OrgSetup) int {
		rank := func(o OrgSetup) int {
			switch {
			case last != nil && o.TemplateID == *last:
				return 0
			case o.IsDefault:
				return 1
			}
			return 2
		}
		return rank(a) - rank(b)
	})
	for _, o := range org {
		if usable(o, u) == nil {
			return s.template(ctx, tenantID, o.TemplateID)
		}
	}
	if u == forText {
		return db.Template{}, httputil.NewClientError("no portal setup translates text; send a file, or ask your admin")
	}
	return db.Template{}, httputil.NewClientError("no portal setup is ready to use; ask your admin")
}

// usable refuses a setup that cannot do what it is picked for.
func usable(o OrgSetup, u use) error {
	if o.missingRouter {
		return httputil.NewClientError(fmt.Sprintf("template %q has no MT router", o.TemplateName))
	}
	if u == forText && !o.Text {
		return httputil.NewClientError(fmt.Sprintf("portal setup %q translates files only", o.Label))
	}
	return nil
}

func (s *Service) template(ctx context.Context, tenantID, id int64) (db.Template, error) {
	tmpl, err := s.q.GetTemplate(ctx, db.GetTemplateParams{ID: id, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Template{}, httputil.NewClientError("portal setup not found")
	}
	if err != nil {
		return db.Template{}, fmt.Errorf("get template: %w", err)
	}
	return tmpl, nil
}

// isRefusal reports whether err refuses the caller's input (a 4xx), as
// opposed to a failure of the server.
func isRefusal(err error) bool {
	var coded httputil.CodedError
	if errors.As(err, &coded) {
		return true
	}
	_, client := httputil.AsClientError(err)
	_, forbidden := httputil.AsForbiddenError(err)
	return client || forbidden
}
