package portal

import (
	"strings"
	"testing"

	"openloc/internal/httputil"
)

// The portal takes an SVG drawing, which comes back translated in its own
// form, and answers an Illustrator file with how to save it as SVG.
func TestCheckFile_SVGAndIllustrator(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text x="1" y="2">Energy saving window</text></svg>`)
	if err := checkFile("sticker.svg", svg, []string{"de"}); err != nil {
		t.Errorf("an SVG was refused: %v", err)
	}
	err := checkFile("logo.ai", []byte("%PDF-1.6"), []string{"de"})
	msg, _ := httputil.AsClientError(err)
	if !strings.Contains(msg, "select SVG (svg) as the format") {
		t.Errorf("an .ai file got %q", msg)
	}
}
