package assignlimit

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
)

// Options is what a vendor org's admin may pick for their members' limits:
// the client's steps and Domain values the client allowed on the vendor org
// (all of them while its list is any), and the allowed ones no enabled member
// can take, for the admin's warning.
type Options struct {
	Steps   []Value `json:"steps"`
	Domains []Value `json:"domains"`
	// AnyStep and AnyDomain say the client set no list: every value is open.
	AnyStep   bool `json:"any_step"`
	AnyDomain bool `json:"any_domain"`
	// UncoveredSteps and UncoveredDomains are allowed values nobody in the
	// vendor org may take. Only a list the client set counts.
	UncoveredSteps   []Value `json:"uncovered_steps"`
	UncoveredDomains []Value `json:"uncovered_domains"`
}

// VendorOptions reads the options of vendor org vendorID, whose client is
// clientID. It reveals nothing of the client but those names.
func VendorOptions(ctx context.Context, q db.Querier, clientID, vendorID int64) (Options, error) {
	lim, err := LoadLimits(ctx, q, vendorID, nil, clientID, []int64{vendorID})
	if err != nil {
		return Options{}, err
	}
	view := lim.Vendor(vendorID).View()
	out := Options{Steps: view.Steps, Domains: view.Domains, AnyStep: len(view.Steps) == 0, AnyDomain: len(view.Domains) == 0,
		UncoveredSteps: []Value{}, UncoveredDomains: []Value{}}
	if out.AnyStep {
		rows, err := q.ListAllClientStepDefinitions(ctx, clientID)
		if err != nil {
			return Options{}, fmt.Errorf("list step definitions: %w", err)
		}
		for _, r := range rows {
			out.Steps = append(out.Steps, Value{r.ID, r.Name})
		}
	}
	if out.AnyDomain {
		rows, err := q.ListAllClientDomainValues(ctx, clientID)
		if err != nil {
			return Options{}, fmt.Errorf("list domain values: %w", err)
		}
		for _, r := range rows {
			out.Domains = append(out.Domains, Value{r.ID, r.Name})
		}
	}
	gaps, err := q.ListUncoveredVendorLimits(ctx, db.ListUncoveredVendorLimitsParams{ClientTenantID: clientID, VendorTenantID: &vendorID})
	if err != nil {
		return Options{}, fmt.Errorf("list uncovered limits: %w", err)
	}
	for _, g := range gaps {
		if g.Kind == "step" {
			out.UncoveredSteps = append(out.UncoveredSteps, Value{g.ValueID, g.Name})
		} else {
			out.UncoveredDomains = append(out.UncoveredDomains, Value{g.ValueID, g.Name})
		}
	}
	return out, nil
}
