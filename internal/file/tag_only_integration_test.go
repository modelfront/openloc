package file_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

type tagOnlyRow struct {
	text, rich, status, origin string
	textNull, locked           bool
}

// tagOnlyRows reads each segment's translation in lang, keyed by segment key.
func tagOnlyRows(t *testing.T, f snapshotFixture, fileID int64, lang string) map[string]tagOnlyRow {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT s.segment_key, t.active_text IS NULL, coalesce(t.active_text, ''), coalesce(t.active_rich_text, ''),
		       t.status::text, coalesce(t.origin::text, ''), t.locked
		FROM segments s JOIN translations t ON t.segment_id = s.id AND t.target_language = $2
		WHERE s.file_id = $1`, fileID, lang)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]tagOnlyRow{}
	for rows.Next() {
		var key string
		var r tagOnlyRow
		if err := rows.Scan(&key, &r.textNull, &r.text, &r.rich, &r.status, &r.origin, &r.locked); err != nil {
			t.Fatal(err)
		}
		out[key] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A Trados file's tag-only segments (a page-number field, an image) are
// imported like any other: a tags-only target with the file's lock and
// confirmation, and one with no target gets its source tags, as a draft,
// in every target language.
func TestIntegrationUpload_TagOnlySegments(t *testing.T) {
	f := newSnapshotFixture(t, "TagOnlyImport")
	content, err := os.ReadFile("../parser/testdata/tag_only.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Guide", "en", []string{"de", "fr"})
	fileID := f.uploadAs(t, project.ID, "guide.sdlxliff", "application/octet-stream", string(content))

	de := tagOnlyRows(t, f, fileID, "de")
	if len(de) != 7 {
		t.Fatalf("got %d segments, want 7: %+v", len(de), de)
	}
	for key, want := range map[string]tagOnlyRow{
		"t1":   {text: "Einleitung", status: "approved", origin: "file_import"},
		"t2":   {rich: `<x id="12"></x>`, status: "approved", origin: "file_import", locked: true},
		"t3":   {rich: `<x id="13"></x>`, status: "needs_review", origin: "file_import"},
		"t4:5": {rich: `<x id="14"></x>`, status: "approved", origin: "file_import"},
		"t5":   {rich: `<g id="20"><x id="21"></x></g>`, status: "needs_review", origin: "file_import"},
	} {
		if got := de[key]; got != want {
			t.Errorf("de %s = %+v, want %+v", key, got, want)
		}
	}

	// French has no target in the file: text segments stay empty, tag-only
	// ones get their source tags, unlocked.
	fr := tagOnlyRows(t, f, fileID, "fr")
	if got := fr["t1"]; !got.textNull {
		t.Errorf("fr t1 = %+v, want no target", got)
	}
	for key, rich := range map[string]string{"t2": `<x id="12"></x>`, "t3": `<x id="13"></x>`, "t4:5": `<x id="14"></x>`} {
		want := tagOnlyRow{rich: rich, status: "needs_review", origin: "file_import"}
		if got := fr[key]; got != want {
			t.Errorf("fr %s = %+v, want %+v", key, got, want)
		}
	}
}

// An untouched upload exports as it came in, the empty tag-only targets
// filled with their source tags.
func TestIntegrationExport_TagOnlyUntouched(t *testing.T) {
	f := newSnapshotFixture(t, "TagOnlyExport")
	ctx := context.Background()
	content, err := os.ReadFile("../parser/testdata/tag_only.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Guide", "en", []string{"de"})
	fileID := f.uploadAs(t, project.ID, "guide.sdlxliff", "application/octet-stream", string(content))

	out, _, err := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store).ExportFile(ctx, f.tenant.ID, fileID, "de")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`<target><mrk mtype="seg" mid="3"/></target>
        <sdl:seg-defs><sdl:seg id="3"/>`, `<target><mrk mtype="seg" mid="3"><x id="13"/></mrk></target>
        <sdl:seg-defs><sdl:seg id="3" conf="Draft"/>`,
		`<seg-source><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></seg-source>`,
		`<seg-source><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></seg-source><target><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></target>`,
	).Replace(string(content))
	if withoutApprovalMarkers(string(out)) != want {
		t.Fatalf("export:\n%s\nwant:\n%s", out, want)
	}
}

// A file that names a regional form of the job's language (de-DE in a de
// project) exports with its own spelling and comes back by re-import.
func TestIntegrationReimport_RegionalFormOfBareLanguage(t *testing.T) {
	f := newSnapshotFixture(t, "RegionalReimport")
	ctx := context.Background()
	content, err := os.ReadFile("../parser/testdata/tag_only.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Guide", "en", []string{"de"})
	fileID := f.uploadAs(t, project.ID, "guide.sdlxliff", "application/octet-stream", string(content))
	out, _, err := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store).ExportFile(ctx, f.tenant.ID, fileID, "de")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `target-language="de-DE"`) {
		t.Fatal("the export should keep the file's de-DE")
	}
	rec := testutil.DoFileUploadWithRole(t, f.router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=de&dry_run=true", fileID),
		"guide.sdlxliff", string(out), f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// In a project with both de and de-AT, a file naming de-AT does not go into
// the de job.
func TestIntegrationReimport_OtherRegionalTargetRefused(t *testing.T) {
	f := newSnapshotFixture(t, "RegionalTargets")
	content, err := os.ReadFile("../parser/testdata/tag_only.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Guide", "en", []string{"de", "de-at"})
	fileID := f.uploadAs(t, project.ID, "guide.sdlxliff", "application/octet-stream", string(content))
	atFile := strings.Replace(string(content), `target-language="de-DE"`, `target-language="de-AT"`, 1)
	rec := testutil.DoFileUploadWithRole(t, f.router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=de&dry_run=true", fileID),
		"guide.sdlxliff", atFile, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}
