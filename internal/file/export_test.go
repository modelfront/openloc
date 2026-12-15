package file

import "context"

// MaterializeStoredFile exposes publish's per-file step to the integration
// tests, which hand it a file row read before a concurrent change.
var MaterializeStoredFile = (*Handler).materializeStoredFile

// SetAfterIngestLockForTest runs fn inside the upload's transaction right
// after its final status check, before the commit.
func SetAfterIngestLockForTest(t interface{ Cleanup(func()) }, fn func(context.Context)) {
	afterIngestLock = fn
	t.Cleanup(func() { afterIngestLock = nil })
}
