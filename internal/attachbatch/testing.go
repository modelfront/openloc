package attachbatch

import "time"

// HoldRunSpoolsForTesting takes every import run spool slot of the pod and
// makes a run wait at most wait for one, until release, which may be called
// more than once. Tests in other packages use it to see how a busy pod is
// answered.
func HoldRunSpoolsForTesting(wait time.Duration) (release func()) {
	return runSpools.HoldForTesting(wait)
}
