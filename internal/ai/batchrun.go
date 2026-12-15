package ai

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"

	"openloc/internal/errtrack"
)

// Running a call's batches against the provider: shared by AI translation
// (TranslateBatch) and QE+APE (PredictBatch).

// batchMiss is a segment the model didn't answer for.
type batchMiss struct {
	item batchItem
}

// completeInKeySlot runs one provider request inside a slot of the key's
// process-wide limit; the slot is returned even if the request panics.
func (t *EngineClient) completeInKeySlot(ctx context.Context, cc, bcc callConfig, req request) (string, error) {
	release, err := keySlots.acquire(ctx, cc)
	if err != nil {
		return "", err
	}
	defer release()
	return t.complete(ctx, bcc, req)
}

// runBatches issues one provider request per batch, llmConcurrency at a time
// and within the key's process-wide limit (keySlots), and hands each matched
// per-segment object to apply, which reports whether it kept the result.
// Returns the segments no batch answered for, or answered with a result apply
// refused.
// The first provider error aborts (nothing partial is reported as success).
func (t *EngineClient) runBatches(
	ctx context.Context, cc callConfig, system string,
	batches [][]batchItem, apply func(batchItem, json.RawMessage) bool,
) ([]batchMiss, error) {
	batches = cc.document.splitBySection(batches)
	misses := make([][]batchMiss, len(batches))
	errs := make([]error, len(batches))

	// failed is set by the call's first error; from then on no request
	// starts, a retry included.
	var failed atomic.Bool
	run := func(bi int, batch []batchItem) {
		user, err := batchUserMessage(batch)
		if err != nil {
			errs[bi] = err
			return
		}
		bcc := cc
		bcc.segments = len(batch)
		bcc.maxTokens = batchMaxTokens(len(batch))
		req := request{
			system: system, user: user,
			context: cc.document.blockFor(batch), cacheContext: cc.document.cacheable(),
		}
		raw, err := t.completeInKeySlot(ctx, cc, bcc, req)
		// A call that ran past its deadline is sent once more: a slow
		// connection, or a provider's slow first answer to a new request
		// shape, usually passes on the second try.
		var pe *ProviderError
		if errors.As(err, &pe) && pe.TimedOut && ctx.Err() == nil && !failed.Load() {
			raw, err = t.completeInKeySlot(ctx, cc, bcc, req)
		}
		// A cut-off or blocked reply answers none of the batch; each segment
		// is asked for again on its own.
		if errors.Is(err, errOutputCapReached) || errors.Is(err, errReplyBlocked) {
			for _, item := range batch {
				misses[bi] = append(misses[bi], batchMiss{item: item})
			}
			return
		}
		if err != nil {
			errs[bi] = err
			return
		}
		found, envelope := parseBatchResults(raw)
		// A one-segment batch (which is what the split-retry sends) has an
		// unambiguous answer even when the model skips the envelope and
		// replies with a bare object — or, for MT, bare text. Treating that
		// as the segment's result is what makes the retry pass reliable.
		// Only when the model ignored the format entirely, though: an empty
		// results array is a deliberate "no answer for this one".
		if len(batch) == 1 && len(found) == 0 && !envelope {
			if !apply(batch[0], json.RawMessage(raw)) {
				misses[bi] = append(misses[bi], batchMiss{item: batch[0]})
			}
			return
		}
		for _, item := range batch {
			if obj, ok := found[item.ID]; ok && apply(item, obj) {
				continue
			}
			misses[bi] = append(misses[bi], batchMiss{item: item})
		}
	}

	// A whole-file section's first request goes alone, so its cache is
	// written once; the section's other batches wait for it, then run in
	// parallel and read it. A batch waits before it takes a concurrency slot,
	// so batches of other sections never queue behind a warm-up. One batch
	// per section takes its slot before any other batch, so no section waits
	// for another section's warm-ups of other sizes.
	//
	// The first error fails the call: once one is in, no further request
	// starts.
	sem := make(chan struct{}, llmConcurrency)
	starts := newSectionStarts(cc.document, batches)
	var wg sync.WaitGroup
	for bi := range batches {
		wg.Add(1)
		go func(bi int, batch []batchItem) {
			// See spellcheck.CheckBatch: a panic in this goroutine cannot be
			// recovered by the request that spawned it, so without this it takes
			// the process down unreported.
			defer errtrack.Monitor(ctx, "ai", cc.kind+"-batch")
			defer wg.Done()
			w := cc.document.warmupFor(batch)
			lead, first, ready := starts.claim(cc.document.sectionOfBatch(batch), w)
			var leadStarted sync.Once
			if lead {
				defer leadStarted.Do(starts.started)
			}
			if first {
				defer w.finish()
			} else if ready != nil {
				select {
				case <-ready:
				case <-ctx.Done():
					errs[bi] = ctx.Err()
					return
				}
			}
			if !lead {
				select {
				case <-starts.all:
				case <-ctx.Done():
					errs[bi] = ctx.Err()
					return
				}
			}
			if failed.Load() {
				return
			}
			sem <- struct{}{}
			defer func() { <-sem }()
			if lead {
				leadStarted.Do(starts.started)
			}
			if failed.Load() {
				return
			}
			run(bi, batch)
			if errs[bi] != nil {
				failed.Store(true)
			}
		}(bi, batches[bi])
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	var all []batchMiss
	for _, m := range misses {
		all = append(all, m...)
	}
	return all, nil
}
