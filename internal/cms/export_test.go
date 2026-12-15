package cms

import "time"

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
