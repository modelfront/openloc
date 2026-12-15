package segmentationapi

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/segmentation"
)

// The preview splits as a new upload does: a list marker that opens a line
// stays with its sentence, and the preview says why there is no break.
func TestPreview_ListMarkerStaysWithItsSentence(t *testing.T) {
	rs := segmentation.RuleSet{Mode: segmentation.ModeSentence, Rules: []segmentation.Rule{{Before: `[.)]`, After: `\s`, Break: true}}}
	got, err := (&Service{}).Preview(context.Background(), 1, PreviewInput{RuleSet: &rs, Text: "1. First step. Then more.\na) Lettered item"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Segments, "|") != "1. First step.|Then more.|a) Lettered item" {
		t.Fatalf("segments = %q", got.Segments)
	}
	if got.Pieces[0].Text != "1." || got.Pieces[0].Decision.Break || got.Pieces[0].Decision.Source != segmentation.SourceListMarker {
		t.Errorf("first decision = %q %+v, want no break by the list marker", got.Pieces[0].Text, got.Pieces[0].Decision)
	}
}
