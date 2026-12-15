package parser

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	pt "openloc/internal/parser/pptxtest"
)

func TestReadPPTXLayout_ThemeColoursBulletsAndGroups(t *testing.T) {
	const inch = 914400
	accent := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, "Accent"))), 0, 0, inch, inch,
		`<a:solidFill><a:schemeClr val="accent1"><a:lumMod val="50000"/></a:schemeClr></a:solidFill>`)
	list := pt.At(pt.TextBox(3,
		`<a:p><a:pPr><a:buAutoNum type="arabicPeriod"/></a:pPr>`+pt.R(`lang="en-US"`, "One")+`</a:p>`,
		`<a:p><a:pPr><a:buAutoNum type="arabicPeriod"/></a:pPr>`+pt.R(`lang="en-US"`, "Two")+`</a:p>`,
		`<a:p><a:pPr><a:buChar char="•"/></a:pPr>`+pt.R(`lang="en-US"`, "Dot")+`</a:p>`,
	), 0, inch, inch, inch)
	// A group whose child space is twice its size on the slide.
	inner := pt.At(pt.TextBox(5, pt.P(pt.R(`lang="en-US"`, "Grouped"))), 2*inch, 2*inch, 2*inch, 2*inch)
	group := `<p:grpSp><p:nvGrpSpPr><p:cNvPr id="4" name="Group"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>` +
		`<p:grpSpPr><a:xfrm><a:off x="914400" y="914400"/><a:ext cx="914400" cy="914400"/><a:chOff x="0" y="0"/><a:chExt cx="1828800" cy="1828800"/></a:xfrm></p:grpSpPr>` +
		inner + `</p:grpSp>`
	deck, err := ReadPPTXLayout(context.Background(), pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: accent + list + group}}}))
	if err != nil {
		t.Fatal(err)
	}
	shapes := deck.Slides[0].Shapes
	if len(shapes) != 3 {
		t.Fatalf("got %d shapes, want 3", len(shapes))
	}
	// accent1 4472C4 at half its lightness.
	if got := shapes[0].Fill.Color; got != "#203864" {
		t.Errorf("accent fill = %q, want #203864", got)
	}
	var bullets []string
	for _, p := range shapes[1].Text.Paragraphs {
		bullets = append(bullets, p.Bullet)
	}
	if want := []string{"1.", "2.", "•"}; len(bullets) != 3 || bullets[0] != want[0] || bullets[1] != want[1] || bullets[2] != want[2] {
		t.Errorf("bullets = %q, want %q", bullets, want)
	}
	g := shapes[2]
	if g.X != 2*inch || g.Y != 2*inch || g.W != inch || g.H != inch {
		t.Errorf("grouped shape at %d,%d %d×%d; want the group's scale applied: %d,%d %d×%d", g.X, g.Y, g.W, g.H, 2*inch, 2*inch, inch, inch)
	}
}

func TestAutoNumber(t *testing.T) {
	for _, c := range []struct {
		scheme string
		n      int
		want   string
	}{
		{"arabicPeriod", 3, "3."},
		{"alphaLcParenR", 28, "ab)"},
		{"romanUcPeriod", 14, "XIV."},
		{"arabicParenBoth", 2, "(2)"},
	} {
		if got := autoNumber(c.scheme, c.n); got != c.want {
			t.Errorf("autoNumber(%q, %d) = %q, want %q", c.scheme, c.n, got, c.want)
		}
	}
}

// A SmartArt drawing whose own frame names a diagram that resolves back to
// that drawing must not loop: the preview draws it once and stops.
func TestReadPPTXLayout_SelfReferencingDiagramStops(t *testing.T) {
	loop := `<p:graphicFrame xmlns:p="` + pt.NSP + `"><p:nvGraphicFramePr><p:cNvPr id="9" name="Loop"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>` +
		`<p:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></p:xfrm>` +
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram">` +
		`<dgm:relIds xmlns:r="` + pt.NSR + `" r:dm="` + pt.SmartArtDataRelID + `"/></a:graphicData></a:graphic></p:graphicFrame>`
	deck := pt.Deck{Slides: []pt.Slide{{
		Shapes:   pt.SmartArtFrame(3),
		SmartArt: &pt.SmartArt{Points: pt.DocPoint("0") + pt.NodePoint("1", pt.P(pt.R(`lang="en-US"`, "Step"))), Drawing: loop},
	}}}
	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="` + pt.SmartArtDataRelID + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/diagramData" Target="data1.xml"/>` +
		`<Relationship Id="` + pt.SmartArtDrawingRelID + `" Type="http://schemas.microsoft.com/office/2007/relationships/diagramDrawing" Target="drawing1.xml"/>` +
		`</Relationships>`
	content := pt.BuildWith(deck, map[string]string{"ppt/diagrams/_rels/drawing1.xml.rels": rels})
	done := make(chan error, 1)
	go func() {
		_, err := ReadPPTXLayout(context.Background(), content)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReadPPTXLayout: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ReadPPTXLayout did not return: the diagram loops")
	}
}

// A picture several shapes use is read and charged to the media budget once.
func TestReadPPTXLayout_RepeatedPictureIsChargedOnce(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nsame picture")
	old := maxPPTXMediaBytes
	maxPPTXMediaBytes = int64(len(png)) + 1
	defer func() { maxPPTXMediaBytes = old }()
	deck, err := ReadPPTXLayout(context.Background(), pt.Build(pt.Deck{Slides: []pt.Slide{{
		Shapes: pt.Picture(2, "Logo") + pt.Picture(3, "Logo again"), Image: png,
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range deck.Slides[0].Shapes {
		if s.Fill.Image == nil {
			t.Errorf("picture %d lost its image: the same picture was charged twice", i)
		}
	}
}

// A slide that hides background graphics hides the layout's own shapes too.
func TestReadPPTXLayout_HiddenBackgroundGraphicsHideTheLayoutsShapes(t *testing.T) {
	layoutShape := pt.At(pt.TextBox(5, pt.P(pt.R(`lang="en-US"`, "Layout logo"))), 0, 0, 914400, 914400)
	layout := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<p:sldLayout xmlns:a="` + pt.NSA + `" xmlns:r="` + pt.NSR + `" xmlns:p="` + pt.NSP + `" type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` +
		`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` + layoutShape +
		`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`
	base := pt.Deck{Slides: []pt.Slide{{Shapes: ""}}}
	parts := pt.Parts(base)
	hidden := strings.Replace(parts["ppt/slides/slide1.xml"], "<p:sld ", `<p:sld showMasterSp="0" `, 1)
	for name, slide := range map[string]string{"shown": parts["ppt/slides/slide1.xml"], "hidden": hidden} {
		deck, err := ReadPPTXLayout(context.Background(), pt.BuildWith(base, map[string]string{
			"ppt/slideLayouts/slideLayout1.xml": layout, "ppt/slides/slide1.xml": slide,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := len(deck.Slides[0].Shapes), map[string]int{"shown": 1, "hidden": 0}[name]; got != want {
			t.Errorf("%s background graphics: %d layout shapes drawn, want %d", name, got, want)
		}
	}
}

// A theme without a colour scheme and a layout without a shape tree still
// draw: the deck parses, so its preview must not fail.
func TestReadPPTXLayout_MissingThemeColoursAndLayoutTree(t *testing.T) {
	theme := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<a:theme xmlns:a="` + pt.NSA + `" name="Bare"><a:themeElements/></a:theme>`
	layout := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<p:sldLayout xmlns:a="` + pt.NSA + `" xmlns:r="` + pt.NSR + `" xmlns:p="` + pt.NSP + `"><p:cSld/></p:sldLayout>`
	shapes := pt.Placeholder(2, "title", pt.P(pt.R(`lang="en-US"`, "Title"))) +
		pt.At(pt.TextBox(3, pt.P(pt.R(`lang="en-US"`, "Body"))), 0, 0, 914400, 914400,
			`<a:solidFill><a:schemeClr val="accent1"/></a:solidFill>`)
	deck, err := ReadPPTXLayout(context.Background(), pt.BuildWith(pt.Deck{Slides: []pt.Slide{{Shapes: shapes}}},
		map[string]string{"ppt/theme/theme1.xml": theme, "ppt/slideLayouts/slideLayout1.xml": layout}))
	if err != nil {
		t.Fatalf("ReadPPTXLayout: %v", err)
	}
	if len(deck.Slides[0].Shapes) != 1 || len(deck.Slides[0].Unplaced) != 1 {
		t.Errorf("got %d shapes and %d unplaced texts, want 1 and 1", len(deck.Slides[0].Shapes), len(deck.Slides[0].Unplaced))
	}
}

// fanOutDeck is a slide whose SmartArt drawing holds frames that name a
// second drawing, which holds frames naming a third, and so on: levels
// drawings, each with fanOut frames to the next.
func fanOutDeck(levels, fanOut int) []byte {
	frame := `<p:graphicFrame xmlns:p="` + pt.NSP + `"><p:nvGraphicFramePr><p:cNvPr id="9" name="Frame"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>` +
		`<p:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></p:xfrm>` +
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram">` +
		`<dgm:relIds xmlns:r="` + pt.NSR + `" r:dm="` + pt.SmartArtDataRelID + `"/></a:graphicData></a:graphic></p:graphicFrame>`
	drawing := func(body string) string {
		return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<dsp:drawing xmlns:dgm="` + pt.NSDgm + `" xmlns:dsp="` + pt.NSDsp + `" xmlns:a="` + pt.NSA + `"><dsp:spTree>` + body + `</dsp:spTree></dsp:drawing>`
	}
	rels := func(next string) string {
		return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="` + pt.SmartArtDataRelID + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/diagramData" Target="data1.xml"/>` +
			`<Relationship Id="` + pt.SmartArtDrawingRelID + `" Type="http://schemas.microsoft.com/office/2007/relationships/diagramDrawing" Target="` + next + `"/>` +
			`</Relationships>`
	}
	frames := strings.Repeat(frame, fanOut)
	parts := map[string]string{}
	for k := 1; k <= levels; k++ {
		name := fmt.Sprintf("drawing%d.xml", k)
		body := frames
		if k == levels {
			body = pt.DrawingShape("1", pt.P(pt.R(`lang="en-US"`, "Leaf")))
		}
		parts["ppt/diagrams/"+name] = drawing(body)
		parts["ppt/diagrams/_rels/"+name+".rels"] = rels(fmt.Sprintf("drawing%d.xml", k+1))
	}
	return pt.BuildWith(pt.Deck{Slides: []pt.Slide{{
		Shapes:   pt.SmartArtFrame(3),
		SmartArt: &pt.SmartArt{Points: pt.DocPoint("0") + pt.NodePoint("1", pt.P(pt.R(`lang="en-US"`, "Step"))), Drawing: frames},
	}}}, parts)
}

// A chain of drawings that each fan out to the next must not multiply the
// work: SmartArt never nests inside a drawing, so the preview does not follow
// a diagram frame found in one.
func TestReadPPTXLayout_FanOutDiagramChainStaysSmall(t *testing.T) {
	content := fanOutDeck(40, 2)
	type result struct {
		deck PPTXDeck
		err  error
	}
	done := make(chan result, 1)
	go func() {
		d, err := ReadPPTXLayout(context.Background(), content)
		done <- result{d, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("ReadPPTXLayout: %v", r.err)
		}
		if n := len(r.deck.Slides[0].Shapes); n > 10 {
			t.Errorf("drew %d shapes from a chain of nested diagrams, want a handful", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ReadPPTXLayout did not return: nested diagrams multiply the work")
	}
}

// A run's text in a CDATA section is drawn without the markers, as the
// parser reads it and PowerPoint shows it.
func TestReadPPTXLayout_CDATARunIsText(t *testing.T) {
	run := `<a:r><a:rPr lang="en-US"/><a:t>&lt;<![CDATA[20 & 25]]></a:t></a:r>`
	box := pt.At(pt.TextBox(2, pt.P(run)), 0, 0, 914400, 914400)
	deck, err := ReadPPTXLayout(context.Background(), pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: box}}}))
	if err != nil {
		t.Fatal(err)
	}
	shapes := deck.Slides[0].Shapes
	if len(shapes) != 1 || shapes[0].Text == nil || len(shapes[0].Text.Paragraphs) != 1 || len(shapes[0].Text.Paragraphs[0].Runs) != 1 {
		t.Fatalf("want one shape with one run, got %+v", shapes)
	}
	if got := shapes[0].Text.Paragraphs[0].Runs[0].Text; got != "<20 & 25" {
		t.Errorf("run text = %q, want %q", got, "<20 & 25")
	}
}
