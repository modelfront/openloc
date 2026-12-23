package cms

import (
	"context"
	"time"
)

// SetMaxRowsPerDelivery lowers the rows one delivery takes, for a test that
// needs more rows than that without syncing hundreds of files.
func SetMaxRowsPerDelivery(n int) (restore func()) {
	old := maxRowsPerDelivery
	maxRowsPerDelivery = n
	return func() { maxRowsPerDelivery = old }
}

// SetMaxPushFiles lowers the files one push carries, for a test of a
// delivery in several pushes.
func SetMaxPushFiles(n int) (restore func()) {
	old := maxPushFiles
	maxPushFiles = n
	return func() { maxPushFiles = old }
}

// SetClosingTimeout shortens the time the closing writes get, so a test can
// run a task longer than that.
func SetClosingTimeout(d time.Duration) (restore func()) {
	old := closingTimeout
	closingTimeout = d
	return func() { closingTimeout = old }
}

// SetMaxChangedPerSync lowers the items one sync takes, for a test that needs
// more items than that without syncing hundreds of files.
func SetMaxChangedPerSync(n int) (restore func()) {
	old := maxChangedPerSync
	maxChangedPerSync = n
	return func() { maxChangedPerSync = old }
}

// SetKeepAlivePage lowers the connections the keep-alive reads at once, for a
// test of more than one page.
func SetKeepAlivePage(n int32) (restore func()) {
	old := keepAlivePage
	keepAlivePage = n
	return func() { keepAlivePage = old }
}

// RenewSignIn renews a signed-in connection's token now, as a call whose
// cached token was refused does.
func (s *Service) RenewSignIn(ctx context.Context, tenantID, id int64) error {
	return s.keepAlive(ctx, tenantID, id)
}
