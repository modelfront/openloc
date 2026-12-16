package appstore

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// msgSharedSendsFeatureUse refuses the switch on a server the Store shares,
// which always counts feature use.
const msgSharedSendsFeatureUse = "A server the Store shares always sends feature use."

// featureUseCache keeps each organization's feature use setting for
// CountsFeatureUse, for gateTTL. gen counts forget calls: a read that
// started before one is not kept.
type featureUseCache struct {
	mu   sync.Mutex
	gen  uint64
	orgs map[int64]featureUseEntry
}

type featureUseEntry struct {
	read time.Time
	on   bool
}

func (c *featureUseCache) forget() {
	c.mu.Lock()
	c.gen++
	c.orgs = nil
	c.mu.Unlock()
}

// CountsFeatureUse reports whether this server counts an organization's
// feature use: always on a server the Store shares, else while that
// organization's setting is on. It reads cached state, so it may run on
// every request.
func (s *Service) CountsFeatureUse(ctx context.Context, tenantID int64) (bool, error) {
	shared, err := s.SharedNow(ctx)
	if err != nil || shared {
		return shared, err
	}
	return s.featureUseOn(ctx, tenantID, time.Now())
}

// featureUseOn is the organization's setting, read at most once per gateTTL.
func (s *Service) featureUseOn(ctx context.Context, tenantID int64, now time.Time) (bool, error) {
	c := &s.featureUse
	c.mu.Lock()
	e, ok := c.orgs[tenantID]
	gen := c.gen
	c.mu.Unlock()
	if ok && now.Sub(e.read) < gateTTL {
		return e.on, nil
	}
	on, err := s.q.GetFeatureUseSetting(ctx, tenantID)
	if err != nil {
		return false, fmt.Errorf("read the feature use setting: %w", err)
	}
	c.mu.Lock()
	if c.gen == gen {
		if c.orgs == nil {
			c.orgs = map[int64]featureUseEntry{}
		}
		c.orgs[tenantID] = featureUseEntry{read: now, on: on}
	}
	c.mu.Unlock()
	return on, nil
}

// FeatureUseState is an organization's feature use setting, for the Store
// page.
type FeatureUseState struct {
	// Send: the server counts the organization's feature use and sends it
	// in the report.
	Send bool `json:"send"`
	// Shared: the Store shares this server, so it always sends feature use
	// and the setting cannot change.
	Shared bool `json:"shared"`
}

// FeatureUse reads an organization's FeatureUseState from fresh state.
func (s *Service) FeatureUse(ctx context.Context, tenantID int64) (FeatureUseState, error) {
	shared, err := s.shared(ctx)
	if err != nil || shared {
		return FeatureUseState{Send: shared, Shared: shared}, err
	}
	on, err := s.q.GetFeatureUseSetting(ctx, tenantID)
	if err != nil {
		return FeatureUseState{}, fmt.Errorf("read the feature use setting: %w", err)
	}
	return FeatureUseState{Send: on}, nil
}

// SetFeatureUse turns an organization's feature use setting on or off on a
// server the Store does not share. Off also deletes the organization's
// counted feature use and active people and zeroes its recorded step counts,
// in the same transaction. A server the Store shares refuses with a
// UserError.
func (s *Service) SetFeatureUse(ctx context.Context, b database.TxBeginner, tenantID int64, on bool) error {
	shared, err := s.shared(ctx)
	if err != nil {
		return err
	}
	if shared {
		return &UserError{Msg: msgSharedSendsFeatureUse}
	}
	defer s.featureUse.forget()
	return database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		if err := q.SetFeatureUseSetting(ctx, db.SetFeatureUseSettingParams{TenantID: tenantID, Send: on}); err != nil {
			return fmt.Errorf("save the feature use setting: %w", err)
		}
		if on {
			return nil
		}
		if err := q.ForgetTenantFeatureUse(ctx, tenantID); err != nil {
			return fmt.Errorf("delete feature use: %w", err)
		}
		return nil
	})
}

// forgetFeatureUseWhileOff deletes, on a server the Store does not share,
// the rows of the organizations whose setting is off that were written after
// the switch went off: a flush whose transaction read the setting before the
// change committed. Each daily run calls it, whatever the Store answers.
func (s *Service) forgetFeatureUseWhileOff(ctx context.Context) {
	shared, err := s.shared(ctx)
	if err == nil && shared {
		return
	}
	if err == nil {
		err = s.q.DeleteOffFeatureUse(ctx)
	}
	if err != nil {
		logging.Warn(ctx, err, "feature use left after the switch went off not deleted", "app-store-feature-use-cleanup-failed")
	}
}
