package vendoraccess

import (
	"context"
	"errors"
	"testing"
)

// Holds whose end keeps failing never keep the holds after them from ending,
// even a whole page of them: each page starts after the last row of the one
// before, the others end, and the run reports the failures.
func TestSweepDueGoesPastRowsThatFail(t *testing.T) {
	const rows, failing = holdSweepBatch + 5, holdSweepBatch
	due := map[int64]bool{}
	for id := int64(1); id <= rows; id++ {
		due[id] = true
	}
	// Oldest first, as the queries list them, after the cursor.
	list := func(after int64) ([]int64, error) {
		var page []int64
		for id := after + 1; id <= rows && len(page) < holdSweepBatch; id++ {
			if due[id] {
				page = append(page, id)
			}
		}
		return page, nil
	}
	broken := errors.New("cannot be disabled")
	tries := map[int64]int{}
	end := func(id int64) (bool, int64, error) {
		tries[id]++
		if id <= failing {
			return false, id, broken
		}
		delete(due, id)
		return true, id, nil
	}

	n, err := sweepDue(context.Background(), int64(0), list, end)
	if !errors.Is(err, broken) {
		t.Fatalf("err = %v, want the failing rows' errors", err)
	}
	if n != rows-failing || len(due) != failing {
		t.Errorf("ended %d, %d still due; want every row but the %d failing ones ended", n, len(due), failing)
	}
	for id, k := range tries {
		if k != 1 {
			t.Errorf("row %d was tried %d times in one run, want 1", id, k)
		}
	}
}
