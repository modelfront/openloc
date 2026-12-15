package parser

import (
	"slices"
	"strings"
	"testing"
)

func segmentTexts(t *testing.T, p Parser, content string) []string {
	t.Helper()
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = s.Text
	}
	return out
}

// A list item's number or letter stays with the sentence it introduces: a
// segment that holds only "1." gives the linguist nothing to translate.
func TestSentenceSegments_LeadingListMarkerStaysWithItsSentence(t *testing.T) {
	cases := []struct {
		format, content string
		want            []string
	}{
		{"markdown", "## Heading\n\n1. First step. Then more.\n\n10) Tenth item\n\n- Plain bullet. Second sentence.\n",
			[]string{"## Heading", "1. First step.", "Then more.", "10) Tenth item", "- Plain bullet.", "Second sentence."}},
		{"markdown", "a. Lettered item\n", []string{"a. Lettered item"}},
		{"markdown", "iv. Fourth part\n", []string{"iv. Fourth part"}},
		{"txt", "2. Buy milk. Then go home.\n", []string{"2. Buy milk.", "Then go home."}},
		// Only the marker that opens the block: a number ending a sentence
		// further on still ends it.
		{"txt", "Read chapter 1. Then stop.\n", []string{"Read chapter 1.", "Then stop."}},
		{"txt", "XII. Twelfth part\n", []string{"XII. Twelfth part"}},
		// A one-word sentence of numeral letters is not a list marker.
		{"txt", "CIVIL. The parties agree.\n", []string{"CIVIL.", "The parties agree."}},
		{"txt", "MIX. Then stir.\n", []string{"MIX.", "Then stir."}},
		{"txt", "Vivid. Bright colours.\n", []string{"Vivid.", "Bright colours."}},
	}
	for _, c := range cases {
		p, err := GetParserFor(c.format, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := segmentTexts(t, p, c.content); !slices.Equal(got, c.want) {
			t.Errorf("%s %q:\n got %q\nwant %q", c.format, c.content, got, c.want)
		}
	}
}

// A file stored with the older segmentation keeps it: its stored keys name
// the marker as a sentence of its own, and export and join read the file the
// same way, so no translation lands on the wrong key.
func TestSentenceSegments_OlderFilesKeepSplitMarkers(t *testing.T) {
	p, err := GetParserWith("markdown", ParseOptions{InlineHTML: true, SplitListMarkers: true})
	if err != nil {
		t.Fatal(err)
	}
	src := "1. First step.\n"
	if got, want := segmentTexts(t, p, src), []string{"1.", "First step."}; !slices.Equal(got, want) {
		t.Fatalf("older segmentation = %q, want %q", got, want)
	}
	out, err := p.Reconstruct([]byte(src), map[string]string{"block:1#1": "1.", "block:1#2": "Premier pas."})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "1. Premier pas.\n" {
		t.Errorf("export of older keys = %q", out)
	}
}

func TestFileOptions_SnapshotEngineDecidesListMarkers(t *testing.T) {
	cases := map[string]bool{
		"":     true, // stored without a snapshot
		"null": true,
		`{"rule_set":{"mode":"sentence"},"source":{"kind":"builtin","id":"builtin:conservative@1"}}`:            true,
		`{"rule_set":{"mode":"sentence"},"source":{"kind":"builtin","id":"builtin:conservative@1"},"engine":2}`: false,
	}
	for raw, split := range cases {
		opts, err := FileOptions(StoredFile{InlineHTML: true, Segmentation: []byte(raw)})
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if opts.SplitListMarkers != split {
			t.Errorf("%s: SplitListMarkers = %v, want %v", raw, opts.SplitListMarkers, split)
		}
	}
}

// HTML reads the list-marker choice through both of its option paths: the
// parser for a file with filter options, and the stored-source parser every
// HTML export uses. An older file splits the marker off and exports onto its
// own keys; a newer one keeps it with its sentence.
func TestSentenceSegments_HTMLFilterOptionsKeepTheMarkerChoice(t *testing.T) {
	const src = "<html><body><p>1. First step.</p></body></html>"
	for _, split := range []bool{true, false} {
		o := ParseOptions{InlineHTML: true, HTML: withAttrs(nil), SplitListMarkers: split}
		withOptions, err := GetParserWith("html", o)
		if err != nil {
			t.Fatal(err)
		}
		parsers := map[string]Parser{
			"filter options": withOptions,
			"stored source":  HTMLWithStoredSource(map[string]StoredSource{}, o),
		}
		for name, p := range parsers {
			segs, err := p.Parse([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			var texts []string
			translations := map[string]string{}
			for _, s := range segs {
				texts = append(texts, s.Text)
				translations[s.Key] = map[string]string{"1.": "1.", "First step.": "Premier pas.", "1. First step.": "1. Premier pas."}[s.Text]
			}
			want := []string{"1. First step."}
			if split {
				want = []string{"1.", "First step."}
			}
			if !slices.Equal(texts, want) {
				t.Errorf("%s, split %v: segments %q, want %q", name, split, texts, want)
				continue
			}
			out, err := p.Reconstruct([]byte(src), translations)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), "<p>1. Premier pas.</p>") {
				t.Errorf("%s, split %v: export = %s", name, split, out)
			}
		}
	}
}

// A file's filter profile and its segmentation engine are read together: the
// HTML options and the list-marker choice both survive.
func TestFileOptions_FilterProfileKeepsTheMarkerChoice(t *testing.T) {
	filter := []byte(`{"options":{"html":{}}}`)
	cases := map[string]bool{
		`{"rule_set":{"mode":"sentence"},"source":{"kind":"builtin","id":"builtin:conservative@1"}}`:            true,
		`{"rule_set":{"mode":"sentence"},"source":{"kind":"builtin","id":"builtin:conservative@1"},"engine":2}`: false,
	}
	for raw, split := range cases {
		opts, err := FileOptions(StoredFile{InlineHTML: true, Segmentation: []byte(raw), FilterProfile: filter})
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if opts.SplitListMarkers != split || opts.HTML == nil {
			t.Errorf("%s: SplitListMarkers = %v (want %v), HTML = %v", raw, opts.SplitListMarkers, split, opts.HTML)
		}
	}
}
