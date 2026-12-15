package workflow

// parts_layout.go — checks where the parts of a split task start, against the
// job's segment positions. Pure functions, no database. The split dialog cuts
// parts of equal words itself (web/src/lib/task-parts.ts).

import (
	"fmt"

	"openloc/internal/httputil"
)

// MinTaskParts and MaxTaskParts bound how many parts one task may have.
const (
	MinTaskParts = 2
	MaxTaskParts = 50
)

// PositionWords is one segment position of a job and its words (the words of
// every row a split or join made at that position).
type PositionWords struct {
	Position int32 `json:"position"`
	Words    int32 `json:"words"`
}

// CheckStarts refuses part starts that do not cut the job into n non-empty
// parts: the first must be 0, each start must be greater than the one before,
// and every part must hold at least one of the job's positions.
func CheckStarts(positions []PositionWords, starts []int32) error {
	if len(starts) < MinTaskParts || len(starts) > MaxTaskParts {
		return httputil.NewClientError(fmt.Sprintf("A split task has %d to %d parts.", MinTaskParts, MaxTaskParts))
	}
	if starts[0] != 0 {
		return httputil.NewClientError("The first part starts at the beginning of the file.")
	}
	for i := 1; i < len(starts); i++ {
		if starts[i] <= starts[i-1] {
			return httputil.NewClientError("Each part starts after the one before it.")
		}
	}
	// Walk the positions once: count the positions of each part.
	part := 0
	counts := make([]int, len(starts))
	for _, p := range positions {
		for part+1 < len(starts) && p.Position >= starts[part+1] {
			part++
		}
		counts[part]++
	}
	for i, c := range counts {
		if c == 0 {
			return httputil.NewClientError(fmt.Sprintf("Part %d has no segments.", i+1))
		}
	}
	return nil
}
