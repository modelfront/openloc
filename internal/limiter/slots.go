package limiter

import (
	"context"
	"sync"
)

// Slots gives each key the same small number of slots. Unlike Limiter, a
// caller waits as long as its context lets it.
type Slots struct {
	size int
	mu   sync.Mutex
	keys map[string]chan struct{}
}

func NewSlots(size int) *Slots {
	return &Slots{size: size, keys: map[string]chan struct{}{}}
}

// Take waits for one of key's slots and then, when all is not nil, for room
// in all, which several keys share. It returns their release, or ctx's error.
func (s *Slots) Take(ctx context.Context, key string, all chan struct{}) (release func(), err error) {
	s.mu.Lock()
	own, ok := s.keys[key]
	if !ok {
		own = make(chan struct{}, s.size)
		s.keys[key] = own
	}
	s.mu.Unlock()
	if err := put(ctx, own); err != nil {
		return nil, err
	}
	if all == nil {
		return func() { <-own }, nil
	}
	if err := put(ctx, all); err != nil {
		<-own
		return nil, err
	}
	return func() { <-all; <-own }, nil
}

func put(ctx context.Context, ch chan struct{}) error {
	select {
	case ch <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
