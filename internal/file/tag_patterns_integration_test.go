package file_test

// A filter profile's tag patterns turn code in an upload's strings into
// protected chips, kept in the file's snapshot, and the export writes the
// code back from the source.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

// exportRich exports fileID to French after giving every segment a
// translation of "FR:" and its source, rich text included.
func (f snapshotFixture) exportRich(t *testing.T, fileID int64) string {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE translations t
		SET active_text = 'FR:' || s.source_text,
		    active_rich_text = CASE WHEN s.source_rich_text IS NULL THEN NULL ELSE 'FR:' || s.source_rich_text END
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, fileID); err != nil {
		t.Fatal(err)
	}
	return f.export(t, fileID)
}

// A Markdown file with no profile picked gets the Markdown Default: its
// template code and HTML tags become chips, the source text leaves them out,
// the rich text keeps the text around them as written ("&" is "&"), and the
// export writes the code back around the translation. A paragraph with no
// code has no rich text, and its translation is written exactly as typed,
// entity-like text included. A "<" with no letter after it is text; an HTML
// tag is one tag with its attributes, an image's alt text included.
func TestIntegrationTagPatterns_MarkdownDefault(t *testing.T) {
	f := newSnapshotFixture(t, "TagPatternsMD")
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Docs", "en", []string{"fr"})
	doc := "# Hello {{ site.name }}\n\nUse {% include note.html %} here & <b>now</b>.\n\nOur R&amp;D team.\n\nIf x < y, see <img alt=\"Logo\" src=\"l.png\">.\n"
	fileID := f.uploadAs(t, project.ID, "doc.md", "text/markdown", doc)

	s := snapshotOf(t, f, fileID)
	if !s.Builtin || s.Format != filterprofile.FormatMarkdown || len(s.Options.TagPatterns) != 3 {
		t.Fatalf("snapshot = %+v, want the Markdown Default with three tag patterns", s)
	}
	if got := segmentTexts(t, f.pool, fileID); got != "# Hello |Use  here & now.|Our R&amp;D team.|If x < y, see ." {
		t.Errorf("source texts = %q, want the code and tags left out", got)
	}
	var rich string
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT source_rich_text FROM segments WHERE file_id = $1 AND position = 1`, fileID).Scan(&rich); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rich, `original_markup="{% include note.html %}"`) || !strings.Contains(rich, `original_markup="&lt;b&gt;"`) || !strings.Contains(rich, " here & <x ") {
		t.Errorf("rich = %q, want chips for the code and <b>, and the text as written", rich)
	}

	var img string
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT source_rich_text FROM segments WHERE file_id = $1 AND position = 3`, fileID).Scan(&img); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(img, "If x < y, see <x ") || !strings.Contains(img, `original_markup="&lt;img alt=&quot;Logo&quot; src=&quot;l.png&quot;&gt;"`) {
		t.Errorf("rich = %q, want \" < \" as text and the whole <img> as one chip", img)
	}

	if got, want := f.exportRich(t, fileID), "FR:# Hello {{ site.name }}\n\nFR:Use {% include note.html %} here & <b>now</b>.\n\nFR:Our R&amp;D team.\n\nFR:If x < y, see <img alt=\"Logo\" src=\"l.png\">.\n"; got != want {
		t.Errorf("export = %q, want %q", got, want)
	}
}

// An org TXT profile with its own pattern, picked by the project: the file
// keeps the pattern after the project goes back to the Default, and its
// export restores the code; a TXT file uploaded under the Default has no
// chips.
func TestIntegrationTagPatterns_OrgProfileSnapshot(t *testing.T) {
	f := newSnapshotFixture(t, "TagPatternsTXT")
	ctx := testutil.Ctx()
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "App", "en", []string{"fr"})
	off := false
	buttons, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "Buttons", Format: "txt", Options: &filterprofile.Options{
		InlineHTML: &off, TagPatterns: []parser.TagPattern{{Name: "Button", Pattern: `\[[^\]]+\]`}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"txt": &buttons.ID}); err != nil {
		t.Fatal(err)
	}
	withPattern := f.uploadAs(t, project.ID, "ui.txt", "text/plain", "Press [OK] <now>\n")
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"txt": nil}); err != nil {
		t.Fatal(err)
	}
	without := f.uploadAs(t, project.ID, "ui2.txt", "text/plain", "Press [OK] now\n")

	if got := segmentTexts(t, f.pool, withPattern); got != "Press  <now>" {
		t.Errorf("source = %q, want the button code left out", got)
	}
	if got := segmentTexts(t, f.pool, without); got != "Press [OK] now" {
		t.Errorf("Default profile source = %q, want no chips", got)
	}
	if got, want := f.exportRich(t, withPattern), "FR:Press [OK] <now>\n"; got != want {
		t.Errorf("export = %q, want %q", got, want)
	}
}

func snapshotOf(t *testing.T, f snapshotFixture, fileID int64) filterprofile.Snapshot {
	t.Helper()
	var raw []byte
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT filter_profile FROM files WHERE id = $1`, fileID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var s filterprofile.Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("snapshot %s: %v", raw, err)
	}
	return s
}
