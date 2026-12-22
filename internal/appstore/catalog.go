// License notice: OpenLoc is under the Business Source License. Use for other
// companies needs a commercial license. Removing or bypassing the key check
// does not give a license. Write to licensing@modelfront.com.

package appstore

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"openloc/internal/extension"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// Catalog states, as the store tab shows them.
const (
	// StateConnected: the store answered; Apps lists its integrations.
	StateConnected = "connected"
	// StateNotConnected: this server has no Store connection.
	StateNotConnected = "not_connected"
	// StateRefused: the key ran out, the connection's state allows no store
	// calls, or the store refused the key.
	StateRefused = "refused"
	// StateUnavailable: the store did not answer.
	StateUnavailable = "unavailable"
)

// defaultCatalogTTL is how long a fetched catalog is reused. Listings change
// a few times a day; the tab is opened far more often.
const defaultCatalogTTL = 5 * time.Minute

// failureTTL is how long a store that did not answer, or refused the key, is
// not asked again: during an outage every tab open would otherwise wait for
// the client's timeout.
const failureTTL = 30 * time.Second

// Listing is the catalog as this server sees it.
type Listing struct {
	State   string
	Message string
	Apps    []storeapi.CatalogApp
}

// NotConnectedError is a store call made without usable store access. Its
// message is safe to show.
type NotConnectedError struct {
	State string
	Msg   string
}

func (e *NotConnectedError) Error() string { return e.Msg }

const (
	msgNotConnected = "This server is not connected to the Store. Ask your platform admin to connect it."
	msgUnavailable  = "The Store is not reachable right now. Try again later."
)

// catalogCache holds the last answer for one instance key: a catalog, or the
// state a failed fetch left. One fetch at a time serves every waiting caller.
type catalogCache struct {
	mu      sync.Mutex
	key     string
	fetched time.Time
	listing Listing
	flight  singleflight.Group
}

// Catalog returns the store's listing. A missing connection, a refused key
// or a store that does not answer is a state, never an error; err is only
// for this server's own failures.
func (s *Service) Catalog(ctx context.Context) (Listing, error) {
	key, err := s.InstanceKey(ctx)
	var nc *NotConnectedError
	if errors.As(err, &nc) {
		return Listing{State: nc.State, Message: nc.Msg}, nil
	}
	if err != nil {
		return Listing{}, err
	}
	if l, ok := s.cachedListing(key); ok {
		return l, nil
	}
	ch := s.cache.flight.DoChan(key, func() (any, error) {
		// Detached from the first caller's request, so its cancellation does not
		// fail the others; the client's timeout still bounds it.
		fctx := context.WithoutCancel(ctx)
		cat, err := s.client.Catalog(fctx, key)
		l := Listing{State: StateConnected, Apps: cat.Apps}
		if err == nil {
			// The saved names are a copy: a failed write leaves the last one,
			// and the catalog still answers.
			if serr := extension.SaveCatalog(fctx, s.q, cat.Apps); serr != nil {
				logging.Warn(fctx, serr, "Store listings not saved", "app-store-listings-save-failed")
			}
		} else {
			l = s.refusal(fctx, err)
			if l.State == StateUnavailable {
				logging.Warn(fctx, err, "Store unreachable", "app-store-unreachable")
			}
		}
		s.cache.mu.Lock()
		s.cache.key, s.cache.fetched, s.cache.listing = key, time.Now(), l
		s.cache.mu.Unlock()
		return l, nil
	})
	select {
	case r := <-ch:
		return r.Val.(Listing), nil
	case <-ctx.Done():
		// The caller left (a closed tab) while the store was slow: the same
		// state the store's own silence gives, not a server failure.
		return Listing{State: StateUnavailable, Message: msgUnavailable}, nil
	}
}

// cachedListing is the cached answer for key while it is fresh: a catalog
// for the catalog TTL, a failure for failureTTL.
func (s *Service) cachedListing(key string) (Listing, bool) {
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	if s.cache.key != key || s.cache.fetched.IsZero() {
		return Listing{}, false
	}
	ttl := s.catalogTTL()
	if s.cache.listing.State != StateConnected {
		ttl = min(ttl, failureTTL)
	}
	return s.cache.listing, time.Since(s.cache.fetched) < ttl
}

// refusal turns a failed store call into the state the tab shows.
func (s *Service) refusal(ctx context.Context, err error) Listing {
	if nc := s.keyRefused(ctx, err); nc != nil {
		return Listing{State: nc.State, Message: nc.Msg}
	}
	return Listing{State: StateUnavailable, Message: msgUnavailable}
}

// keyRefused is the error for a store 401 or 403, nil for any other failure.
// A refusal that carries the connection's state is recorded, and read by that
// state, never by its code: an expired or revoked one gets the message
// InstanceKey gives for it, any other one the store's own message.
func (s *Service) keyRefused(ctx context.Context, err error) *NotConnectedError {
	var se *StoreError
	if !errors.As(err, &se) || (se.Status != 401 && se.Status != 403) {
		return nil
	}
	if st := se.Access; st != nil {
		s.recordRefusal(ctx, st)
		if st.State == storeapi.StateExpired || st.State == storeapi.StateRevoked {
			return access{latest: st, state: st.State}.refused(time.Now())
		}
	}
	return &NotConnectedError{State: StateRefused, Msg: se.Message}
}

// App returns one listed integration.
func (s *Service) App(ctx context.Context, appID string) (storeapi.CatalogApp, bool, error) {
	l, err := s.Catalog(ctx)
	if err != nil {
		return storeapi.CatalogApp{}, false, err
	}
	if l.State != StateConnected {
		return storeapi.CatalogApp{}, false, &NotConnectedError{State: l.State, Msg: l.Message}
	}
	for _, a := range l.Apps {
		if a.ID == appID {
			return a, true, nil
		}
	}
	return storeapi.CatalogApp{}, false, nil
}

// Download fetches the signed zip of one version, at most limit bytes. No
// store access is a *NotConnectedError.
func (s *Service) Download(ctx context.Context, appID, version string, limit int64) ([]byte, error) {
	key, err := s.InstanceKey(ctx)
	if err != nil {
		return nil, err
	}
	zip, err := s.client.Download(ctx, key, appID, version, limit)
	if nc := s.keyRefused(ctx, err); nc != nil {
		return nil, nc
	}
	return zip, err
}

// InstanceKey is the saved key while the connection's state allows store
// calls; else a *NotConnectedError that says why, with the license notice.
// The tracker takes the same key. The daily report does not use it, so a
// server whose access ended keeps reporting.
func (s *Service) InstanceKey(ctx context.Context) (string, error) {
	now := time.Now()
	a, err := s.access(ctx, now)
	if err != nil {
		return "", err
	}
	if a.conn == nil || a.conn.InstanceKey == "" || a.state == StateUnknownInstance {
		return "", &NotConnectedError{State: StateNotConnected, Msg: msgNotConnected}
	}
	if !a.usableKey() {
		return "", a.refused(now)
	}
	return a.conn.InstanceKey, nil
}

func (s *Service) catalogTTL() time.Duration {
	if s.cfg.CatalogTTL > 0 {
		return s.cfg.CatalogTTL
	}
	return defaultCatalogTTL
}
