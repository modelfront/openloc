package preview

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"openloc/internal/parser"
	pt "openloc/internal/parser/pptxtest"
)

const inch = 914400

func renderDeck(t *testing.T, d pt.Deck) string {
	t.Helper()
	doc, err := RenderPPTX(context.Background(), pt.Build(d))
	if err != nil {
		t.Fatalf("RenderPPTX: %v", err)
	}
	if doc.Kind != KindHTML {
		t.Fatalf("kind = %q, want html", doc.Kind)
	}
	return doc.HTML
}

func TestRenderPPTX_PlacesShapesAsTheDeckHasThem(t *testing.T) {
	box := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US" sz="3200" b="1"`, "Quarterly results"))),
		inch, 2*inch, 6*inch, inch, pt.SolidFill("1F6FEB"))
	out := renderDeck(t, pt.Deck{Slides: []pt.Slide{{Shapes: box, Notes: pt.P(pt.R(`lang="en-US"`, "Thank everyone."))}}})

	// A 13.333-inch slide: 1 inch is 7.5% of its width, 32 pt is 2.5 inches/9 ≈ 3.333%.
	for _, want := range []string{
		`left:7.500cqw;top:15.000cqw;width:45.000cqw;height:7.500cqw;background:#1f6feb`,
		`font-size:3.333cqw;font-weight:bold`,
		`>Quarterly results</span>`,
		`<div class="notes"><p>Thank everyone.</p></div>`,
		`aspect-ratio:12192000/6858000`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered deck lacks %q", want)
		}
	}
}

func TestRenderPPTX_KeepsSegmentMarksInEveryText(t *testing.T) {
	title := Wrap(7, "Title text")
	cell := Wrap(8, "Cell text")
	loose := Wrap(9, "Shape with no place")
	shapes := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, title))), 0, 0, inch, inch) +
		pt.Table(3, []string{pt.P(pt.R(`lang="en-US"`, cell))}) +
		pt.TextBox(4, pt.P(pt.R(`lang="en-US"`, loose)))
	out := renderDeck(t, pt.Deck{Slides: []pt.Slide{{Shapes: shapes}}})
	for _, want := range []string{title, cell, loose} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered deck lost the marked text %q", StripMarks(want))
		}
	}
}

func TestRenderPPTX_LabelsHiddenSlidesAndEscapesText(t *testing.T) {
	box := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, `<script>alert(1)</script>`))), 0, 0, inch, inch)
	out := renderDeck(t, pt.Deck{Slides: []pt.Slide{{Shapes: box}, {Hidden: true, Shapes: box}}})
	if strings.Contains(out, "<script>") {
		t.Fatal("slide text reached the page unescaped")
	}
	if !strings.Contains(out, "Slide 1</p>") || !strings.Contains(out, "Slide 2 (hidden)</p>") {
		t.Error("slides are not captioned in order with the hidden one marked")
	}
}

func TestRenderPPTX_EmbedsPictures(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	out := renderDeck(t, pt.Deck{Slides: []pt.Slide{{Shapes: pt.Picture(2, "Logo"), Image: png}}})
	if !strings.Contains(out, ".img0{background-image:url(data:image/png;base64,iVBORw0KGgpmYWtl)}") {
		t.Error("the picture is not embedded as a data URL")
	}
}

func TestRenderPPTX_RefusesWhatIsNotADeck(t *testing.T) {
	if _, err := RenderPPTX(context.Background(), []byte("not a zip")); err == nil {
		t.Fatal("want an error for bytes that are not a deck")
	}
}

func TestRenderPPTX_WritesARepeatedPictureOnce(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	out := renderDeck(t, pt.Deck{Slides: []pt.Slide{{Shapes: pt.Picture(2, "Logo") + pt.Picture(3, "Logo again"), Image: png}}})
	if n := strings.Count(out, "iVBORw0KGgpmYWtl"); n != 1 {
		t.Errorf("the picture's data is in the page %d times, want once", n)
	}
	if n := strings.Count(out, `class="sh img0"`); n != 2 {
		t.Errorf("%d shapes show the picture, want 2", n)
	}
}

func TestRenderPPTX_TooLargeDeckSaysSo(t *testing.T) {
	huge := pt.At(pt.TextBox(2, strings.Repeat("<a:p/>", 1_100_000)), 0, 0, inch, inch)
	doc, err := RenderPPTX(context.Background(), pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: huge}}}))
	if err != nil {
		t.Fatalf("RenderPPTX: %v", err)
	}
	if doc.Kind != KindUnavailable || doc.Reason != TooLargeReason {
		t.Errorf("got kind %q reason %q, want the too-large message", doc.Kind, doc.Reason)
	}
}

// A deck whose page would pass the page cap shows the too-large message.
func TestRenderPPTX_PageCapSaysTooLarge(t *testing.T) {
	deck := pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, "Hello"))), 0, 0, inch, inch)}}})
	if doc, err := RenderPPTX(context.Background(), deck); err != nil || doc.Kind != KindHTML {
		t.Fatalf("under the cap: kind %q, err %v, want html", doc.Kind, err)
	}
	old := maxLayoutPageBytes
	maxLayoutPageBytes = 100
	defer func() { maxLayoutPageBytes = old }()
	doc, err := RenderPPTX(context.Background(), deck)
	if err != nil {
		t.Fatalf("RenderPPTX: %v", err)
	}
	if doc.Kind != KindUnavailable || doc.Reason != TooLargeReason {
		t.Errorf("got kind %q reason %q, want the too-large message", doc.Kind, doc.Reason)
	}
}

// The page cap holds inside one slide: the writer stops as soon as the page
// would pass it, not after the whole slide, and counts text as escaped.
func TestRenderPPTX_PageCapHoldsInsideASlide(t *testing.T) {
	old := maxLayoutPageBytes
	maxLayoutPageBytes = 100 << 10
	defer func() { maxLayoutPageBytes = old }()
	// 22 KB of quotes is 110 KB once escaped: past the cap at the real
	// growth, within it at 4×.
	quotes := strings.Repeat(`"`, 22<<10)
	textSlide := func(paras ...parser.PPTXParagraph) parser.PPTXSlide {
		return parser.PPTXSlide{Shapes: []parser.PPTXShape{{W: inch, H: inch, Text: &parser.PPTXText{Paragraphs: paras}}}}
	}
	for name, slide := range map[string]parser.PPTXSlide{
		"many runs":       textSlide(parser.PPTXParagraph{Runs: slices.Repeat([]parser.PPTXRun{{Text: "x", Font: strings.Repeat("F", 1000), Size: 18}}, 10_000)}),
		"one escaped run": textSlide(parser.PPTXParagraph{Runs: []parser.PPTXRun{{Text: quotes, Size: 18}}}),
		"escaped bullet":  textSlide(parser.PPTXParagraph{Bullet: quotes}),
		"escaped notes":   {Notes: []parser.PPTXParagraph{{Runs: []parser.PPTXRun{{Text: quotes}}}}},
		"table columns":   {Shapes: []parser.PPTXShape{{W: inch, H: inch, Table: &parser.PPTXTable{Cols: make([]int64, 50_000)}}}},
	} {
		d := deckWriter{width: inch}
		d.slide(1, slide, parser.PPTXDeck{Width: inch, Height: inch})
		if !d.full {
			t.Errorf("%s: the page is not marked full", name)
		}
		// One element's markup may pass the cap; text never does.
		if d.b.Len() > maxLayoutPageBytes+1<<10 {
			t.Errorf("%s: the writer wrote %d bytes, past the %d-byte cap", name, d.b.Len(), maxLayoutPageBytes)
		}
	}
}

// A deck that takes longer than maxLayoutReadTime to read shows the
// too-large message; a request that ends is an error, not that message.
func TestRenderPPTX_ReadTimeLimit(t *testing.T) {
	deck := pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US"`, "Hello"))), 0, 0, inch, inch)}}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RenderPPTX(ctx, deck); !errors.Is(err, context.Canceled) {
		t.Errorf("ended request: err = %v, want context.Canceled", err)
	}
	old := maxLayoutReadTime
	maxLayoutReadTime = 0 // any read takes longer
	defer func() { maxLayoutReadTime = old }()
	doc, err := RenderPPTX(context.Background(), deck)
	if err != nil {
		t.Fatalf("RenderPPTX: %v", err)
	}
	if doc.Kind != KindUnavailable || doc.Reason != TooLargeReason {
		t.Errorf("got kind %q reason %q, want the too-large message", doc.Kind, doc.Reason)
	}
}
