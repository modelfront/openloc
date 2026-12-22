package parser

import (
	"bytes"
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
)

var (
	parentPagesAll     = strings.Join(it.ParentPagesAll, "|")
	parentPagesSkipped = strings.Join(it.ParentPagesSkipped, "|")
)

func TestIDML_ParentPagesOption(t *testing.T) {
	content := it.Build(it.ParentPagesDoc())
	cases := []struct {
		name string
		p    IDML
		want string
	}{
		{"no options", IDML{}, parentPagesAll},
		{"parent pages on", IDML{Options: &IDMLOptions{ParentPages: true}}, parentPagesAll},
		// The header is on a document page too, so it stays; the note and
		// the frame anchored in it are only on the parent page.
		{"parent pages off", IDML{Options: &IDMLOptions{ParentPages: false}}, parentPagesSkipped},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			segs, err := c.p.Parse(content)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(texts(segs), "|"); got != c.want {
				t.Fatalf("texts = %q, want %q", got, c.want)
			}
		})
	}
}

// A file read without parent pages exports their text in the source
// language and every other byte of their stories as it was.
func TestIDML_ParentPagesOffExportKeepsTheirText(t *testing.T) {
	content := it.Build(it.ParentPagesDoc())
	p := IDML{Options: &IDMLOptions{ParentPages: false}}
	segs, err := p.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	translations := map[string]string{}
	for _, s := range segs {
		translations[s.Key] = "DE " + s.Text
	}
	out, err := p.Reconstruct(content, translations)
	if err != nil {
		t.Fatal(err)
	}
	all := parseIDML(t, out)
	if got := strings.Join(texts(all), "|"); got != "DE Body text.|DE Header|Designer note.|Lorem ipsum.|DE Unplaced" {
		t.Fatalf("exported texts = %q", got)
	}
	before, after := zipEntries(t, content), zipEntries(t, out)
	for _, story := range it.ParentPagesOnly {
		name := it.StoryPart(story)
		if !bytes.Equal(after[name], before[name]) {
			t.Errorf("%s changed on export", name)
		}
	}
}

// The option reaches the parser from a stored file's filter snapshot, which
// is how import and every later export read the file.
func TestIDML_ParentPagesFromStoredSnapshot(t *testing.T) {
	content := it.Build(it.ParentPagesDoc())
	for snapshot, want := range map[string]string{
		`{"options":{"idml":{"parent_pages":false}}}`: parentPagesSkipped,
		`{"options":{"idml":{"parent_pages":true}}}`:  parentPagesAll,
		``: parentPagesAll,
	} {
		o, err := FileOptions(StoredFile{FilterProfile: []byte(snapshot)})
		if err != nil {
			t.Fatal(err)
		}
		p, err := GetParserWith("idml", o)
		if err != nil {
			t.Fatal(err)
		}
		segs, err := p.Parse(content)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(texts(segs), "|"); got != want {
			t.Errorf("snapshot %q: texts = %q, want %q", snapshot, got, want)
		}
	}
}
