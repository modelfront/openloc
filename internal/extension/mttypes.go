package extension

import (
	"context"

	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/extsdk"
)

// MTType is an installed MT engine integration, as the engine type an
// organization builds MT engines on.
type MTType struct {
	// EngineType is the engine row's type: a pre-installed integration's id,
	// or "ext:<id>" for the organization's own.
	EngineType string
	// Name is the name people see (Details).
	Name     string
	Manifest extsdk.Manifest
}

// MTTypes lists the MT engine integrations tenantID can build engines on:
// the pre-installed ones, then the organization's own. It reads the
// database only, so it needs no module, store or runtime.
func MTTypes(ctx context.Context, q db.Querier, tenantID int64) ([]MTType, error) {
	server, err := listServer(ctx, q)
	if err != nil {
		return nil, err
	}
	own, err := listOwn(ctx, q, tenantID)
	if err != nil {
		return nil, err
	}
	var out []MTType
	for _, si := range server {
		if HasCapability(si.Manifest, extsdk.CapabilityMT) {
			out = append(out, MTType{EngineType: si.Row.ExtID, Name: si.Row.Name, Manifest: si.Manifest})
		}
	}
	for _, i := range own {
		if HasCapability(i.Manifest, extsdk.CapabilityMT) {
			out = append(out, MTType{EngineType: i.Provider(), Name: i.Name(), Manifest: i.Manifest})
		}
	}
	return out, nil
}
