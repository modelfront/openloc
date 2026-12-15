package appstore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/pkg/storeapi"
)

// gateTTL is how long the state read for StoreGate is reused. Integrations
// are called per batch; the state changes at most once a day.
const gateTTL = 30 * time.Second

// msgStoreStopped refuses a call of an integration from the Store.
const msgStoreStopped = "This integration comes from the OpenLoc Integration Store, and this server's Store access has stopped, so it does not run. Pre-installed and custom integrations keep working. A platform admin sees why on the OpenLoc Integration Store page."

// msgOrgStoreStopped refuses it when the organization's own trial or license
// has ended, on a server we host and share. The organization is then
// read-only as a whole, so the message promises nothing about the others.
const msgOrgStoreStopped = "This integration comes from the OpenLoc Integration Store, and your organization's trial or license has ended, so it does not run."

// gateCache holds the last states StoreGate read: the server's, and each
// organization's own on a server we host and share. The lock guards only
// the maps, never a database read, so one slow read holds up no other
// organization. gen counts forget calls: a read that started before one is
// not kept.
type gateCache struct {
	mu   sync.Mutex
	gen  uint64
	read time.Time
	a    access
	orgs map[int64]orgGate
}

// orgGate is one organization's answer; found is false when the
// organization has none of its own.
type orgGate struct {
	read  time.Time
	found bool
	row   db.GetOrgStoreAccessRow
}

// forget makes the next StoreGate read the states again.
func (c *gateCache) forget() {
	c.mu.Lock()
	c.gen++
	c.read, c.orgs = time.Time{}, nil
	c.mu.Unlock()
}

// StoreGate is the license rule for integrations from the Store
// (extension.StoreGate). They run while Store access holds: a trial or an
// active license, also while the key ran out, until the last access end the
// Store gave, by this server's clock. They stop when the server is expired,
// revoked, unknown to the Store, disconnected or never connected. A server
// we host runs them before its first report too.
//
// On a server we host and share, an organization with an answer of its own
// (a vendor org: its client's) follows that answer instead: its trial or
// license, until its access end.
func (s *Service) StoreGate(ctx context.Context, tenantID int64) error {
	now := time.Now()
	a, err := s.gateAccess(ctx, now)
	if err != nil {
		return err
	}
	if s.isHosted(a) {
		run, err := s.orgStoreRun(ctx, tenantID, now)
		if err != nil {
			return err
		}
		if run != nil && !*run {
			return &extension.StoreAccessError{Msg: msgOrgStoreStopped}
		}
		if run != nil {
			return nil
		}
	}
	if !storeIntegrationsRun(a, now) {
		return &extension.StoreAccessError{Msg: msgStoreStopped}
	}
	return nil
}

// orgStoreRun is the rule for an organization with an answer of its own, on
// a server we host; nil when it has none.
func (s *Service) orgStoreRun(ctx context.Context, tenantID int64, now time.Time) (*bool, error) {
	c := &s.gate
	c.mu.Lock()
	g, ok := c.orgs[tenantID]
	gen := c.gen
	c.mu.Unlock()
	if !ok || now.Sub(g.read) >= gateTTL {
		row, err := s.q.GetOrgStoreAccess(ctx, tenantID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("read organization Store access: %w", err)
		}
		g = orgGate{read: now, found: err == nil, row: row}
		c.mu.Lock()
		if c.gen == gen {
			if c.orgs == nil {
				c.orgs = map[int64]orgGate{}
			}
			c.orgs[tenantID] = g
		}
		c.mu.Unlock()
	}
	if !g.found {
		return nil, nil
	}
	run := usableState(g.row.State) && (!g.row.AccessEndsAt.Valid || now.Before(g.row.AccessEndsAt.Time))
	return &run, nil
}

func (s *Service) gateAccess(ctx context.Context, now time.Time) (access, error) {
	c := &s.gate
	c.mu.Lock()
	if !c.read.IsZero() && now.Sub(c.read) < gateTTL {
		a := c.a
		c.mu.Unlock()
		return a, nil
	}
	gen := c.gen
	c.mu.Unlock()
	a, err := s.access(ctx, now)
	if err != nil {
		return access{}, fmt.Errorf("read Store access: %w", err)
	}
	c.mu.Lock()
	if c.gen == gen {
		c.a, c.read = a, now
	}
	c.mu.Unlock()
	return a, nil
}

// storeIntegrationsRun is the rule of StoreGate for one state.
func storeIntegrationsRun(a access, now time.Time) bool {
	switch a.state {
	case storeapi.StateTrial, storeapi.StateActive, StateKeyRanOut:
		return a.latest == nil || a.latest.AccessEndsAt == nil || now.Before(*a.latest.AccessEndsAt)
	case "":
		return a.hosted
	}
	return false
}
