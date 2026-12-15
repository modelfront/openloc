package segmentedit_test

import (
	"net/http"
	"testing"

	"openloc/internal/ptr"
)

// A unit of a text sentence and two tag-only sentences (a field, an image).
const tagOnlyXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns="urn:oasis:names:tc:xliff:document:1.2" version="1.2">
  <file original="a.txt" datatype="plaintext" source-language="en" target-language="de">
    <body>
      <trans-unit id="a1">
        <source>Page</source>
        <seg-source><mrk mtype="seg" mid="1">Page</mrk><mrk mtype="seg" mid="2"><x id="1"/></mrk><mrk mtype="seg" mid="3"><x id="2"/></mrk></seg-source>
        <target><mrk mtype="seg" mid="1">Seite</mrk><mrk mtype="seg" mid="2"><x id="1"/></mrk><mrk mtype="seg" mid="3"><x id="2"/></mrk></target>
      </trans-unit>
    </body>
  </file>
</xliff>`

// Joining a row whose target is tags alone adds no space the source does not
// have: text + tags, tags + text and tags + tags join with nothing between
// them, and the kept row is still a valid target.
func TestIntegrationJoin_TagsOnlyTargetsAddNoSpace(t *testing.T) {
	for _, tc := range []struct {
		name     string
		join     [2]int
		wantText string
		wantRich string
	}{
		{"text then tags", [2]int{0, 1}, "Seite", `Seite<x id="1"></x>`},
		{"tags then tags", [2]int{1, 2}, "", `<x id="1"></x><x id="2"></x>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTagOnlyJoinFixture(t)
			de := f.trs["de"]
			if rec := f.join(t, "de", de[tc.join[0]].ID, de[tc.join[1]].ID); rec.Code != http.StatusOK {
				t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
			}
			got := f.translation(t, de[tc.join[0]].ID)
			if ptr.Deref(got.ActiveText) != tc.wantText || ptr.Deref(got.ActiveRichText) != tc.wantRich {
				t.Errorf("joined target %q / %q, want %q / %q", ptr.Deref(got.ActiveText), ptr.Deref(got.ActiveRichText), tc.wantText, tc.wantRich)
			}
		})
	}

	// Tags then text: the first row's target is tags alone, the second's text.
	t.Run("tags then text", func(t *testing.T) {
		f := newTagOnlyJoinFixture(t)
		de := f.trs["de"]
		f.exec(t, `UPDATE translations SET active_text = 'Seite', active_rich_text = NULL WHERE id = $1`, de[2].ID)
		if rec := f.join(t, "de", de[1].ID, de[2].ID); rec.Code != http.StatusOK {
			t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
		}
		got := f.translation(t, de[1].ID)
		if ptr.Deref(got.ActiveText) != "Seite" || ptr.Deref(got.ActiveRichText) != `<x id="1"></x>Seite` {
			t.Errorf("joined target %q / %q, want %q / %q", ptr.Deref(got.ActiveText), ptr.Deref(got.ActiveRichText), "Seite", `<x id="1"></x>Seite`)
		}
	})
}

// Text, then tags, then text, joined in one call: the two text pieces keep
// the space between them that joining the same rows in two steps gives.
func TestIntegrationJoin_TextAroundTagsOnlyTarget(t *testing.T) {
	joined := func(steps bool) (string, string) {
		t.Helper()
		f := newTagOnlyJoinFixture(t)
		de := f.trs["de"]
		f.exec(t, `UPDATE translations SET active_text = 'Weiter', active_rich_text = NULL WHERE id = $1`, de[2].ID)
		joins := [][]int64{{de[0].ID, de[1].ID, de[2].ID}}
		if steps {
			joins = [][]int64{{de[0].ID, de[1].ID}, {de[0].ID, de[2].ID}}
		}
		for _, ids := range joins {
			if rec := f.join(t, "de", ids...); rec.Code != http.StatusOK {
				t.Fatalf("join %v: %d %s", ids, rec.Code, rec.Body.String())
			}
		}
		got := f.translation(t, de[0].ID)
		return ptr.Deref(got.ActiveText), ptr.Deref(got.ActiveRichText)
	}
	text, rich := joined(false)
	if text != "Seite Weiter" || rich != `Seite<x id="1"></x> Weiter` {
		t.Errorf("one join: %q / %q, want %q / %q", text, rich, "Seite Weiter", `Seite<x id="1"></x> Weiter`)
	}
	if stepText, stepRich := joined(true); stepText != text || stepRich != rich {
		t.Errorf("two joins: %q / %q, one join: %q / %q", stepText, stepRich, text, rich)
	}
}

func newTagOnlyJoinFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFileFixture(t, tagOnlyXLIFF, []fileSegment{{"a1:1", "Page"}, {"a1:2", ""}, {"a1:3", ""}},
		map[string][]string{"de": {"Seite", "x", "x"}})
	f.exec(t, `UPDATE files SET format = 'xliff' WHERE id = $1`, f.file.ID)
	for i, tags := range []string{`<x id="1"></x>`, `<x id="2"></x>`} {
		f.exec(t, `UPDATE segments SET source_rich_text = $2 WHERE id = $1`, f.segs[i+1].ID, tags)
		f.exec(t, `UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1`, f.trs["de"][i+1].ID, tags)
	}
	return f
}
