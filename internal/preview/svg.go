package preview

import (
	"errors"
	"regexp"
)

// svgStyle fits the drawing to the pane.
const svgStyle = `body{margin:16px;background:#fff}svg{display:block;max-width:100%;height:auto}`

// svgProlog matches what may stand before the root <svg> element: the XML
// declaration, comments, processing instructions and the DOCTYPE with its
// entity declarations, which an HTML page would show as text.
var svgProlog = regexp.MustCompile(`^(?:\s+|<\?[\s\S]*?\?>|<!--[\s\S]*?-->|<!DOCTYPE[^\[>]*(?:\[[\s\S]*?\]\s*)?>)*`)

// svgRoot matches the root element's start.
var svgRoot = regexp.MustCompile(`^<svg[\s>/]`)

var errNoSVGRoot = errors.New("preview: no <svg> element")

// RenderSVG shows a marked SVG drawing inline in a page, sanitized like an
// HTML file: no scripts, event handlers or scripting addresses, and only
// picture data on an <image>.
func RenderSVG(marked []byte) (Document, error) {
	rest := marked[len(svgProlog.Find(marked)):]
	if !svgRoot.Match(rest) {
		return Document{}, errNoSVGRoot
	}
	out, err := SanitizeHTML([]byte(page(svgStyle, string(rest))))
	if err != nil {
		return Document{}, err
	}
	return Document{Kind: KindHTML, HTML: out}, nil
}
