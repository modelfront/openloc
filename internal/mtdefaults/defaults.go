// Package mtdefaults gives a NEW org the MT engines this deployment supplies
// for free, so it can translate before anyone has entered a key.
//
// It runs once, at tenant creation. The rows are the org's from then on, so
// there is deliberately no sweep that revisits
// existing tenants.
//
// Separate from internal/mtengine because that package imports internal/auth
// for request scoping, and the auth package must call this on tenant creation —
// keeping it dependency-light (sqlcgen only) is what breaks the cycle.
package mtdefaults

import (
	"context"
	"fmt"
	"os"
	"strings"

	db "openloc/internal/database/sqlcgen"
)

// Engine types a deployment can supply without any per-tenant credential.
const (
	// TypeMock returns canned text. Provisioned OUTSIDE production only — an
	// engine that invents translations should not be one click from a live
	// project, and its whole purpose is testing the pipeline without a vendor.
	// Its integration's vendor is this server (MockURL).
	TypeMock = "mock"
	// typeLibreTranslate has no integration and no key. A row of it lives
	// only while a router still uses it, and reads as an engine without its
	// integration, not as one that lost its key.
	typeLibreTranslate = "libretranslate"
)

type builtIn struct {
	engineType string
	name       string
	// url is the endpoint the deployment gives the engine, never one a user
	// sets.
	url *string
}

// environment reads ENV directly: this runs at startup AND on every tenant
// creation, from packages that hold no config, and threading it through three
// auth handlers only creates places for the two to disagree. Matches config's
// default.
func environment() string {
	if v := strings.TrimSpace(os.Getenv("ENV")); v != "" {
		return v
	}
	return "development"
}

// engines lists what THIS deployment supplies. An engine
// absent from the list is never created, so the Integrations row for it stays
// hidden — the page shows what exists, not what could.
func engines() []builtIn {
	var out []builtIn
	if MockAvailable() {
		url := MockURL()
		out = append(out, builtIn{engineType: TypeMock, name: "Mock", url: &url})
	}
	return out
}

// Supplied is one engine type this deployment provides without a credential.
type Supplied struct {
	EngineType string
	// ApiUrl is read from the environment, never from a request: a
	// deployment's address must never be a field a user can set.
	ApiUrl *string
}

// Available reports what this deployment supplies right now, for callers that
// must offer only what they can actually build: the MT engine types
// (internal/mtengine), whose deployment-run integrations are buildable only
// while this supplies them.
//
// Environment-dependent by design. A production deployment supplies no mock, so
// no surface can offer to create one — the whole point of keeping the list here
// rather than hardcoding it per page.
func Available() []Supplied {
	out := []Supplied{}
	for _, e := range engines() {
		out = append(out, Supplied{EngineType: e.engineType, ApiUrl: e.url})
	}
	return out
}

// Supplies reports whether engineType is one a deployment supplies, whether
// or not this one supplies it now. An engine of such a type takes its
// endpoint and credential from the deployment and spends no key.
func Supplies(engineType string) bool {
	return engineType == TypeMock || NoIntegration(engineType)
}

// NoIntegration reports whether engineType is one OpenLoc has no integration
// for: a row of it cannot run on any server.
func NoIntegration(engineType string) bool { return engineType == typeLibreTranslate }

// EnsureForTenant gives a NEW tenant the engines this deployment supplies.
//
// Once, at tenant creation, and never again. They are ordinary engines from
// that moment: an org may rename, switch off or delete one, and re-running this
// on every startup would undo a delete — the row would quietly come back and
// the user would be told nothing. A deployment whose address changes
// after a tenant exists therefore does not heal that tenant's row; that is the
// price of the row being the org's to keep.
func EnsureForTenant(ctx context.Context, q db.Querier, tenantID int64) error {
	for _, w := range engines() {
		if err := q.EnsureDeploymentMTEngine(ctx, db.EnsureDeploymentMTEngineParams{
			Name:       w.name,
			EngineType: w.engineType,
			ApiUrl:     w.url,
			TenantID:   tenantID,
		}); err != nil {
			return fmt.Errorf("ensure %s engine for tenant %d: %w", w.engineType, tenantID, err)
		}
	}
	return nil
}
