package assignlimit

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// MaxValues caps each list of one write; a step library or a Domain label
// longer than that is not a list anyone picks from.
const MaxValues = 200

// Input is a whole set of limits to store: step definitions and Domain values
// of the client org. An empty list means any.
type Input struct {
	StepIDs   []int64 `json:"step_definition_ids"`
	DomainIDs []int64 `json:"domain_value_ids"`
}

// ClientOrg is the org whose step library and Domain label tenantID's limits
// come from: its client when it is a vendor org, else itself.
func ClientOrg(ctx context.Context, q db.Querier, tenantID int64) (int64, error) {
	t, err := q.GetLimitOrg(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("get org: %w", err)
	}
	if t.Kind == "vendor" && t.ClientTenantID != nil {
		return *t.ClientTenantID, nil
	}
	return t.ID, nil
}

// ReplaceMember stores a member's whole set of limits in tenantID, in the
// transaction q, and returns what was stored. Every value must be the client
// org's; in a vendor org, also one the client allowed on the vendor org.
// pgx.ErrNoRows when the person is not a member.
func ReplaceMember(ctx context.Context, q db.Querier, tenantID, userID int64, in Input) (View, error) {
	if _, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: tenantID}); err != nil {
		return View{}, err
	}
	client, err := ClientOrg(ctx, q, tenantID)
	if err != nil {
		return View{}, err
	}
	steps, domains, err := resolve(ctx, q, client, in)
	if err != nil {
		return View{}, err
	}
	if client != tenantID {
		if err := withinVendor(ctx, q, client, tenantID, steps, domains); err != nil {
			return View{}, err
		}
	}
	if err := q.DeleteMemberStepLimits(ctx, db.DeleteMemberStepLimitsParams{TenantID: tenantID, UserID: &userID}); err != nil {
		return View{}, fmt.Errorf("clear step limits: %w", err)
	}
	if err := q.DeleteMemberDomainLimits(ctx, db.DeleteMemberDomainLimitsParams{TenantID: tenantID, UserID: &userID}); err != nil {
		return View{}, fmt.Errorf("clear domain limits: %w", err)
	}
	if err := insert(ctx, q, tenantID, &userID, nil, steps, domains); err != nil {
		return View{}, err
	}
	lim, err := LoadLimits(ctx, q, tenantID, []int64{userID}, client, nil)
	if err != nil {
		return View{}, err
	}
	return lim.User(userID).View(), nil
}

// ReplaceVendor stores the whole set of limits clientID sets on its vendor
// org vendorID, in the transaction q. Every value must be the client's.
// pgx.ErrNoRows when vendorID is not one of the client's vendor orgs.
func ReplaceVendor(ctx context.Context, q db.Querier, clientID, vendorID int64, in Input) (View, error) {
	if _, err := q.GetClientVendorOrg(ctx, db.GetClientVendorOrgParams{VendorTenantID: vendorID, ClientTenantID: &clientID}); err != nil {
		return View{}, err
	}
	steps, domains, err := resolve(ctx, q, clientID, in)
	if err != nil {
		return View{}, err
	}
	if err := q.DeleteVendorStepLimits(ctx, db.DeleteVendorStepLimitsParams{ClientTenantID: clientID, VendorTenantID: &vendorID}); err != nil {
		return View{}, fmt.Errorf("clear step limits: %w", err)
	}
	if err := q.DeleteVendorDomainLimits(ctx, db.DeleteVendorDomainLimitsParams{ClientTenantID: clientID, VendorTenantID: &vendorID}); err != nil {
		return View{}, fmt.Errorf("clear domain limits: %w", err)
	}
	if err := insert(ctx, q, clientID, nil, &vendorID, steps, domains); err != nil {
		return View{}, err
	}
	lim, err := LoadLimits(ctx, q, clientID, nil, clientID, []int64{vendorID})
	if err != nil {
		return View{}, err
	}
	return lim.Vendor(vendorID).View(), nil
}

// resolve checks every id names a live step definition (one a person works)
// or a live Domain value of the client org, and returns them.
func resolve(ctx context.Context, q db.Querier, client int64, in Input) ([]Value, []Value, error) {
	stepIDs, domainIDs := distinct(in.StepIDs), distinct(in.DomainIDs)
	if len(stepIDs) > MaxValues || len(domainIDs) > MaxValues {
		return nil, nil, httputil.NewClientError(fmt.Sprintf("give at most %d steps and %d domains", MaxValues, MaxValues))
	}
	var steps, domains []Value
	if len(stepIDs) > 0 {
		rows, err := q.ListClientStepDefinitions(ctx, db.ListClientStepDefinitionsParams{Ids: stepIDs, TenantID: client})
		if err != nil {
			return nil, nil, fmt.Errorf("list step definitions: %w", err)
		}
		if len(rows) != len(stepIDs) {
			return nil, nil, httputil.NewClientError("step_definition_ids must name steps a person works, from the step library")
		}
		for _, r := range rows {
			steps = append(steps, Value{r.ID, r.Name})
		}
	}
	if len(domainIDs) > 0 {
		rows, err := q.ListClientDomainValues(ctx, db.ListClientDomainValuesParams{Ids: domainIDs, TenantID: client})
		if err != nil {
			return nil, nil, fmt.Errorf("list domain values: %w", err)
		}
		if len(rows) != len(domainIDs) {
			return nil, nil, httputil.NewClientError("domain_value_ids must name values of the Domain label")
		}
		for _, r := range rows {
			domains = append(domains, Value{r.ID, r.Name})
		}
	}
	return steps, domains, nil
}

// withinVendor refuses a vendor member's value the client did not allow on
// the vendor org (a list that is not any).
func withinVendor(ctx context.Context, q db.Querier, client, vendorID int64, steps, domains []Value) error {
	lim, err := LoadLimits(ctx, q, vendorID, nil, client, []int64{vendorID})
	if err != nil {
		return err
	}
	allowed := lim.Vendor(vendorID)
	for _, s := range steps {
		if !allowed.steps.allows(s.ID) {
			return httputil.NewClientError(s.Name + " is not among the steps your client allows this organization.")
		}
	}
	for _, d := range domains {
		if !allowed.domains.allows(d.ID) {
			return httputil.NewClientError(d.Name + " is not among the domains your client allows this organization.")
		}
	}
	return nil
}

func insert(ctx context.Context, q db.Querier, tenantID int64, userID, vendorID *int64, steps, domains []Value) error {
	if len(steps) > 0 {
		if err := q.InsertStepLimits(ctx, db.InsertStepLimitsParams{TenantID: tenantID, UserID: userID, VendorTenantID: vendorID, Ids: ids(steps)}); err != nil {
			return fmt.Errorf("insert step limits: %w", err)
		}
	}
	if len(domains) > 0 {
		if err := q.InsertDomainLimits(ctx, db.InsertDomainLimitsParams{TenantID: tenantID, UserID: userID, VendorTenantID: vendorID, Ids: ids(domains)}); err != nil {
			return fmt.Errorf("insert domain limits: %w", err)
		}
	}
	return nil
}

func ids(vs []Value) []int64 {
	out := make([]int64, len(vs))
	for i, v := range vs {
		out[i] = v.ID
	}
	return out
}

func distinct(in []int64) []int64 {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// SetMember is ReplaceMember in a transaction of its own: what the routes,
// the API and the MCP tool call.
func SetMember(ctx context.Context, pool database.TxBeginner, tenantID, userID int64, in Input) (View, error) {
	var out View
	err := database.InTx(ctx, pool, func(_ pgx.Tx, q db.Querier) error {
		var err error
		out, err = ReplaceMember(ctx, q, tenantID, userID, in)
		return err
	})
	return out, err
}

// SetVendor is ReplaceVendor in a transaction of its own.
func SetVendor(ctx context.Context, pool database.TxBeginner, clientID, vendorID int64, in Input) (View, error) {
	var out View
	err := database.InTx(ctx, pool, func(_ pgx.Tx, q db.Querier) error {
		var err error
		out, err = ReplaceVendor(ctx, q, clientID, vendorID, in)
		return err
	})
	return out, err
}
