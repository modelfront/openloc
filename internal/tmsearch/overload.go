package tmsearch

import (
	"math/rand/v2"
	"sync"
	"time"
)

// busyPause and maxBusyPause bound the pause after an overload: it doubles
// while the index keeps turning bulks away. A variable for tests that need a
// pause no slow machine can outlast.
var (
	busyPause    = 200 * time.Millisecond
	maxBusyPause = 5 * time.Second
)

// overload is this process's view of an overloaded index. Once a bulk is
// turned away, every drainer of the process holds its bulks for a growing
// pause, so their retries back off together instead of each on its own.
type overload struct {
	mu    sync.Mutex
	until time.Time
	pause time.Duration
	gen   uint64 // counts markBusy calls
}

// overloadGen is taken before a bulk is sent, for markOK.
func (c *Client) overloadGen() uint64 {
	o := c.overload
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.gen
}

// markBusy starts or lengthens the pause.
func (c *Client) markBusy() {
	o := c.overload
	o.mu.Lock()
	defer o.mu.Unlock()
	o.gen++
	o.pause = min(max(2*o.pause, busyPause), maxBusyPause)
	o.until = time.Now().Add(o.pause)
}

// markOK ends the pause when the index took a whole bulk sent at gen: a bulk
// sent before another drainer was turned away says nothing about now.
func (c *Client) markOK(gen uint64) {
	o := c.overload
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.gen == gen {
		o.pause, o.until = 0, time.Time{}
	}
}

// busyFor is how long bulks still hold back; 0 when the index is not known
// to be overloaded.
func (c *Client) busyFor() time.Duration {
	o := c.overload
	o.mu.Lock()
	defer o.mu.Unlock()
	return max(time.Until(o.until), 0)
}

// retryPause is how long a caller that met an overload waits before it
// tries again: the rest of the pause, at least busyPause, plus a little
// jitter so waiting callers do not all send at the same moment.
func (c *Client) retryPause() time.Duration {
	return max(c.busyFor(), busyPause) + time.Duration(rand.Int64N(int64(100*time.Millisecond)))
}
