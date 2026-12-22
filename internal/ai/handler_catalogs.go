package ai

import (
	"context"
	"sync"

	"openloc/internal/errtrack"
)

// catalogView is one vendor's models as the Integrations list shows them.
type catalogView struct {
	models []Model
	err    string
}

// catalogViews reads the models of every provider at once. A cold cache
// fetches each vendor's list, each bounded by lazyFetchTimeout, so the wait
// is the slowest vendor's, not the sum of them all.
func (h *Handler) catalogViews(ctx context.Context, tenantID int64, providers []string) map[string]catalogView {
	out := make(map[string]catalogView, len(providers))
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for _, p := range providers {
		wg.Add(1)
		go func() {
			defer errtrack.Monitor(ctx, "ai", "vendor-list-fanout")
			defer wg.Done()
			v := catalogView{h.catalog.Models(ctx, tenantID, p), h.catalog.FailureReason(tenantID, p)}
			mu.Lock()
			out[p] = v
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
