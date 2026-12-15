package sheetimport

import "time"

// HoldRequestBooksForTesting takes every request place and makes a request
// read wait at most wait for one, until release, which may be called more
// than once. Tests in other packages use it to see how callers answer
// parser.ErrBusy.
func HoldRequestBooksForTesting(wait time.Duration) (release func()) {
	return requestBooks.HoldForTesting(wait)
}
