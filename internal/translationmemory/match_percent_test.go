package translationmemory

import "testing"

// 0 is a real threshold ("show every candidate"); only a negative value falls
// back to the default.
func TestFuzzyThreshold(t *testing.T) {
	for _, c := range []struct{ in, want float32 }{
		{-1, DefaultFuzzyThreshold},
		{-0.01, DefaultFuzzyThreshold},
		{0, 0},
		{0.6, 0.6},
		{1, 1},
	} {
		if got := FuzzyThreshold(c.in); got != c.want {
			t.Errorf("FuzzyThreshold(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// A hit from a TM in the reverse language pair is never exact, even with a
// byte-identical source and no penalty, so the panel never approves it on
// insert and never scores it 101%. The same hit read forward is exact.
func TestIsExactHit_NeverReversed(t *testing.T) {
	hash := "h"
	hit := Candidate{}
	hit.SourceText = "Reimposta la password."
	hit.PrevSourceHash, hit.NextSourceHash = &hash, &hash
	segment := &NeighborContext{Prev: hash, Next: hash}
	if !IsExactHit(hit.SourceText, hit, 1) || HitPercent(hit.SourceText, hit, 1, segment) != 101 {
		t.Fatalf("forward hit: exact %v, percent %d; want exact at 101", IsExactHit(hit.SourceText, hit, 1), HitPercent(hit.SourceText, hit, 1, segment))
	}
	hit.Reversed = true
	if IsExactHit(hit.SourceText, hit, 1) {
		t.Error("reversed hit with no penalty is exact, want never")
	}
	if got := HitPercent(hit.SourceText, hit, 1, segment); got != 100 {
		t.Errorf("reversed hit percent = %d, want 100 (not in context)", got)
	}
}
