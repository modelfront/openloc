package preview

import (
	"strings"
	"testing"

	"openloc/internal/preview/previewtest"
)

func TestRenderSVG_ShowsTheDrawingWithoutActiveContent(t *testing.T) {
	in := `<?xml version="1.0" encoding="utf-8"?>
<!-- Generator: Adobe Illustrator -->
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [
	<!ENTITY ns_ai "http://ns.adobe.com/AdobeIllustrator/10.0/">
]>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 400 200" onload="alert(1)">
<script>alert(2)</script>
<text x="20" y="40" onclick="alert(3)">` + Wrap(7, "Energy saving window") + `</text>
<a href="javascript:alert(4)"><text>link</text></a>
<image width="2" height="2" xlink:href="data:image/png;base64,AAAA"></image>
<image width="2" height="2" href="data:image/svg+xml;base64,AAAA"></image>
<a xlink:href="data:image/png;base64,BBBB"><text>a picture as a link</text></a>
<use href="data:image/png;base64,CCCC"/>
</svg>`
	doc, err := RenderSVG([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindHTML {
		t.Fatalf("kind = %q", doc.Kind)
	}
	out := doc.HTML
	for _, bad := range []string{"<?xml", "ENTITY", "]>", "<script", "alert(", "onload", "onclick", "svg+xml", "Generator", "BBBB", "CCCC"} {
		if strings.Contains(out, bad) {
			t.Errorf("preview still has %q:\n%s", bad, out)
		}
	}
	for _, good := range []string{`<svg `, `viewBox="0 0 400 200"`, `xlink:href="data:image/png;base64,AAAA"`} {
		if !strings.Contains(out, good) {
			t.Errorf("preview lost %q:\n%s", good, out)
		}
	}
	if got := previewtest.Texts(out)[7]; got != "Energy saving window" {
		t.Errorf("segment 7 shows %q", got)
	}
}

func TestRenderSVG_NoRootIsAnError(t *testing.T) {
	if _, err := RenderSVG([]byte(`<?xml version="1.0"?><!-- nothing -->`)); err == nil {
		t.Error("a file without an <svg> element rendered")
	}
}

func TestSVG_IsAPreviewFormat(t *testing.T) {
	if !Supports("svg") || !UsesMarks("svg") {
		t.Error("svg is not previewed with marks")
	}
}
