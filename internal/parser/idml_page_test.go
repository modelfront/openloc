package parser

import (
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
)

// A frame entirely beside the page, on the pasteboard, does not print, so
// its text is not translated: designers park drafts and notes there. A frame
// that reaches onto the page, even by its bleed, is translated.
func TestIDML_PasteboardTextIsNotTranslated(t *testing.T) {
	w, h := it.PageWidth, it.PageHeight
	story := func(self, text string) it.Story {
		return it.Story{Self: self, Body: it.PSR(normal, it.CSR("", it.Content(text)))}
	}
	doc := it.Doc{
		Spreads: []string{
			it.FrameAt("f1", "u1", it.DefaultLayer, 50, 50, 300, 100) +
				it.FrameAt("f2", "u2", it.DefaultLayer, w+100, 50, w+400, 100) +
				it.FrameAt("f3", "u3", it.DefaultLayer, -200, h-20, 50, h+40) +
				it.FrameAt("f4", "u4", it.DefaultLayer, 50, h+100, 300, h+200) +
				it.Group("g1", -1000, 0, it.FrameAt("f5", "u5", it.DefaultLayer, 50, 50, 300, 100)) +
				it.Group("g2", 1000, 0, it.FrameAt("f6", "u6", it.DefaultLayer, -900, 300, -700, 350)) +
				// Text on a path: the shape carries the geometry.
				`<Polygon Self="p1" ItemLayer="ub" ItemTransform="1 0 0 1 -600 0">` +
				strings.TrimSuffix(strings.TrimPrefix(it.FrameAt("x", "x", "x", 0, 0, 200, 50), `<TextFrame Self="x" ParentStory="x" ItemLayer="x" PreviousTextFrame="n" NextTextFrame="n" ItemTransform="1 0 0 1 0 0">`), `</TextFrame>`) +
				`<TextPath Self="tp1" ParentStory="u9"/></Polygon>`,
		},
		MasterSpreads: []string{
			it.FrameAt("m1", "u7", it.DefaultLayer, 50, h-60, 300, h-20) +
				it.FrameAt("m2", "u8", it.DefaultLayer, -500, 0, -100, 100),
		},
		Stories: []it.Story{
			story("u1", "On the page."),
			story("u2", "Draft to the right."),
			story("u3", "Bleeds onto the page."),
			story("u4", "Note below the page."),
			story("u5", "Group moved off the page."),
			story("u6", "Group moved onto the page."),
			story("u7", "Master footer."),
			story("u8", "Master note."),
			story("u9", "Text on a path off the page."),
		},
	}
	got := strings.Join(texts(parseIDML(t, it.Build(doc))), "|")
	want := "On the page.|Group moved onto the page.|Bleeds onto the page.|Master footer."
	if got != want {
		t.Fatalf("texts = %q\nwant    %q", got, want)
	}
}

// A story threaded from the pasteboard onto the page is translated.
func TestIDML_StoryThreadedOntoThePageIsTranslated(t *testing.T) {
	doc := it.Doc{
		Spreads: []string{
			it.FrameAt("f1", "u1", it.DefaultLayer, -400, 50, -100, 100) +
				it.FrameAt("f2", "u1", it.DefaultLayer, 50, 50, 300, 100),
		},
		Stories: []it.Story{{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Threaded text.")))}},
	}
	if got := strings.Join(texts(parseIDML(t, it.Build(doc))), "|"); got != "Threaded text." {
		t.Fatalf("texts = %q", got)
	}
}

func TestIDML_ChipNamesForPositionAndFontWeights(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Revenue grew by twelve percent")),
		it.CSR(`Position="Superscript"`, it.Content("1")),
		it.CSR("", it.Content(" in water, H")),
		it.CSR(`Position="Subscript"`, it.Content("2")),
		it.CSR("", it.Content("O is ")),
		it.CSR(`FontStyle="Extrabold"`, it.Content("vital")),
		it.CSR("", it.Content(" and ")),
		it.CSR(`FontStyle="Semibold Italic"`, it.Content("rare")),
		it.CSR("", it.Content(" and ")),
		it.CSR(`FontStyle="Light Italic"`, it.Content("light")),
		it.CSR("", it.Content(" today.")),
	)
	segs := parseIDML(t, it.Build(oneStory(body)))
	want := `Revenue grew by twelve percent<g id="1" ctype="x-html-sup">1</g> in water, H<g id="2" ctype="x-html-sub">2</g>O is <g id="3" ctype="bold">vital</g> and <g id="4" ctype="x-html-span">rare</g> and <g id="5" ctype="italic">light</g> today.`
	if len(segs) != 1 || segs[0].RichText != want {
		t.Fatalf("rich =\n %s\nwant\n %s", segs[0].RichText, want)
	}
}

// Facing pages sit around the spread's origin, each moved by its own
// transform, and a group's scale applies before its move.
func TestIDML_FacingPagesAndScaledGroups(t *testing.T) {
	w, h := it.PageWidth, it.PageHeight
	story := func(self, text string) it.Story {
		return it.Story{Self: self, Body: it.PSR(normal, it.CSR("", it.Content(text)))}
	}
	doc := it.Doc{
		FacingPages: true,
		Spreads: []string{
			it.FrameAt("f1", "u1", it.DefaultLayer, -w+50, -h/2+50, -w+300, -h/2+100) +
				it.FrameAt("f2", "u2", it.DefaultLayer, 50, -h/2+50, 300, -h/2+100) +
				it.FrameAt("f3", "u3", it.DefaultLayer, w+50, 0, w+300, 50) +
				it.FrameAt("f4", "u4", it.DefaultLayer, 50, h/2+50, 300, h/2+100) +
				// Scaled by 0.5, then moved past the right page: off it. Moved
				// first and scaled after, it would land on the page.
				it.GroupT("g1", "0.5 0 0 0.5 650 0", it.FrameAt("f5", "u5", it.DefaultLayer, 0, 0, 100, 50)),
		},
		Stories: []it.Story{
			story("u1", "Left page."),
			story("u2", "Right page."),
			story("u3", "Beside the right page."),
			story("u4", "Below both pages."),
			story("u5", "Scaled group off the page."),
		},
	}
	got := strings.Join(texts(parseIDML(t, it.Build(doc))), "|")
	if got != "Left page.|Right page." {
		t.Fatalf("texts = %q", got)
	}
}
