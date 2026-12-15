package qa

import "testing"

// A tag-only segment (a page-number field) is translated by its tags: a
// tags-only target is not empty, a missing tag is still found, and the text
// checks (identical to source, ...) stay silent.
func TestCheckAllWithParams_TagOnlySegment(t *testing.T) {
	rules := map[string]string{"empty_target": "error", "tag_checks": "error", "target_identical_to_source": "warning"}
	check := func(target, targetRich string) []Issue {
		return CheckAllWithParams(t.Context(), CheckAllParams{
			Source: "", SourceRichText: `<x id="12"></x>`,
			Target: target, TargetRichText: targetRich,
			Rules: rules,
		})
	}
	if issues := check("", `<x id="12"></x>`); len(issues) != 0 {
		t.Errorf("correct tags-only target: %+v, want none", issues)
	}
	if issues := check("", `<x id="99"></x>`); len(issues) == 0 || issues[0].CheckType == "empty_target" {
		t.Errorf("wrong tag: %+v, want a tag finding", issues)
	}
	if issues := check("", ""); len(issues) != 1 || issues[0].CheckType != "empty_target" {
		t.Errorf("no tags at all: %+v, want empty_target", issues)
	}
	if issues := check("12", ""); len(issues) != 1 || issues[0].CheckType != "tag_missing" {
		t.Errorf("text without the tag: %+v, want tag_missing", issues)
	}
}
