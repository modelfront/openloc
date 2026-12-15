package extension

import (
	"context"
	"errors"
)

// StoreGate says whether integrations from the Store may run for an
// organization: nil when they may, a *StoreAccessError when the server's
// Store access stopped. Pre-installed and custom integrations never ask it.
type StoreGate func(ctx context.Context, tenantID int64) error

// StoreAccessError refuses a call of an integration from the Store. Its
// message is safe to show.
type StoreAccessError struct{ Msg string }

func (e *StoreAccessError) Error() string { return e.Msg }

// Refusal is the message of a call the server refused before it loaded the
// module: a *StoreAccessError or a *LevelError in err's chain.
func Refusal(err error) (string, bool) {
	var se *StoreAccessError
	if errors.As(err, &se) {
		return se.Msg, true
	}
	var le *LevelError
	if errors.As(err, &le) {
		return le.Error(), true
	}
	return "", false
}

// msgNoStoreGate refuses a Store integration on a runtime that has no gate:
// a server with no Store connection cannot run one.
const msgNoStoreGate = "This integration comes from the OpenLoc Integration Store, and this server has no Store connection, so it does not run. Pre-installed and custom integrations keep working."

// WithStoreGate sets the check that integrations from the Store pass before
// each call. Without one they do not run. Returns rt for chaining.
func (rt *Runtime) WithStoreGate(g StoreGate) *Runtime {
	rt.storeGate = g
	return rt
}

// mayRun refuses c before any module is loaded: an integration that needs a
// newer SDK than this server's, and one from the Store when the gate says no.
func (rt *Runtime) mayRun(ctx context.Context, c Call) error {
	if err := CheckLevel(c.Manifest.SDKLevel); err != nil {
		return err
	}
	if !c.Store {
		return nil
	}
	return rt.gateStore(ctx, c.TenantID)
}

// gateStore is the StoreGate's answer for tenantID; a runtime without a
// gate runs no integration from the Store.
func (rt *Runtime) gateStore(ctx context.Context, tenantID int64) error {
	if rt == nil || rt.storeGate == nil {
		return &StoreAccessError{Msg: msgNoStoreGate}
	}
	return rt.storeGate(ctx, tenantID)
}

// StoreRefusal is why integrations from the Store do not run for tenantID
// now, the message every call of one gets; "" while they run. Any other
// error is a failure to read the state.
func (s *Service) StoreRefusal(ctx context.Context, tenantID int64) (string, error) {
	err := s.rt.gateStore(ctx, tenantID)
	var se *StoreAccessError
	if errors.As(err, &se) {
		return se.Msg, nil
	}
	return "", err
}
