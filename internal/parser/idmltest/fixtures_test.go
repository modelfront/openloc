package idmltest

import (
	"flag"
	"os"
	"testing"

	pt "openloc/internal/parser/pptxtest"
)

var update = flag.Bool("update", false, "rewrite the e2e IDML fixtures from their documents")

// The e2e tests upload committed copies of these documents.
var fixtures = map[string]func() Doc{
	"../../../e2e/fixtures/journey-brochure.idml": JourneyDoc,
	"../../../e2e/fixtures/preview-frames.idml":   PreviewFramesDoc,
	"../../../e2e/fixtures/parent-pages.idml":     ParentPagesDoc,
}

// Each copy must hold the same parts as its document: compressed bytes may
// differ between Go versions, so the parts are compared unzipped. Run with
// -update after changing a document.
func TestE2EFixturesAreCurrent(t *testing.T) {
	for path, doc := range fixtures {
		if *update {
			if err := os.WriteFile(path, Build(doc()), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s (run with -update to create it): %v", path, err)
		}
		want := Parts(doc())
		got := pt.ReadParts(t, content)
		if len(got) != len(want) {
			t.Errorf("%s has %d parts, its document %d (run with -update)", path, len(got), len(want))
		}
		for name, body := range want {
			if got[name] != body {
				t.Errorf("%s: part %s differs from its document (run with -update)", path, name)
			}
		}
	}
}
