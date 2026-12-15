package httputil

import (
	"slices"
	"testing"
)

func TestDistinctIDs(t *testing.T) {
	tests := []struct {
		name string
		in   []int64
		max  int
		want []int64
		ok   bool
	}{
		{"drops repeats and non-positive ids, keeps order", []int64{3, 1, 3, 0, -2, 1, 2}, 5, []int64{3, 1, 2}, true},
		{"none left", []int64{0, -1}, 5, []int64{}, false},
		{"over the cap", []int64{1, 2, 3}, 2, []int64{1, 2, 3}, false},
		{"at the cap", []int64{1, 2}, 2, []int64{1, 2}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DistinctIDs(tt.in, tt.max)
			if ok != tt.ok || !slices.Equal(got, tt.want) {
				t.Fatalf("DistinctIDs(%v, %d) = %v, %v; want %v, %v", tt.in, tt.max, got, ok, tt.want, tt.ok)
			}
		})
	}
}
