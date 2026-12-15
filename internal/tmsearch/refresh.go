package tmsearch

import (
	"context"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v9/esapi"
)

// refreshGap is the least time between two shared refreshes, the index's
// own refresh_interval: lookups that index a change of a moment ago share
// one, so a server never refreshes faster than the index does by itself.
const refreshGap = time.Second

// sharedRefresh runs the refreshes callers need at once. Each caller waits for
// a refresh that starts after it asked; callers that ask while one is pending
// share it. One runs at a time.
type sharedRefresh struct {
	mu      sync.Mutex
	pending *refreshRun

	run       sync.Mutex // held while a refresh is spaced and sent
	lastStart time.Time  // guarded by run
}

type refreshRun struct {
	done chan struct{}
	err  error
}

// beforeSharedRefresh, when set by a test, runs as a shared refresh is sent.
var beforeSharedRefresh func()

// refreshShared makes every write done before the call searchable.
func (c *Client) refreshShared(ctx context.Context) error {
	s := c.shared
	s.mu.Lock()
	r := s.pending
	if r == nil {
		r = &refreshRun{done: make(chan struct{})}
		s.pending = r
		go c.sendShared(r)
	}
	s.mu.Unlock()
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sendShared sends the pending refresh once the one before it is done and
// refreshGap has passed since that one started.
func (c *Client) sendShared(r *refreshRun) {
	s := c.shared
	s.run.Lock()
	defer s.run.Unlock()
	if wait := time.Until(s.lastStart.Add(refreshGap)); wait > 0 {
		time.Sleep(wait)
	}
	s.mu.Lock()
	s.pending = nil // a caller from now on needs the next refresh
	s.mu.Unlock()
	if beforeSharedRefresh != nil {
		beforeSharedRefresh()
	}
	s.lastStart = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), adminTimeout)
	defer cancel()
	// The live index only: lookups search it, and an index being built is
	// left to its own refreshes.
	r.err = c.do(ctx, adminTimeout, esapi.IndicesRefreshRequest{Index: []string{c.alias}}, nil)
	close(r.done)
}
