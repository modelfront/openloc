package file_test

// A regex text file configuration reads a file OpenLoc has no parser for
// by its own patterns: an upload with one of its endings is read with its
// rules, an existing translation in the target group is imported, and the
// export writes each translation into the target group, keeping the rest of
// the file as it was.

import (
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

func TestIntegrationRegexTextFile(t *testing.T) {
	f := newSnapshotFixture(t, "RegexText")
	ctx := testutil.Ctx()
	endings := []string{".strings2"}
	profile, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{
		Name: "Strings2", Format: filterprofile.FormatRegex, Extensions: &endings,
		Options: &filterprofile.Options{
			Regex: &parser.RegexOptions{Rules: []parser.RegexRule{{Name: "Entry", Pattern: `^(?P<key>\w+)\t(?P<source>[^\t\n]*)\t(?P<target>[^\t\n]*)$`}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Regex", "en", []string{"fr"})

	const src = "// header\nsave\tSave all\t\nopen\tOpen\tOuvrir\n"
	id := f.uploadAs(t, project.ID, "app.strings2", "application/octet-stream", src)

	var format string
	var snapID int64
	if err := f.pool.QueryRow(ctx, `SELECT format::text, (filter_profile->>'id')::bigint FROM files WHERE id = $1`, id).Scan(&format, &snapID); err != nil {
		t.Fatal(err)
	}
	if format != "regex" || snapID != profile.ID {
		t.Fatalf("format = %s, snapshot = %d; want regex read with configuration %d", format, snapID, profile.ID)
	}
	if got := strings.Join(f.sources(t, id), "|"); got != "Save all|Open" {
		t.Fatalf("sources = %q", got)
	}
	// The target group's text is the segment's translation, to review.
	var imported, origin, status string
	if err := f.pool.QueryRow(ctx, `SELECT t.active_text, t.origin, t.status FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.source_text = 'Open'`, id).Scan(&imported, &origin, &status); err != nil {
		t.Fatal(err)
	}
	if imported != "Ouvrir" || origin != "file_import" || status != "needs_review" {
		t.Errorf("imported translation = %q (%s, %s), want Ouvrir from the file, to review", imported, origin, status)
	}

	want := "// header\nsave\tSave all\tFR:Save all\nopen\tOpen\tFR:Open\n"
	if out := f.export(t, id); out != want {
		t.Errorf("export = %q, want %q", out, want)
	}
}

// A regex text file's strings are plain text: text that looks like HTML is
// exported as typed, and the code a tag pattern turned into a tag comes
// back around the translation.
func TestIntegrationRegexTextFile_PlainTextAndTagPatterns(t *testing.T) {
	f := newSnapshotFixture(t, "RegexTextTags")
	ctx := testutil.Ctx()
	endings := []string{".msg"}
	if _, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{
		Name: "Messages", Format: filterprofile.FormatRegex, Extensions: &endings,
		Options: &filterprofile.Options{
			Regex:       &parser.RegexOptions{Rules: []parser.RegexRule{{Pattern: `^\w+ = (?P<source>.+)$`}}},
			TagPatterns: []parser.TagPattern{{Pattern: `%s`}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "RegexTags", "en", []string{"fr"})
	id := f.uploadAs(t, project.ID, "app.msg", "application/octet-stream", "a = Press <b> for %s now\nb = Use <i>this</i>\n")
	var inlineHTML bool
	var plain, rich string
	if err := f.pool.QueryRow(ctx, `SELECT f.inline_html, s.source_text, s.source_rich_text FROM files f
		JOIN segments s ON s.file_id = f.id WHERE f.id = $1 ORDER BY s.position LIMIT 1`, id).Scan(&inlineHTML, &plain, &rich); err != nil {
		t.Fatal(err)
	}
	// Plain text strings: the editor and the export write <b> as typed.
	if inlineHTML {
		t.Error("files.inline_html = true, want plain text strings")
	}
	// The tag pattern made %s a tag; <b> stays text.
	if plain != "Press <b> for  now" || !strings.HasPrefix(rich, "Press <b> for <x ") || !strings.Contains(rich, `original_markup="%s"`) {
		t.Errorf("source = %q, rich = %q; want %%s as a tag and <b> as text", plain, rich)
	}
	want := "a = FR:Press <b> for %s now\nb = FR:Use <i>this</i>\n"
	if out := f.exportRich(t, id); out != want {
		t.Errorf("export = %q, want %q", out, want)
	}
}
