package translation

import (
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A tag-pattern chip is not a foreign tag: the export writes the source's
// code in its place. A real tag the source lacks still is one.
func TestForeignTagIssuesIgnoresPatternChips(t *testing.T) {
	file := db.File{InlineHtml: true, Format: db.FileFormatJsonI18n}
	sourceRich := `<g id="1" ctype="bold">Hi</g> <x id="2" ctype="x-pattern" original_markup="{{ name }}"/>`
	ok := `<g id="1" ctype="bold">Salut</g> <x id="2" ctype="x-pattern"/>`
	if issues := foreignTagIssues(file, "Hi ", &sourceRich, "Salut ", &ok); len(issues) != 0 {
		t.Errorf("pattern chip read as a foreign tag: %+v", issues)
	}
	bad := ok + ` <i>x</i>`
	issues := foreignTagIssues(file, "Hi ", &sourceRich, "Salut x", &bad)
	if len(issues) == 0 || !strings.Contains(issues[0].Message, "<i>") {
		t.Errorf("issues = %+v, want the <i> tag refused", issues)
	}
}
