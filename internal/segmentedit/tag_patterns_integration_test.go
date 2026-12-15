package segmentedit_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/ptr"
)

// A plain-text file read with tag patterns keeps its text as written in the
// rich text. Joining two pieces of a split segment, one of them with no chip,
// gives a joined target with "&" as typed and the chip kept.
func TestIntegrationJoin_TagPatternFileKeepsText(t *testing.T) {
	const chip = `<x id="1" ctype="x-pattern" original_markup="{{ x }}"/>`
	f := newFileFixture(t, "Tom & Jerry run {{ x }} fast.\n",
		[]fileSegment{{"line:1", "Tom & Jerry run  fast."}}, map[string][]string{"de": {"Tom & Jerry laufen  schnell."}})
	f.exec(t, `UPDATE files SET inline_html = false, filter_profile = $2 WHERE id = $1`, f.file.ID,
		`{"id": 1, "name": "Templates", "format": "txt", "builtin": false, "options": {"inline_html": false, "tag_patterns": [{"name": "", "pattern": "\\{\\{[\\s\\S]*?\\}\\}"}]}}`)
	f.exec(t, `UPDATE segments SET source_rich_text = $2 WHERE id = $1`, f.segs[0].ID, "Tom & Jerry run "+chip+" fast.")

	de := f.trs["de"][0]
	res := f.split(t, "de", de.ID, len("Tom & Jerry run"))
	second := res.TranslationIDs[1]
	f.exec(t, `UPDATE translations SET active_text = 'Tom & Jerry laufen', active_rich_text = NULL WHERE id = $1`, de.ID)
	f.exec(t, `UPDATE translations SET active_text = ' schnell.', active_rich_text = $2 WHERE id = $1`, second, chip+" schnell.")

	if rec := f.join(t, "de", de.ID, second); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	rich := ptr.Deref(f.translation(t, de.ID).ActiveRichText)
	if !strings.HasPrefix(rich, "Tom & Jerry laufen") || !strings.Contains(rich, `ctype="x-pattern"`) {
		t.Errorf("joined target rich = %q, want the chip-less piece as typed and the chip kept", rich)
	}
}
