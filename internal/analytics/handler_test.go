package analytics

import (
	"testing"
)

func TestWordsPerHour(t *testing.T) {
	tests := []struct {
		name    string
		words   int32
		timeMs  int64
		wantMin float64
		wantMax float64
	}{
		{"zero time", 100, 0, 0, 0},
		{"very short time", 10, 100, 0, 0}, // < 0.001 hours
		{"one hour", 500, 3_600_000, 499, 501},
		{"half hour", 250, 1_800_000, 499, 501},
		{"five minutes", 50, 300_000, 599, 601},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wordsPerHour(tt.words, tt.timeMs)
			if got < tt.wantMin || got > tt.wantMax {
				t.Errorf("wordsPerHour(%d, %d) = %.1f, want [%.1f, %.1f]",
					tt.words, tt.timeMs, got, tt.wantMin, tt.wantMax)
			}
		})
	}
}
