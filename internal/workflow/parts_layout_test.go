package workflow

import (
	"testing"
)

func pw(words ...int32) []PositionWords {
	out := make([]PositionWords, len(words))
	for i, w := range words {
		out[i] = PositionWords{Position: int32(i), Words: w}
	}
	return out
}

func TestCheckStarts(t *testing.T) {
	positions := []PositionWords{{0, 1}, {1, 1}, {4, 1}, {5, 1}}
	cases := []struct {
		name   string
		starts []int32
		ok     bool
	}{
		{"valid", []int32{0, 4}, true},
		{"start between positions", []int32{0, 2}, true},
		{"one part", []int32{0}, false},
		{"first not zero", []int32{1, 4}, false},
		{"not increasing", []int32{0, 4, 4}, false},
		{"empty middle part", []int32{0, 2, 4}, false},
		{"empty last part", []int32{0, 6}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckStarts(positions, c.starts)
			if (err == nil) != c.ok {
				t.Fatalf("CheckStarts(%v) = %v, want ok=%v", c.starts, err, c.ok)
			}
		})
	}
}
