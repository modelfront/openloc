package tmsearch

import "testing"

// A bulk sent before another drainer was turned away does not end the pause
// when it comes back taken; one sent after does.
func TestOverload_OnlyANewerBulkEndsThePause(t *testing.T) {
	c := &Client{overload: &overload{}}
	sent := c.overloadGen()
	c.markBusy()
	c.markOK(sent)
	if c.busyFor() == 0 {
		t.Fatal("a bulk sent before the overload ended the pause")
	}
	c.markOK(c.overloadGen())
	if c.busyFor() != 0 {
		t.Fatal("a bulk sent after the overload did not end the pause")
	}
}
