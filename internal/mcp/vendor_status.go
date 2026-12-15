package mcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/vendoraccess"
)

const toolSetVendorStatus = "openloc_set_vendor_status"

// vendorStatusTools sets the status of the caller's vendor orgs.
type vendorStatusTools interface {
	PreviewSetVendorStatus(ctx context.Context, in SetVendorStatusIn) (Preview, error)
	SetVendorStatus(ctx context.Context, in SetVendorStatusIn) (VendorStatusSet, error)
}

type SetVendorStatusIn struct {
	Confirm
	VendorOrgID int64   `json:"vendor_org_id" jsonschema:"the vendor organization, from openloc_list_vendor_orgs (which lists only vendors that take work) or the Vendors list"`
	Status      string  `json:"status" jsonschema:"testing or active (takes new work), on_hold (keeps access and its tasks, takes no new work), disabled (access ends at once and its open tasks come back) or archived (the relationship ended: the same, and hidden from the list by default)"`
	Note        *string `json:"note,omitempty" jsonschema:"an optional note, at most 500 characters"`
	OnHoldUntil *string `json:"on_hold_until,omitempty" jsonschema:"on_hold only: when the hold ends and the vendor is disabled (RFC 3339 date and time, in the future); omit to keep it on hold until someone changes the status"`
}

type VendorStatusSet struct {
	VendorOrgID     int64  `json:"vendor_org_id"`
	Status          string `json:"status"`
	ReturnedTasks   int    `json:"returned_tasks"`
	ClearedDefaults int64  `json:"cleared_defaults"`
}

func registerVendorStatus(s *Server, srv *sdk.Server, tr tier, b Backend) {
	addGuardedTool(s, srv, tr, toolSpec{
		name:  toolSetVendorStatus,
		title: "Set vendor status",
		description: "Set the status of one of your vendor organizations. testing and active take new " +
			"work; on_hold keeps their access and the tasks they have but they get no new tasks, and with " +
			"on_hold_until the vendor is disabled at that time; disabled and archived end their access at " +
			"once and bring their open tasks back to your organization with nobody on them. Only testing " +
			"and active vendors show up when assigning. Owner or admin only. Two calls: the first " +
			"previews, the second (with confirm_token, after the user approves) applies.",
		requireManager:    true,
		requireOwnerAdmin: true,
		destructive:       true,
	}, b.PreviewSetVendorStatus, b.SetVendorStatus)
}

// vendorStatusChange checks in against today.
func vendorStatusChange(in SetVendorStatusIn) (auth.ValidStatusChange, error) {
	c, err := auth.StatusChange{Status: in.Status, Note: in.Note, OnHoldUntil: in.OnHoldUntil}.Validate(time.Now())
	if msg, ok := httputil.AsClientError(err); ok {
		return c, invalidf("%s", msg)
	}
	return c, err
}

// clientVendor is the caller's vendor org vendorID, or errNotFound.
func (b *directBackend) clientVendor(ctx context.Context, vendorID int64) (db.Tenant, error) {
	tenantID, _ := scope(ctx)
	t, err := b.q.GetTenant(ctx, vendorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Tenant{}, errNotFound
	}
	if err != nil {
		return db.Tenant{}, fmt.Errorf("get vendor org: %w", err)
	}
	if t.Kind != auth.TenantKindVendor || t.ClientTenantID == nil || *t.ClientTenantID != tenantID {
		return db.Tenant{}, errNotFound
	}
	return t, nil
}

func (b *directBackend) PreviewSetVendorStatus(ctx context.Context, in SetVendorStatusIn) (Preview, error) {
	c, err := vendorStatusChange(in)
	if err != nil {
		return Preview{}, err
	}
	t, err := b.clientVendor(ctx, in.VendorOrgID)
	if err != nil {
		return Preview{}, err
	}
	var effects []string
	switch {
	case c.EndsAccess():
		effects = []string{
			"Its people lose access at once. The vendor organization and its past work stay.",
			"Its open tasks come back to your organization with nobody on them, and no workflow step keeps it as default vendor.",
			"Setting it to testing or active later gives access back; the tasks stay where they are.",
		}
	case c.Status == auth.VendorStatusOnHold:
		effects = []string{
			"It keeps its access and its open tasks but gets no new tasks, and steps that default to it start with nobody on them.",
		}
		if c.OnHoldUntil.Valid {
			effects = append(effects, "At "+c.OnHoldUntil.Time.UTC().Format("2006-01-02 15:04 UTC")+" it is disabled: its people lose access and its open tasks come back to your organization.")
		}
	default:
		effects = []string{"It takes new work and shows up when assigning."}
		if t.VendorDisabledAt.Valid {
			effects = append(effects, "Its people get their access back; the tasks it lost stay where they are.")
		}
	}
	return Preview{Summary: fmt.Sprintf("Set vendor %q to %s.", t.Name, c.Status), Effects: effects}, nil
}

func (b *directBackend) SetVendorStatus(ctx context.Context, in SetVendorStatusIn) (VendorStatusSet, error) {
	if err := b.needPool("setting a vendor status"); err != nil {
		return VendorStatusSet{}, err
	}
	c, err := vendorStatusChange(in)
	if err != nil {
		return VendorStatusSet{}, err
	}
	tenantID, _ := scope(ctx)
	out, err := vendoraccess.New(b.pool, b.q).SetStatus(ctx, tenantID, in.VendorOrgID, c)
	if errors.Is(err, vendoraccess.ErrNotVendor) {
		return VendorStatusSet{}, errNotFound
	}
	if err != nil {
		return VendorStatusSet{}, err
	}
	return VendorStatusSet{VendorOrgID: in.VendorOrgID, Status: c.Status, ReturnedTasks: out.ReturnedTasks, ClearedDefaults: out.ClearedDefaults}, nil
}
