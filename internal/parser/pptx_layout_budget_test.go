package parser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pt "openloc/internal/parser/pptxtest"
)

// withBudgets sets the read and shape budgets for one test.
func withBudgets(t *testing.T, read, shapes int) {
	t.Helper()
	oldRead, oldShapes := maxPPTXLayoutRead, maxPPTXLayoutShapes
	maxPPTXLayoutRead, maxPPTXLayoutShapes = read, shapes
	t.Cleanup(func() { maxPPTXLayoutRead, maxPPTXLayoutShapes = oldRead, oldShapes })
}

// budgetCase reads a small and a large deck of the same kind: the small one
// fits the budget, the large one is refused for the reason given.
func budgetCase(t *testing.T, small, large []byte, reason string) {
	t.Helper()
	if _, err := ReadPPTXLayout(context.Background(), small); err != nil {
		t.Fatalf("small deck: %v, want it to fit the budget", err)
	}
	_, err := ReadPPTXLayout(context.Background(), large)
	if !errors.Is(err, ErrPPTXTooLarge) || !strings.Contains(err.Error(), reason) {
		t.Fatalf("large deck: err = %v, want ErrPPTXTooLarge with %q", err, reason)
	}
}

// placed is a drawing shape with a box, so it is drawn.
func placed(shape string) string {
	return strings.Replace(shape, "<dsp:spPr/>",
		`<dsp:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm></dsp:spPr>`, 1)
}

func framesDeck(frames int, drawing string) []byte {
	return pt.Build(pt.Deck{Slides: []pt.Slide{{
		Shapes:   strings.Repeat(pt.SmartArtFrame(3), frames),
		SmartArt: &pt.SmartArt{Points: pt.DocPoint("0"), Drawing: drawing},
	}}})
}

// Each frame that shows a drawing draws its shapes again; they count
// against the deck's shape budget.
func TestReadPPTXLayout_ShapeBudget(t *testing.T) {
	withBudgets(t, maxPPTXLayoutRead, 10)
	drawing := placed(pt.DrawingShape("1", pt.P(pt.R(`lang="en-US"`, "A"))))
	budgetCase(t, framesDeck(5, drawing), framesDeck(20, drawing), "shapes to draw")
}

// Shapes that are never drawn still cost their elements on every frame.
// Each shape holds 21 elements and no text, so only the subtree charge can
// pass the budget: 50 frames of 100 shapes are 5,000 shapes but 105,000
// elements.
func TestReadPPTXLayout_ReadBudgetCountsUndrawnShapes(t *testing.T) {
	withBudgets(t, 20_000, maxPPTXLayoutShapes)
	drawing := strings.Repeat("<dsp:sp>"+strings.Repeat("<dsp:x/>", 20)+"</dsp:sp>", 100)
	budgetCase(t, framesDeck(5, drawing), framesDeck(50, drawing), "units to read")
}

// The text of a shape that many frames show is read once per frame.
func TestReadPPTXLayout_ReadBudgetCountsRepeatedText(t *testing.T) {
	withBudgets(t, 200_000, maxPPTXLayoutShapes)
	drawing := placed(pt.DrawingShape("1", pt.P(pt.R(`lang="en-US"`, strings.Repeat("x", 20_000)))))
	budgetCase(t, framesDeck(2, drawing), framesDeck(50, drawing), "units to read")
}

// slidesWithLayout is n empty slides on a layout holding layoutShapes.
func slidesWithLayout(n int, layoutShapes string) []byte {
	layout := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<p:sldLayout xmlns:a="` + pt.NSA + `" xmlns:r="` + pt.NSR + `" xmlns:p="` + pt.NSP + `" type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` +
		`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` + layoutShapes +
		`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`
	return pt.BuildWith(pt.Deck{Slides: make([]pt.Slide, n)}, map[string]string{"ppt/slideLayouts/slideLayout1.xml": layout})
}

// A layout's text box is drawn, and read, on every slide.
func TestReadPPTXLayout_ReadBudgetCountsTemplateTextPerSlide(t *testing.T) {
	withBudgets(t, 200_000, maxPPTXLayoutShapes)
	box := pt.At(pt.TextBox(5, pt.P(pt.R(`lang="en-US"`, strings.Repeat("x", 20_000)))), 0, 0, 914400, 914400)
	budgetCase(t, slidesWithLayout(2, box), slidesWithLayout(50, box), "units to read")
}

// sharedNotes is n slides that all name the first slide's notes page, whose
// body comes after 200 text-free shapes of 45 elements each.
func sharedNotes(n int) []byte {
	deck := pt.Deck{Slides: make([]pt.Slide, n)}
	for i := range deck.Slides {
		deck.Slides[i].Notes = pt.P(pt.R(`lang="en-US"`, "Note"))
	}
	parts := pt.Parts(deck)
	junk := strings.Repeat(`<p:sp><p:nvSpPr><p:cNvPr id="9" name=""/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`+strings.Repeat(`<p:x/>`, 40)+`</p:sp>`, 200)
	replace := map[string]string{"ppt/notesSlides/notesSlide1.xml": strings.Replace(parts["ppt/notesSlides/notesSlide1.xml"], `<p:grpSpPr/>`, `<p:grpSpPr/>`+junk, 1)}
	for i := 2; i <= n; i++ {
		name := fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", i)
		replace[name] = strings.Replace(parts[name], fmt.Sprintf("notesSlide%d.xml", i), "notesSlide1.xml", 1)
	}
	return pt.BuildWith(deck, replace)
}

// Slides that share one notes page read its shapes once each.
func TestReadPPTXLayout_ReadBudgetCountsSharedNotes(t *testing.T) {
	withBudgets(t, 100_000, maxPPTXLayoutShapes)
	budgetCase(t, sharedNotes(2), sharedNotes(50), "units to read")
}

// Every value the reader builds costs pptxItemCost, however few bytes of
// XML it comes from: 1,000 empty paragraphs are 6 KB of XML.
func TestReadPPTXLayout_ReadBudgetCountsEveryItem(t *testing.T) {
	oneSlide := func(shapes string) []byte { return pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: shapes}}}) }
	box := func(body string) []byte { return oneSlide(pt.At(pt.TextBox(2, body), 0, 0, 914400, 914400)) }
	table := func(rows string) []byte {
		return oneSlide(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="3" name=""/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>` +
			`<p:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></p:xfrm><a:graphic><a:graphicData><a:tbl>` + rows + `</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	}
	for _, c := range []struct {
		name string
		deck func(n int) []byte
	}{
		{"slides", func(n int) []byte { return pt.Build(pt.Deck{Slides: make([]pt.Slide, n)}) }},
		{"texts", func(n int) []byte { return oneSlide(strings.Repeat(pt.TextBox(2), n)) }},
		{"paragraphs", func(n int) []byte { return box(strings.Repeat(`<a:p/>`, n)) }},
		{"runs", func(n int) []byte { return box(`<a:p>` + strings.Repeat(`<a:r/>`, n) + `</a:p>`) }},
		{"table rows", func(n int) []byte { return table(strings.Repeat(`<a:tr/>`, n)) }},
		{"table cells", func(n int) []byte { return table(`<a:tr>` + strings.Repeat(`<a:tc/>`, n) + `</a:tr>`) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			withBudgets(t, 100_000, maxPPTXLayoutShapes)
			budgetCase(t, c.deck(2), c.deck(1000), "units to read")
		})
	}
}

// A slide's placeholders find the layout's they inherit from without
// walking the layout once per placeholder.
func TestReadPPTXLayout_PlaceholderLookupIsLinear(t *testing.T) {
	const n = 20_000
	var slide, layout strings.Builder
	for i := range n {
		slide.WriteString(strings.Replace(pt.Placeholder(i+2, "body"), `type="body"/>`, fmt.Sprintf(`type="body" idx="s%d"/>`, i), 1))
		layout.WriteString(strings.Replace(pt.Placeholder(i+2, "body"), `type="body"/>`, fmt.Sprintf(`type="body" idx="l%d"/>`, i), 1))
	}
	layoutPart := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<p:sldLayout xmlns:a="` + pt.NSA + `" xmlns:r="` + pt.NSR + `" xmlns:p="` + pt.NSP + `"><p:cSld><p:spTree>` +
		`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` + layout.String() +
		`</p:spTree></p:cSld></p:sldLayout>`
	deck := pt.BuildWith(pt.Deck{Slides: []pt.Slide{{Shapes: slide.String()}}}, map[string]string{"ppt/slideLayouts/slideLayout1.xml": layoutPart})
	done := make(chan error, 1)
	go func() {
		_, err := ReadPPTXLayout(context.Background(), deck)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReadPPTXLayout: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ReadPPTXLayout did not return: each placeholder walks the whole layout")
	}
}

// A cancelled request stops reading.
func TestReadPPTXLayout_StopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ReadPPTXLayout(ctx, pt.Build(pt.Deck{Slides: []pt.Slide{{}}}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// One wide style level, inherited by every paragraph of a text box, is
// looked up through its index: 200,000 paragraphs over a level with 100,000
// children and 12,000 attributes, whose colour carries 100,000 modifiers,
// read in a moment, where a scan per lookup takes minutes.
func TestReadPPTXLayout_WideStyleLookupsAreCheap(t *testing.T) {
	attrs := strings.Repeat(` x=""`, 12_000)
	deck := pt.Deck{Slides: []pt.Slide{{Shapes: pt.At(pt.TextBox(2, strings.Repeat(`<a:p/>`, 200_000)), 0, 0, 914400, 914400)}}}
	style := `<p:defaultTextStyle><a:lvl1pPr` + attrs + `>` + strings.Repeat(`<a:x/>`, 100_000) +
		`<a:defRPr` + attrs + `><a:solidFill><a:srgbClr val="1F6FEB">` + strings.Repeat(`<a:tint val="99000"/>`, 100_000) +
		`</a:srgbClr></a:solidFill></a:defRPr></a:lvl1pPr></p:defaultTextStyle></p:presentation>`
	pres := strings.Replace(pt.Parts(deck)["ppt/presentation.xml"], `</p:presentation>`, style, 1)
	got := readWithin(t, pt.BuildWith(deck, map[string]string{"ppt/presentation.xml": pres}), 10*time.Second)
	if n := len(got.Slides[0].Shapes[0].Text.Paragraphs); n != 200_000 {
		t.Fatalf("read %d paragraphs, want 200,000", n)
	}
}

// A deck that names one slide many times reads that slide's relationships
// and its master's colour map once: 50,000 slides over a slide with 150,000
// relationships and a master colour map of 5,000 attributes.
func TestReadPPTXLayout_RepeatedSlideLookupsAreCheap(t *testing.T) {
	deck := pt.Deck{Slides: []pt.Slide{{}}}
	parts := pt.Parts(deck)
	sldID := `<p:sldId id="256" r:id="rId10"/>`
	if !strings.Contains(parts["ppt/presentation.xml"], sldID) {
		t.Fatalf("the presentation part does not name slide 1 as %s", sldID)
	}
	var rels, attrs strings.Builder
	for i := range 150_000 {
		fmt.Fprintf(&rels, `<Relationship Id="j%d" Type="http://example.com/junk" Target="junk.xml"/>`, i)
	}
	for i := range 5000 {
		fmt.Fprintf(&attrs, ` j%d="lt1"`, i)
	}
	replace := map[string]string{
		"ppt/presentation.xml":              strings.Replace(parts["ppt/presentation.xml"], sldID, strings.Repeat(sldID, 50_000), 1),
		"ppt/slides/_rels/slide1.xml.rels":  strings.Replace(parts["ppt/slides/_rels/slide1.xml.rels"], `</Relationships>`, rels.String()+`</Relationships>`, 1),
		"ppt/slideMasters/slideMaster1.xml": strings.Replace(parts["ppt/slideMasters/slideMaster1.xml"], `<p:clrMap `, `<p:clrMap`+attrs.String()+` `, 1),
	}
	if got := len(readWithin(t, pt.BuildWith(deck, replace), 10*time.Second).Slides); got != 50_000 {
		t.Fatalf("read %d slides, want 50,000", got)
	}
}

// readWithin reads a deck that must fit every budget, in less than limit.
func readWithin(t *testing.T, content []byte, limit time.Duration) PPTXDeck {
	t.Helper()
	type result struct {
		deck PPTXDeck
		err  error
	}
	done := make(chan result, 1)
	go func() {
		deck, err := ReadPPTXLayout(context.Background(), content)
		done <- result{deck, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("ReadPPTXLayout: %v", r.err)
		}
		return r.deck
	case <-time.After(limit):
		t.Fatalf("ReadPPTXLayout took more than %s", limit)
	}
	return PPTXDeck{}
}

// cancelAfter is a request that ends after its first checks looks.
type cancelAfter struct {
	context.Context
	checks int
}

func (c *cancelAfter) Err() error {
	if c.checks--; c.checks < 0 {
		return context.Canceled
	}
	return nil
}

// A request that ends while one heavy slide is read stops that slide. Read
// in full, the slide is past the budget, so only a look inside the slide
// gives context.Canceled.
func TestReadPPTXLayout_StopsInsideASlide(t *testing.T) {
	withBudgets(t, 3*pptxCheckEvery, maxPPTXLayoutShapes)
	box := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, strings.Repeat("x", 2*pptxCheckEvery)))), 0, 0, 914400, 914400)
	deck := pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: box + box}}})
	if _, err := ReadPPTXLayout(&cancelAfter{context.Background(), 1}, deck); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled from inside the slide", err)
	}
}

// A SmartArt data part is searched for its drawing once, however many
// frames show it and under whatever ids: 20,000 frames, each naming the data
// part by its own relationship, whose drawing comes after 200,000 other
// extensions.
func TestReadPPTXLayout_DiagramDrawingFoundOnce(t *testing.T) {
	const frames = 20_000
	drawing := placed(pt.DrawingShape("1", pt.P(pt.R(`lang="en-US"`, "A"))))
	var shapes, rels strings.Builder
	for i := range frames {
		shapes.WriteString(strings.Replace(pt.SmartArtFrame(3), `r:dm="`+pt.SmartArtDataRelID+`"`, fmt.Sprintf(`r:dm="dm%d"`, i), 1))
		fmt.Fprintf(&rels, `<Relationship Id="dm%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/diagramData" Target="../diagrams/data1.xml"/>`, i)
	}
	deck := pt.Deck{Slides: []pt.Slide{{Shapes: shapes.String(), SmartArt: &pt.SmartArt{Points: pt.DocPoint("0"), Drawing: drawing}}}}
	parts := pt.Parts(deck)
	data := strings.Replace(parts["ppt/diagrams/data1.xml"], `<dgm:extLst>`, `<dgm:extLst>`+strings.Repeat(`<a:ext/>`, 200_000), 1)
	slideRels := strings.Replace(parts["ppt/slides/_rels/slide1.xml.rels"], `</Relationships>`, rels.String()+`</Relationships>`, 1)
	if data == parts["ppt/diagrams/data1.xml"] || !strings.Contains(shapes.String(), `r:dm="dm0"`) {
		t.Fatal("the deck is not built as the test means it")
	}
	got := readWithin(t, pt.BuildWith(deck, map[string]string{"ppt/diagrams/data1.xml": data, "ppt/slides/_rels/slide1.xml.rels": slideRels}), 10*time.Second)
	if n := len(got.Slides[0].Shapes); n != frames {
		t.Fatalf("drew %d shapes, want each frame's drawing: %d", n, frames)
	}
	for i, s := range got.Slides[0].Shapes {
		if s.Text == nil || len(s.Text.Paragraphs) != 1 || len(s.Text.Paragraphs[0].Runs) != 1 || s.Text.Paragraphs[0].Runs[0].Text != "A" {
			t.Fatalf("shape %d is not the drawing's shape (fill %q): its frame did not find the drawing", i, s.Fill.Color)
		}
	}
}

// A SmartArt drawing part that cannot be read is tried once: every frame
// that shows it is an empty box, and the deck still previews. 1,000 frames
// re-reading a 100 KB broken part would spend the unzip budget, and the
// next slide could not be read.
func TestReadPPTXLayout_BrokenDrawingReadOnce(t *testing.T) {
	const frames = 1000
	deck := pt.Deck{Slides: []pt.Slide{
		{Shapes: strings.Repeat(pt.SmartArtFrame(3), frames), SmartArt: &pt.SmartArt{Points: pt.DocPoint("0")}},
		// Larger than any budget the broken part's re-reads would leave.
		{Shapes: pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, strings.Repeat("y", 200<<10))))},
	}}
	broken := `<dsp:drawing xmlns:dsp="` + pt.NSDsp + `"><!--` + strings.Repeat("x", 100<<10) + `--><dsp:spTree>`
	got, err := ReadPPTXLayout(context.Background(), pt.BuildWith(deck, map[string]string{"ppt/diagrams/drawing1.xml": broken}))
	if err != nil {
		t.Fatalf("ReadPPTXLayout: %v, want the deck read with empty boxes", err)
	}
	for i, s := range got.Slides[0].Shapes {
		if s.Fill.Color != "#f3f4f6" || s.Text != nil {
			t.Fatalf("shape %d is not the empty box a frame without a drawing shows", i)
		}
	}
	if n := len(got.Slides[0].Shapes); n != frames {
		t.Fatalf("drew %d shapes, want %d empty boxes", n, frames)
	}
}

// A relationship naming a part or an id longer than any real one makes the
// deck malformed: each would be hashed again for every slide that uses it.
func TestReadPPTXLayout_RefusesOverlongPartNames(t *testing.T) {
	parts := pt.Parts(pt.Deck{Slides: []pt.Slide{{}}})
	long := strings.Repeat("x", maxPPTXPartName+1)
	rels := parts["ppt/slides/_rels/slide1.xml.rels"]
	for name, replace := range map[string]string{
		"target": strings.Replace(rels, `</Relationships>`, `<Relationship Id="rId99" Type="http://example.com/junk" Target="`+long+`.xml"/></Relationships>`, 1),
		"id":     strings.Replace(rels, `</Relationships>`, `<Relationship Id="`+long+`" Type="http://example.com/junk" Target="junk.xml"/></Relationships>`, 1),
	} {
		_, err := ReadPPTXLayout(context.Background(), pt.BuildWith(pt.Deck{Slides: []pt.Slide{{}}}, map[string]string{"ppt/slides/_rels/slide1.xml.rels": replace}))
		if !errors.Is(err, ErrPPTXMalformed) {
			t.Errorf("overlong %s: err = %v, want ErrPPTXMalformed", name, err)
		}
	}
	external := strings.Replace(rels, `</Relationships>`, `<Relationship Id="rId99" Type="http://example.com/link" Target="https://example.com/`+long+`" TargetMode="External"/></Relationships>`, 1)
	if _, err := ReadPPTXLayout(context.Background(), pt.BuildWith(pt.Deck{Slides: []pt.Slide{{}}}, map[string]string{"ppt/slides/_rels/slide1.xml.rels": external})); err != nil {
		t.Errorf("a long external link: %v, want it read", err)
	}
}
