package errtrack

import (
	"fmt"
	"testing"
	"time"
)

// TestShapeTrackerWindow — a full group sends new shapes to "other" until
// its day is over, keeps the shapes it already has, and other groups are
// not affected.
func TestShapeTrackerWindow(t *testing.T) {
	now := time.Unix(0, 0)
	tr := &shapeTracker{groups: make(map[string]*shapeSet), now: func() time.Time { return now }}
	for _, s := range []string{"a", "b", "c"} {
		if got := tr.admit("g", s); got != s {
			t.Fatalf("admit(%q) = %q before the group is full", s, got)
		}
	}
	if got := tr.admit("g", "d"); got != shapeOther {
		t.Errorf("a 4th shape got %q, want %q", got, shapeOther)
	}
	if got := tr.admit("g", "a"); got != "a" {
		t.Errorf("a known shape got %q, want its own fault", got)
	}
	if got := tr.admit("other-group", "d"); got != "d" {
		t.Errorf("another group got %q: one group's cap must not touch it", got)
	}
	now = now.Add(shapeWindow)
	if got := tr.admit("g", "d"); got != "d" {
		t.Errorf("after the window, a new shape got %q, want its own fault", got)
	}
}

// TestShapeTrackerKnownShapesRecurFree — shapes a group already has keep
// their faults in a new window without using its room, so a new bug on a
// later day still gets a fault of its own.
func TestShapeTrackerKnownShapesRecurFree(t *testing.T) {
	now := time.Unix(0, 0)
	tr := &shapeTracker{groups: make(map[string]*shapeSet), now: func() time.Time { return now }}
	for _, s := range []string{"a", "b", "c"} {
		tr.admit("g", s)
	}
	now = now.Add(shapeWindow)
	for _, s := range []string{"a", "b", "c"} {
		if got := tr.admit("g", s); got != s {
			t.Errorf("known shape %q on day 2 got %q", s, got)
		}
	}
	if got := tr.admit("g", "d"); got != "d" {
		t.Errorf("a new shape on day 2, after only known ones, got %q, want its own fault", got)
	}
}

// TestShapeTrackerForgetsShapeSeenLongestAgo — a full group forgets only
// the shape it saw longest ago, counting a shape seen again as just seen.
func TestShapeTrackerForgetsShapeSeenLongestAgo(t *testing.T) {
	now := time.Unix(0, 0)
	tr := &shapeTracker{groups: make(map[string]*shapeSet), now: func() time.Time { return now }}
	for i := 0; i < maxKnownShapes; i++ {
		if i > 0 && i%maxNewShapesPerWindow == 0 {
			now = now.Add(shapeWindow)
		}
		now = now.Add(time.Second) // each shape its own time: no ties
		tr.admit("g", fmt.Sprintf("noise-%d", i))
	}
	now = now.Add(time.Second)
	if got := tr.admit("g", "noise-0"); got != "noise-0" {
		t.Fatalf("known noise-0 got %q", got)
	}
	now = now.Add(shapeWindow)
	if got := tr.admit("g", "new-bug"); got != "new-bug" {
		t.Fatalf("a new bug got %q, want its own fault", got)
	}
	known := tr.groups["g"].known
	if _, ok := known["noise-0"]; !ok {
		t.Error("noise-0, seen again recently, was forgotten")
	}
	if _, ok := known["noise-1"]; ok {
		t.Error("noise-1, now seen longest ago, is still known in a full group")
	}
	if len(known) != maxKnownShapes {
		t.Errorf("the group holds %d shapes, want %d", len(known), maxKnownShapes)
	}
}
