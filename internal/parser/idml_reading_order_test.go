package parser

import (
	"maps"
	"slices"
	"strconv"
	"testing"

	it "openloc/internal/parser/idmltest"
)

func readingOrderDoc(spread string, texts map[string]string) it.Doc {
	d := it.Doc{Spreads: []string{spread}}
	for _, self := range slices.Sorted(maps.Keys(texts)) {
		d.Stories = append(d.Stories, it.Story{Self: self, Body: it.PSR(normal, it.CSR("", it.Content(texts[self])))})
	}
	return d
}

// Text reads in the order it sits on the page, whatever order the file
// stores the frames in: top to bottom, left to right along a row, and the
// frames inside a box together, before the next box.
func TestIDML_TextReadsInPageOrder(t *testing.T) {
	l := it.DefaultLayer
	// Two boxes side by side, each with a heading above its body; a title
	// above them and a footer below. Stored in a mixed-up order.
	spread := it.FrameAt("f-foot", "foot", l, 20, 700, 300, 720) +
		it.FrameAt("f-body2", "body2", l, 320, 260, 580, 600) +
		it.Shape("Rectangle", "box2", `StrokeColor="Color/Black"`, 310, 200, 590, 620) +
		it.FrameAt("f-head1", "head1", l, 30, 210, 290, 250) +
		it.FrameAt("f-head2", "head2", l, 320, 210, 580, 250) +
		it.Shape("Rectangle", "box1", `StrokeColor="Color/Black"`, 20, 200, 300, 620) +
		it.FrameAt("f-body1", "body1", l, 30, 260, 290, 600) +
		it.FrameAt("f-title", "title", l, 20, 40, 590, 120)
	doc := readingOrderDoc(spread, map[string]string{
		"foot": "Footer", "body1": "Body one", "body2": "Body two",
		"head1": "Heading one", "head2": "Heading two", "title": "Title",
	})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Title", "Heading one", "Body one", "Heading two", "Body two", "Footer"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// Frames side by side read left to right even when their tops differ a
// little; a frame far below reads after the whole row.
func TestIDML_RowsReadLeftToRight(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-low", "low", l, 20, 600, 300, 650) +
		it.FrameAt("f-right", "right", l, 320, 106, 580, 300) +
		it.FrameAt("f-left", "left", l, 20, 100, 300, 300)
	doc := readingOrderDoc(spread, map[string]string{"low": "Low", "right": "Right", "left": "Left"})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Left", "Right", "Low"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// A frame right above another of about its width reads with it, before the
// next such pair along the row: three figures, each above its label (one on a
// badge shape), read figure, label, figure, label. A heading as wide as the
// columns under it still reads first.
func TestIDML_StackedFramesReadTogether(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-head", "head", l, 20, 40, 590, 80) +
		it.FrameAt("f-n1", "n1", l, 40, 120, 140, 150) +
		it.Shape("Polygon", "badge2", `FillColor="Color/Black"`, 215, 100, 365, 175) +
		it.FrameAt("f-n2", "n2", l, 250, 120, 330, 150) +
		it.FrameAt("f-n3", "n3", l, 440, 120, 520, 150) +
		it.FrameAt("f-l1", "l1", l, 20, 195, 165, 230) +
		it.FrameAt("f-l2", "l2", l, 215, 195, 365, 250) +
		it.FrameAt("f-l3", "l3", l, 410, 195, 555, 250) +
		it.FrameAt("f-foot", "foot", l, 20, 300, 590, 340)
	doc := readingOrderDoc(spread, map[string]string{
		"head": "Heading", "n1": "$2.5T", "n2": "12%", "n3": "56%",
		"l1": "Label one", "l2": "Label two", "l3": "Label three", "foot": "Footer",
	})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Heading", "$2.5T", "Label one", "12%", "Label two", "56%", "Label three", "Footer"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// In a row of three labels, the middle one lining up with the section
// heading below does not pull the section ahead of the other two labels.
func TestIDML_OneItemOfARowIsNotAPair(t *testing.T) {
	l := it.DefaultLayer
	// Stored in another order than they read.
	spread := it.FrameAt("f-body", "body", l, 40, 230, 560, 400) +
		it.FrameAt("f-c", "c", l, 470, 100, 570, 130) +
		it.FrameAt("f-head", "head", l, 200, 180, 400, 220) +
		it.FrameAt("f-a", "a", l, 30, 100, 130, 130) +
		it.FrameAt("f-b", "b", l, 250, 100, 350, 130)
	doc := readingOrderDoc(spread, map[string]string{
		"a": "Trusted data", "b": "Trusted controls", "c": "More trusted AI",
		"head": "Section four", "body": "Section text",
	})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Trusted data", "Trusted controls", "More trusted AI", "Section four", "Section text"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// A picture beside a frame makes a row: the frame does not pair with the
// box under it, and the text under the picture reads before that box.
func TestIDML_PictureInARowStopsAPair(t *testing.T) {
	l := it.DefaultLayer
	// Stored in another order than they read.
	spread := it.FrameAt("f-callout", "callout", l, 310, 430, 580, 500) +
		it.FrameAt("f-left", "left", l, 20, 420, 290, 700) +
		it.Shape("Rectangle", "pic", `FillColor="Color/Black"`, 20, 100, 290, 400) +
		it.FrameAt("f-top", "top", l, 310, 100, 580, 400)
	doc := readingOrderDoc(spread, map[string]string{
		"top": "Text beside the picture", "left": "Text under the picture", "callout": "80%",
	})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Text beside the picture", "Text under the picture", "80%"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// A band that bleeds past the page edges reads where it sits on its page,
// not after all of the page's text.
func TestIDML_BleedingBandReadsInPlace(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-band", "band", l, -9, 300, it.PageWidth+9, 360) +
		it.FrameAt("f-body", "body", l, 40, 400, 570, 700) +
		it.FrameAt("f-head", "head", l, 40, 40, 570, 100)
	doc := readingOrderDoc(spread, map[string]string{"band": "Band", "body": "Body", "head": "Heading"})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Heading", "Band", "Body"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// A headline across the fold of facing pages reads before the text under it
// on both pages.
func TestIDML_HeadlineAcrossTheFoldReadsFirst(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-right", "right", l, 40, -250, 580, 300) +
		it.FrameAt("f-left", "left", l, -580, -250, -40, 300) +
		it.FrameAt("f-head", "head", l, -300, -350, 300, -300)
	doc := readingOrderDoc(spread, map[string]string{"right": "Right page", "left": "Left page", "head": "Headline"})
	doc.FacingPages = true
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Headline", "Left page", "Right page"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// Beside a tall frame, a heading set a little to the right of its text
// still reads before it.
func TestIDML_HeadingBesideATallFrameReadsFirst(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-text", "text", l, 310, 160, 580, 700) +
		it.FrameAt("f-head", "head", l, 330, 100, 580, 140) +
		it.FrameAt("f-tall", "tall", l, 20, 100, 290, 700)
	doc := readingOrderDoc(spread, map[string]string{"text": "Right text", "head": "Right heading", "tall": "Left column"})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Left column", "Right heading", "Right text"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// A spread with a frame whose place cannot be read keeps the file's order.
func TestIDML_UnreadableFrameKeepsFileOrder(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-low", "low", l, 40, 600, 570, 700) +
		it.TextFrame("f-nowhere", "nowhere", l, "") +
		it.FrameAt("f-top", "top", l, 40, 40, 570, 100)
	doc := readingOrderDoc(spread, map[string]string{"low": "Low", "nowhere": "No place", "top": "Top"})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Low", "No place", "Top"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

// Past the item limit a spread keeps the file's order.
func TestIDMLReadingOrder_PastTheLimitKeepsFileOrder(t *testing.T) {
	var frames []*idmlReadingItem
	var want []string
	for i := range maxIDMLReadingItems + 1 {
		// Each frame sits above the one before it.
		y := float64(maxIDMLReadingItems - i)
		story := strconv.Itoa(i)
		frames = append(frames, &idmlReadingItem{box: idmlRect{0, y, 10, y + 0.5}, story: story, order: i})
		want = append(want, story)
	}
	if got := idmlReadingOrder(frames, nil); !slices.Equal(got, want) {
		t.Errorf("order changed past the limit: starts %q", got[:3])
	}
}

// A background shape bigger than the page sits on the page; the text on
// both is read.
func TestIDML_BackgroundBiggerThanThePageKeepsItsText(t *testing.T) {
	l := it.DefaultLayer
	spread := it.Shape("Rectangle", "bg", `FillColor="Color/Black"`, -9, -9, it.PageWidth+9, it.PageHeight+9) +
		it.FrameAt("f-body", "body", l, 40, 400, 570, 700) +
		it.FrameAt("f-head", "head", l, 40, 40, 570, 100)
	doc := readingOrderDoc(spread, map[string]string{"body": "Body", "head": "Heading"})
	segs := parseIDML(t, it.Build(doc))
	if got, want := texts(segs), []string{"Heading", "Body"}; !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
	for _, s := range segs {
		if s.Context != "spread:1" {
			t.Errorf("%q has context %q, want spread:1", s.Text, s.Context)
		}
	}
}

// The same with the tall frame on the right: the heading on the left still
// reads with its text, before the tall frame.
func TestIDML_HeadingBesideATallFrameOnTheRightReadsFirst(t *testing.T) {
	l := it.DefaultLayer
	spread := it.FrameAt("f-tall", "tall", l, 310, 100, 580, 700) +
		it.FrameAt("f-text", "text", l, 40, 160, 290, 700) +
		it.FrameAt("f-head", "head", l, 20, 100, 290, 140)
	doc := readingOrderDoc(spread, map[string]string{"tall": "Right column", "text": "Left text", "head": "Left heading"})
	got := texts(parseIDML(t, it.Build(doc)))
	want := []string{"Left heading", "Left text", "Right column"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}
