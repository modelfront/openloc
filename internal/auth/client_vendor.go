package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// ErrNotClientVendor is the message for a vendor_org_id that names no vendor
// of the caller's organization.
const ErrNotClientVendor = "vendor_org_id must be an active vendor organization of this organization"

// CheckClientVendor verifies vendorID is an approved vendor organization whose
// client is clientTenantID and that takes new work (VendorTakesWork), so a
// client-supplied id cannot hand work to another client's vendor, to an
// ordinary org, or to a vendor it turned off or put on hold. A refusal is a ClientError. In a transaction the
// vendor's row stays share-locked until it ends, so turning the vendor off
// waits for the write the check allowed (and then takes that work back).
func CheckClientVendor(ctx context.Context, q db.Querier, clientTenantID, vendorID int64) (db.Tenant, error) {
	return checkClientVendor(ctx, q, clientTenantID, vendorID, true)
}

// CheckClientVendorKept is CheckClientVendor for a default a step already
// has: the vendor may be on hold (its defaults only skip it), but not turned
// off or another client's. It takes the same share lock.
func CheckClientVendorKept(ctx context.Context, q db.Querier, clientTenantID, vendorID int64) (db.Tenant, error) {
	return checkClientVendor(ctx, q, clientTenantID, vendorID, false)
}

func checkClientVendor(ctx context.Context, q db.Querier, clientTenantID, vendorID int64, newWork bool) (db.Tenant, error) {
	if vendorID <= 0 {
		return db.Tenant{}, httputil.NewClientError(ErrNotClientVendor)
	}
	t, err := q.GetTenantForShare(ctx, vendorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Tenant{}, httputil.NewClientError(ErrNotClientVendor)
	}
	if err != nil {
		return db.Tenant{}, fmt.Errorf("get vendor org: %w", err)
	}
	usable := VendorTakesWork(t)
	if !newWork {
		usable = t.Kind == TenantKindVendor && t.Status == "approved" && !t.VendorDisabledAt.Valid
	}
	if !usable || t.ClientTenantID == nil || *t.ClientTenantID != clientTenantID {
		return db.Tenant{}, httputil.NewClientError(ErrNotClientVendor)
	}
	return t, nil
}

// VendorUsable reports whether a vendor org may get new work: its client has
// not turned it off or put it on hold. Its people keep their access while on
// hold; that is the tenant gate's call, not this.
func VendorUsable(ctx context.Context, q db.Querier, vendorID int64) (bool, error) {
	t, ok, err := vendorTenant(ctx, q, vendorID)
	return ok && !t.VendorDisabledAt.Valid && t.VendorWorkStatus != VendorStatusOnHold, err
}

// VendorReachable reports whether a vendor org may keep work it was given:
// its client has not turned it off. A vendor on hold keeps it.
func VendorReachable(ctx context.Context, q db.Querier, vendorID int64) (bool, error) {
	t, ok, err := vendorTenant(ctx, q, vendorID)
	return ok && !t.VendorDisabledAt.Valid, err
}

func vendorTenant(ctx context.Context, q db.Querier, vendorID int64) (db.Tenant, bool, error) {
	t, err := q.GetTenant(ctx, vendorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Tenant{}, false, nil
	}
	if err != nil {
		return db.Tenant{}, false, fmt.Errorf("get vendor org: %w", err)
	}
	return t, true, nil
}
