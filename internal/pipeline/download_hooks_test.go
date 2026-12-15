package pipeline

import (
	"context"
	"testing"
	"time"
)

// SetMaxDownloadBytesForTest lowers the batch size cap for one test.
func SetMaxDownloadBytesForTest(t *testing.T, n int64) {
	t.Helper()
	old := maxDownloadBytes
	maxDownloadBytes = n
	t.Cleanup(func() { maxDownloadBytes = old })
}

// HoldDownloadSlotsForTest takes every archive-build slot, as that many
// downloads in flight would, and shortens the wait for one to free. release
// gives the slots back; Cleanup does too if the test has not.
func HoldDownloadSlotsForTest(t *testing.T) (release func()) {
	t.Helper()
	release = downloadSlots.HoldForTesting(50 * time.Millisecond)
	t.Cleanup(release)
	return release
}

// SetDownloadSlotWaitForTest shortens the wait for a download slot.
func SetDownloadSlotWaitForTest(t *testing.T, d time.Duration) {
	t.Helper()
	old := downloadSlots.SetWait(d)
	t.Cleanup(func() { downloadSlots.SetWait(old) })
}

// SetSendDeadlineForTest makes every archive send end after d.
func SetSendDeadlineForTest(t *testing.T, d time.Duration) {
	t.Helper()
	old := sendDeadlineFor
	sendDeadlineFor = func(int64) time.Duration { return d }
	t.Cleanup(func() { sendDeadlineFor = old })
}

// DownloadSlotsForTest is how many archives build at once.
func DownloadSlotsForTest() int { return int(downloadSlots.Size()) }

// HoldTenantDownloadSlotsForTest takes n archive-build slots for tenantID, as
// that tenant's downloads in flight would, until the test ends.
func HoldTenantDownloadSlotsForTest(t *testing.T, tenantID int64, n int) {
	t.Helper()
	for range n {
		release, err := downloadSlots.Acquire(context.Background(), tenantID, 1)
		if err != nil {
			t.Fatalf("take a download slot: %v", err)
		}
		t.Cleanup(release)
	}
}

// DownloadSlotsFreeForTest reports whether every archive-build slot frees up
// within wait.
func DownloadSlotsFreeForTest(wait time.Duration) bool {
	old := downloadSlots.SetWait(wait)
	defer downloadSlots.SetWait(old)
	release, err := downloadSlots.Acquire(context.Background(), 0, downloadSlots.Size())
	if err != nil {
		return false
	}
	release()
	return true
}
