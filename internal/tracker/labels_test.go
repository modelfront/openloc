package tracker

import (
	"slices"
	"testing"

	"openloc/pkg/trackerapi"
)

// A report's areas, as the form and the assistant send several: sorted by
// label without repeats, none is other, an unknown or merged one refused.
func TestCheckAreas(t *testing.T) {
	got, err := CheckAreas([]string{"tm", "editor", "tm"})
	if err != nil || !slices.Equal(got, []string{"editor", "tm"}) {
		t.Errorf("CheckAreas = %v, %v", got, err)
	}
	if got, err := CheckAreas(nil); err != nil || !slices.Equal(got, []string{AreaOther}) {
		t.Errorf("CheckAreas(nil) = %v, %v", got, err)
	}
	for _, a := range []string{"kitchen", "ai_engines", "project_settings"} {
		if _, err := CheckAreas([]string{a}); err == nil {
			t.Errorf("area %q passed", a)
		}
	}
	if got, err := CheckAreas([]string{"vendors", "portals", "mt", "projects"}); err != nil ||
		!slices.Equal(got, []string{"mt", "portals", "projects", "vendors"}) {
		t.Errorf("CheckAreas(new and merged-into) = %v, %v", got, err)
	}
	if list, first := UpdateAreas(nil); list != nil || first != nil {
		t.Errorf("UpdateAreas(nil) = %v, %v, want no change", list, first)
	}
	if list, first := UpdateAreas([]string{}); list == nil || !slices.Equal(*list, []string{AreaOther}) || *first != AreaOther {
		t.Errorf("UpdateAreas(empty) = %v, want other", list)
	}
	if list, first := UpdateAreas([]string{"tm", "editor"}); list == nil || !slices.Equal(*list, []string{"editor", "tm"}) || *first != "editor" {
		t.Errorf("UpdateAreas = %v, %v", list, first)
	}
}

// An answer of a tracker before several areas carries one area.
func TestViewAreas(t *testing.T) {
	if got := ViewAreas(trackerapi.IssueView{Areas: []string{"editor", "tm"}}); !slices.Equal(got, []string{"editor", "tm"}) {
		t.Errorf("areas = %v", got)
	}
	if got := ViewAreas(trackerapi.IssueView{Area: "qa"}); !slices.Equal(got, []string{"qa"}) {
		t.Errorf("an older tracker's area = %v", got)
	}
}
