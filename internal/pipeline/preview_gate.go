package pipeline

import (
	"context"
	"fmt"
	"io"
	"math"
	"runtime/debug"
	"time"

	"openloc/internal/limiter"
	"openloc/internal/parser"
	"openloc/internal/preview"
)

// A preview holds its upload, the rebuilt file and the rendered page at once,
// about four times the upload. Within previewGateBytes that is small and a
// preview never waits; only a deck may be larger, and a large one takes a
// place in bigPreviewSlots before the rest of it is read.
var previewGateBytes = preview.MaxDocumentBytes

// bigPreviewCost is what one large preview may hold: four times the largest
// deck.
const bigPreviewCost = 4 * preview.MaxDeckBytes

// bigPreviewSlots gives large previews a quarter of the process's memory
// limit, so a server with more memory builds more at once. One tenant holds
// at most half the places. A preview waits 20 s for one, as a parse does for
// its budget, then gets parser.ErrBusy, which the handler answers with 503.
var bigPreviewSlots = newBigPreviewSlots(bigPreviewSlotCount(debug.SetMemoryLimit(-1)))

func newBigPreviewSlots(n int64) *limiter.Limiter {
	return limiter.New(n, max(n/2, 1), 20*time.Second, parser.ErrBusy)
}

// bigPreviewSlotCount is the number of large previews memLimit (GOMEMLIMIT)
// affords; with no limit set, the count of the API pod's 1800 MiB.
func bigPreviewSlotCount(memLimit int64) int64 {
	if memLimit == math.MaxInt64 {
		memLimit = 1800 << 20
	}
	return max(memLimit/4/bigPreviewCost, 1)
}

// downloadForPreview reads the upload up to limit bytes; ok is false, with no
// data, when it is larger. An upload past previewGateBytes takes a place in
// bigPreviewSlots and is then downloaded again: a preview waiting for a place
// holds nothing, and no stream sits unread while it waits. release gives the
// place back; it does nothing when none was taken.
func (s *Service) downloadForPreview(ctx context.Context, tenantID int64, storagePath string, limit int) (data []byte, ok bool, release func(), err error) {
	noPlace := func() {}
	head, fits, err := s.readHead(ctx, storagePath, min(previewGateBytes, limit))
	if err != nil || fits {
		return head, fits, noPlace, err
	}
	if limit <= previewGateBytes {
		return nil, false, noPlace, nil
	}
	release, err = bigPreviewSlots.Acquire(ctx, tenantID, 1)
	if err != nil {
		return nil, false, noPlace, err
	}
	data, ok, err = s.downloadOriginalUpTo(ctx, storagePath, limit)
	if err != nil || !ok {
		release()
		return nil, false, noPlace, err
	}
	return data, true, release, nil
}

// readHead reads at most max bytes of the upload and closes it; fits is
// false when there is more.
func (s *Service) readHead(ctx context.Context, storagePath string, max int) (_ []byte, fits bool, _ error) {
	reader, err := s.openOriginal(ctx, storagePath)
	if err != nil {
		return nil, false, err
	}
	defer reader.Close()
	data, fits, err := readUpTo(reader, max)
	if err != nil {
		return nil, false, fmt.Errorf("read original file: %w", err)
	}
	return data, fits, nil
}

// readUpTo reads r to its end, at most max bytes (max < 0: no limit); fits is
// false when there is more.
func readUpTo(r io.Reader, max int) (data []byte, fits bool, err error) {
	if max < 0 {
		data, err = io.ReadAll(r)
		return data, err == nil, err
	}
	data, err = io.ReadAll(io.LimitReader(r, int64(max)+1))
	return data, err == nil && len(data) <= max, err
}
