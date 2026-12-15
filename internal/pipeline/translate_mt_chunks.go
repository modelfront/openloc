package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/mt"
	"openloc/internal/planlimit"
	"openloc/internal/timing"
)

// errChunkNotSent answers a chunk that was not sent because the run stopped.
var errChunkNotSent = errors.New("mt: chunk not sent")

// mtChunk is one chunk's engine answer.
type mtChunk struct {
	results []mt.TranslateResult
	tagged  []bool
	err     error
}

// translateMTChunks calls the engine in chunks of mtChunkSize and saves each
// chunk's results, in chunk order, as they arrive; it returns how many
// segments it saved. An AI engine is sent up to mtLLMMaxInFlight chunks at
// once, a classic engine one at a time. A failure stops new chunks from being
// sent; chunks already in flight finish and are saved, so nothing paid for is
// dropped. A cancellation stops new chunks too, and cuts off those in flight.
func (s *Service) translateMTChunks(ctx context.Context, engine mt.Engine, attributed engineRef, engineSource, sourceLang, targetLang, resolvedTargetLang string, input []db.ListUntranslatedByFileRow, day planlimit.DayWords, onProgress ProgressFunc) (int, error) {
	engineName := engine.Name()
	total := len(input)

	// When the engine handles inline tags natively, tagged
	// segments are sent as rich text and come back with tags already placed —
	// no TransferTags projection. Detected once via type assertion.
	tagEngine, tagAware := engine.(mt.TagPreservingEngine)

	limit := 1
	if _, ok := engine.(mt.ParallelEngine); ok {
		limit = mtLLMMaxInFlight
	}

	chunks := (total + mtChunkSize - 1) / mtChunkSize
	outs := make([]chan mtChunk, chunks)
	for i := range outs {
		outs[i] = make(chan mtChunk, 1)
	}
	// A slot is taken to send a chunk and given back once the chunk is saved,
	// so at most limit chunks are sent and not yet saved. With one slot that
	// is send, save, report progress, check for a cancel, then the next chunk.
	slots := make(chan struct{}, limit)
	// halted is set by the first chunk that fails, before it reports.
	var halted atomic.Bool
	go func() {
		for c := range chunks {
			slots <- struct{}{}
			if halted.Load() || ctx.Err() != nil {
				outs[c] <- mtChunk{err: errChunkNotSent}
				continue
			}
			lo, hi := c*mtChunkSize, min((c+1)*mtChunkSize, total)
			words := untranslatedWords(input[lo:hi])
			if ok, err := planlimit.Take(ctx, day, words); err != nil || !ok {
				if err == nil {
					err = planlimit.ErrWaits
				}
				halted.Store(true)
				outs[c] <- mtChunk{err: err}
				continue
			}
			go func() {
				// One span per chunk — n ends up as the number of engine round
				// trips (segments / mtChunkSize), which is the unit that actually
				// costs latency. Tagged by engine so a job re-run on a different
				// provider stays attributable.
				chunkCtx, doneChunk := timing.Start(ctx, timing.StageMTEngineCall,
					timing.Meta("engine", engineSource), timing.Meta("tag_aware", strconv.FormatBool(tagAware)))
				results, tagged, err := func() (results []mt.TranslateResult, tagged []bool, err error) {
					// This goroutine is out of reach of the job handler's
					// recovery: an unrecovered panic here would take the whole
					// process down. It fails this chunk, and so the run, instead.
					defer func() {
						if rec := recover(); rec != nil {
							errtrack.CapturePanic(ctx, rec, "pipeline", "mt-chunk")
							err = fmt.Errorf("mt chunk %d-%d panicked: %v", lo+1, hi, rec)
						}
					}()
					return s.translateChunk(chunkCtx, engine, tagEngine, sourceLang, targetLang, resolvedTargetLang, input[lo:hi], lo+1, hi, total)
				}()
				doneChunk(err)
				if err != nil {
					halted.Store(true)
					giveBack(ctx, day, words)
				}
				outs[c] <- mtChunk{results: results, tagged: tagged, err: err}
			}()
		}
	}()

	translated, saved := 0, 0
	var firstErr error
	for c := range chunks {
		got := <-outs[c]
		lo, hi := c*mtChunkSize, min((c+1)*mtChunkSize, total)
		if got.err != nil {
			if firstErr == nil {
				if ctx.Err() != nil {
					firstErr = fmt.Errorf("mt translate aborted (translated %d/%d): %w", translated, total, ctx.Err())
				} else if errors.Is(got.err, planlimit.ErrWaits) {
					firstErr = fmt.Errorf("mt translate waits (translated %d/%d): %w", translated, total, got.err)
				} else {
					firstErr = fmt.Errorf("mt translate (translated %d/%d before failure): %w", translated, total, got.err)
				}
			}
			<-slots
			continue
		}
		chunk := input[lo:hi]

		// The engine round trip is already paid for; a cancellation landing
		// between it and the save must not drop the chunk (saveMTChunk
		// logs-and-continues on write errors, so the loss would be silent).
		// Detached via WithoutCancel, bounded so a hung DB can't wedge
		// shutdown. 30s, not tighter: a tag-heavy chunk is up to ~90 writes
		// plus TransferTags CPU, and an expired bound here silently drops the
		// remaining rows while the handler reports success.
		func() {
			persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancelPersist()
			// saveCtx, not ctx: mt.tag_transfer starts inside saveMTChunk and
			// must land as a CHILD of this span so its time is subtracted from
			// db_save's self rather than counted under both.
			saveCtx, doneSave := timing.Start(persistCtx, timing.StageMTDBSave)
			saved += s.saveMTChunk(saveCtx, chunk, got.results, got.tagged, engineName, attributed)
			doneSave(nil)
		}()

		translated += len(chunk)
		if onProgress != nil {
			onProgress("mt", translated, total)
		}
		<-slots
	}
	return saved, firstErr
}
