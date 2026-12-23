package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"openloc/internal/limiter"
	"openloc/internal/trialcredit"
)

// keySlots bounds the provider requests in flight per vendor key across the
// process: every batch of every run with one key waits for one of
// llmConcurrency slots, so concurrent steps and workers cannot multiply the
// load a key sees. Keys are held only as hashes.
var keySlots = &keyLimiter{limiter.NewSlots(llmConcurrency)}

// creditConcurrency bounds the requests in flight on the trial AI credit for
// the whole process. Every trial runs on one model account, so together they
// take at most what four keys would.
const creditConcurrency = 4 * llmConcurrency

var creditSlots = make(chan struct{}, creditConcurrency)

type keyLimiter struct{ slots *limiter.Slots }

// acquire waits for a slot of cc's key, and on the trial AI credit then for
// one of the credit's own. It returns their release; an error when ctx ends
// first.
func (l *keyLimiter) acquire(ctx context.Context, cc callConfig) (func(), error) {
	id := cc.provider + "\x00" + cc.baseURL + "\x00" + cc.apiKey
	if cc.apiKey == "" {
		// The trial AI credit has no key: each organization gets its own slots.
		id += "\x00" + strconv.FormatInt(cc.tenantID, 10)
	}
	sum := sha256.Sum256([]byte(id))
	var all chan struct{}
	if cc.provider == trialcredit.Provider {
		all = creditSlots
	}
	return l.slots.Take(ctx, hex.EncodeToString(sum[:]), all)
}
