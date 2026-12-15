package aiprompt

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/segmentprompt"
)

// An MT prompt has no translation to check, so saving one drops qa;
// a reviewing prompt keeps it.
func TestValidate_QAFindingsOnlyOnReviewingModes(t *testing.T) {
	keys := []string{segmentprompt.KeyQA, segmentprompt.KeyTerms}
	for _, c := range []struct {
		name string
		in   Input
		want []string
	}{
		{"mt", Input{OutText: true, OutNote: true}, []string{segmentprompt.KeyTerms}},
		{"qe", Input{OutStatus: true, OutNote: true, OutComments: true}, []string{segmentprompt.KeyTerms, segmentprompt.KeyQA}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Name, in.PromptText, in.SegmentContext = "p", "Check it.", keys
			if err := Validate(&in); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(in.SegmentContext, c.want) {
				t.Errorf("segment context = %v, want %v", in.SegmentContext, c.want)
			}
		})
	}
}

// The prompt page's preview shows qa for a reviewing draft only.
func TestPreview_QAFindings(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PreviewInput
		want bool
	}{
		{"qe", PreviewInput{OutStatus: true, OutComments: true}, true},
		{"mt", PreviewInput{OutText: true}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.SegmentContext = []string{segmentprompt.KeyQA}
			resp, err := Preview(context.Background(), nil, 1, c.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(resp.ContextPreview), `"qa"`); got != c.want {
				t.Errorf("preview carries qa = %v, want %v: %s", got, c.want, resp.ContextPreview)
			}
		})
	}
}
