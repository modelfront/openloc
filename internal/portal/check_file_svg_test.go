package portal

import (
	"strings"
	"testing"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// The portal takes an SVG drawing, which comes back translated in its own
// form, and answers an Illustrator file with how to save it as SVG.
func TestCheckFormat_SVGAndIllustrator(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text x="1" y="2">Energy saving window</text></svg>`)
	check := func(name string, content []byte) error {
		return checkFormat(name, parser.DetectFormat(name, content), content, []string{"de"})
	}
	if err := check("sticker.svg", svg); err != nil {
		t.Errorf("an SVG was refused: %v", err)
	}
	err := check("logo.ai", []byte("%PDF-1.6"))
	msg, _ := httputil.AsClientError(err)
	if !strings.Contains(msg, "select SVG (svg) as the format") {
		t.Errorf("an .ai file got %q", msg)
	}
}
