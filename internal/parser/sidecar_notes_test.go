package parser

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// docxWithComments answers /parse/docx with one commented two-sentence
// paragraph and one paragraph without comments.
func docxWithComments(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"segments": []map[string]any{
		{
			"key": "para:0", "text": "Save the file. Then close it.", "position": 0, "context": "body",
			"notes": []string{"Ana: Keep it short.", "Ben: Agreed."},
		},
		{"key": "para:1", "text": "No comment here.", "position": 1, "context": "body"},
	}})
}

func TestDocxSidecarParse_DecodesNotes(t *testing.T) {
	useSidecar(t, docxWithComments)

	segs, err := DocxSidecar{BaseURL: SidecarURL}.Parse([]byte("fake"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if want := []string{"Ana: Keep it short.", "Ben: Agreed."}; !slices.Equal(segs[0].Notes, want) {
		t.Errorf("segment 0 notes = %q, want %q", segs[0].Notes, want)
	}
	if segs[1].Notes != nil {
		t.Errorf("segment 1 notes = %q, want none", segs[1].Notes)
	}
}

// A comment on a paragraph belongs to every sentence the paragraph splits into.
func TestSentenceSegments_DocxNotesOnEverySentence(t *testing.T) {
	useSidecar(t, docxWithComments)

	segs := parseWith(t, "docx", "fake")
	if len(segs) != 3 || segs[0].Key != "para:0#1" || segs[1].Key != "para:0#2" {
		t.Fatalf("segments = %v", keyTexts(segs))
	}
	want := []string{"Ana: Keep it short.", "Ben: Agreed."}
	for _, s := range segs[:2] {
		if !slices.Equal(s.Notes, want) {
			t.Errorf("%s notes = %q, want %q", s.Key, s.Notes, want)
		}
	}
	if segs[2].Notes != nil {
		t.Errorf("%s notes = %q, want none", segs[2].Key, segs[2].Notes)
	}
}
