package parser

import "time"

// HoldParseBudgetForTesting takes the whole parse budget and makes a read
// wait at most wait for room, until release, which may be called more than
// once. Tests in other packages use it to see how callers answer ErrBusy.
func HoldParseBudgetForTesting(wait time.Duration) (release func()) {
	return parseBudget.HoldForTesting(wait)
}
