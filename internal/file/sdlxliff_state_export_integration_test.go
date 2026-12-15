package file_test

import (
	"context"
	"os"
	"testing"

	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// The translated SDLXLIFF writes each segment's OpenLoc confirmation and lock
// back into its sdl:seg: a segment confirmed and unlocked in OpenLoc is
// Translated and unlocked in the file, one set back to draft is Draft, an
// imported locked draft stays locked, and a reviewer's sign-off stays.
func TestIntegrationExportSDLXLIFF_WritesStateBack(t *testing.T) {
	f := newSnapshotFixture(t, "SDLStateExport")
	ctx := context.Background()
	content, err := os.ReadFile("../parser/testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Manual", "en", []string{"de"})
	fileID := f.uploadAs(t, project.ID, "manual.sdlxliff", "application/octet-stream", string(content))

	set := func(key, status string, locked bool) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE translations t SET status = $3::translation_status, locked = $4
			FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = $2`,
			fileID, key, status, locked); err != nil {
			t.Fatal(err)
		}
	}
	set("u1", "approved", false)       // imported Draft + locked, confirmed in OpenLoc
	set("u2:2", "needs_review", false) // imported Translated, back to draft
	// Rows uploaded before the import read the file's status: Draft and
	// unlocked although the file says Translated or locked. The export must
	// not downgrade them.
	set("u5", "needs_review", false)
	set("u4", "needs_review", false)
	if _, err := f.pool.Exec(ctx, `UPDATE translations t SET status_from_file = false FROM segments s
		WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key IN ('u4', 'u5')`, fileID); err != nil {
		t.Fatal(err)
	}

	out, _, err := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store).ExportFile(ctx, f.tenant.ID, fileID, "de")
	if err != nil {
		t.Fatal(err)
	}
	segs, err := parser.XLIFF{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*parser.SegmentMeta{}
	for _, s := range segs {
		got[s.Key] = s.Meta
	}
	for key, w := range map[string]struct {
		conf   string
		locked bool
	}{
		"u1":   {"Translated", false},
		"u2:2": {"Draft", false},
		"u3":   {"ApprovedSignOff", false},
		"u4":   {"Draft", true},
		"u5":   {"Translated", false},
	} {
		m := got[key]
		if m == nil || m.Raw["conf"] != w.conf || m.Locked != w.locked {
			t.Errorf("%s: meta %+v, want conf=%s locked=%v", key, m, w.conf, w.locked)
		}
	}
}
