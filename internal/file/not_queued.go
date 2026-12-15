package file

import (
	"context"
	"fmt"
	"sync"

	db "openloc/internal/database/sqlcgen"
)

// NotQueuedSink collects the jobs whose pre-translation could not be queued
// while a draft's files are turned into jobs (MaterializeProjectFiles), for a
// caller that cannot leave them waiting: a portal customer cannot start them
// by hand.
type NotQueuedSink struct {
	mu  sync.Mutex
	ids []int64
}

type notQueuedKey struct{}

// WithNotQueuedSink returns ctx carrying a new sink; publishing a draft with
// it records every job it could not queue.
func WithNotQueuedSink(ctx context.Context) (context.Context, *NotQueuedSink) {
	sink := &NotQueuedSink{}
	return context.WithValue(ctx, notQueuedKey{}, sink), sink
}

// IDs are the jobs recorded so far.
func (s *NotQueuedSink) IDs() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.ids...)
}

// RecordNotQueued adds ids to the sink ctx carries, if any.
func RecordNotQueued(ctx context.Context, ids []int64) {
	sink, ok := ctx.Value(notQueuedKey{}).(*NotQueuedSink)
	if !ok || len(ids) == 0 {
		return
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.ids = append(sink.ids, ids...)
}

// StoredSource reads one file's source back from storage, for a file of the
// tenant; pgx.ErrNoRows when it is not theirs.
func (h *Handler) StoredSource(ctx context.Context, tenantID, fileID int64) ([]byte, error) {
	f, err := h.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	content, err := h.storedContent(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("read file %d: %w", fileID, err)
	}
	return content, nil
}
