package httputil

// DistinctIDs is ids without repeats or non-positive ids, in order; false
// when that leaves none or more than max.
func DistinctIDs(ids []int64, max int) ([]int64, bool) {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, len(out) > 0 && len(out) <= max
}
