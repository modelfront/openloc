package editor

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// The editor offers to join two sentences of one block in every format whose
// blocks are split into numbered sentences, MDX, InDesign, SVG and Flare included,
// and never across blocks.
func TestSameBlockSentenceFormats(t *testing.T) {
	for _, f := range []db.FileFormat{db.FileFormatMarkdown, db.FileFormatMdx, db.FileFormatHtml, db.FileFormatIdml, db.FileFormatSvg, db.FileFormatFlare} {
		if !sameBlock(f, "block:3#1", "block:3#2") {
			t.Errorf("%s: two sentences of one block do not join", f)
		}
		if sameBlock(f, "block:3#2", "block:4#1") {
			t.Errorf("%s: sentences of two blocks join", f)
		}
	}
}
