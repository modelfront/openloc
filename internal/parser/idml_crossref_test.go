package parser

import (
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
	pt "openloc/internal/parser/pptxtest"
)

// A cross-reference holds the text InDesign generated from its destination.
// That text reaches the translator and is written back inside the
// cross-reference, which keeps its Self.
func TestIDML_CrossReferenceTextIsTranslated(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Subject to change.  ")),
		it.CrossRef("xr1",
			it.CSR("", it.Content("See the product details at")),
			it.CSR(`FontStyle="Bold"`, it.Content(" example.com ")),
			it.CSR("", it.Content("online.")),
		),
	)
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	if got := strings.Join(texts(segs), "|"); got != "Subject to change.|See the product details at example.com online." {
		t.Fatalf("texts = %q", got)
	}
	tr := map[string]string{}
	for _, s := range segs {
		tr[s.Key] = strings.NewReplacer(
			"Subject to change.", "Änderungen vorbehalten.",
			"See the product details at", "Die Produktdetails stehen unter",
			"online.", "online bereit.",
		).Replace(s.RichText)
	}
	out := reconstructIDML(t, src, tr)
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if n := strings.Count(story, `<CrossReferenceSource Self="xr1"`); n != 1 {
		t.Fatalf("cross-reference written %d times:\n%s", n, story)
	}
	start := strings.Index(story, `<CrossReferenceSource Self="xr1"`)
	end := strings.Index(story[start:], "</CrossReferenceSource>")
	if end < 0 {
		t.Fatalf("cross-reference not closed:\n%s", story)
	}
	xref := story[start : start+end]
	for _, want := range []string{"Die Produktdetails stehen unter", " example.com ", "online bereit."} {
		if !strings.Contains(xref, want) {
			t.Errorf("%q not inside the cross-reference:\n%s", want, xref)
		}
	}
	if strings.Contains(story, "See the product details") {
		t.Errorf("source text left in the export:\n%s", story)
	}
}

func TestIDML_CrossReferenceInsideTextIsALinkChip(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Read the safety notes in ")),
		it.CrossRef("xr1", it.CSR("", it.Content("chapter 2"))),
		it.CSR("", it.Content(" before you start.")),
	)
	segs := parseIDML(t, it.Build(oneStory(body)))
	want := `Read the safety notes in <g id="1" ctype="x-html-a">chapter 2</g> before you start.`
	if segs[0].RichText != want {
		t.Fatalf("rich = %s", segs[0].RichText)
	}
}

// The preview draws a cross-reference's text where it sits in the story.
func TestIDMLLayout_CrossReferenceText(t *testing.T) {
	doc := it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR(normal,
			it.CSR("", it.Content("Read ")),
			it.CrossRef("xr1", it.CSR("", it.Content("chapter 2"))),
			it.CSR("", it.Content(" first.")),
		)}},
	}
	l := readLayout(t, doc)
	if got := layoutText(l.Spreads[0].Items[0].Text.Paragraphs); got != "Read chapter 2 first.|" {
		t.Errorf("frame text = %q", got)
	}
}

// A cross-reference longer than the text around it still gets its own link
// chips: the base text is the text outside it.
func TestIDML_LongCrossReferenceKeepsItsLinkChip(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Subject to change. ")),
		it.CrossRef("xr1",
			it.CSR("", it.Content("See the product details, which are online at")),
			it.CSR(`FontStyle="Bold"`, it.Content(" example.com ")),
			it.CSR("", it.Content("for every model.")),
		),
	)
	segs := parseIDML(t, it.Build(oneStory(body)))
	var all []string
	for _, s := range segs {
		all = append(all, s.RichText)
	}
	rich := strings.Join(all, "|")
	if strings.Contains(rich, `>Subject to change.`) {
		t.Errorf("the text outside the cross-reference is a chip: %s", rich)
	}
	// Each style inside the cross-reference is its own link chip, as in a
	// hyperlink.
	want := `|<g id="1" ctype="x-html-a">See the product details, which are online at</g>` +
		`<g id="2" ctype="x-html-a"> example.com </g><g id="3" ctype="x-html-a">for every model.</g>`
	if !strings.HasSuffix(rich, want) {
		t.Errorf("rich = %s", rich)
	}
}

// A paragraph that is only a cross-reference still has base text: its own.
func TestIDML_ParagraphThatIsOnlyACrossReference(t *testing.T) {
	src := it.Build(oneStory(it.PSR(normal, it.CrossRef("xr1", it.CSR("", it.Content("Chapter 2 explains it."))))))
	segs := parseIDML(t, src)
	if len(segs) != 1 || segs[0].Text != "Chapter 2 explains it." || segs[0].RichText != "" {
		t.Fatalf("segments = %q, rich %q", texts(segs), segs[0].RichText)
	}
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "Kapitel 2 erklärt es."})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	start := strings.Index(story, `<CrossReferenceSource Self="xr1"`)
	end := strings.Index(story, "</CrossReferenceSource>")
	if start < 0 || end < start || !strings.Contains(story[start:end], "Kapitel 2 erklärt es.") {
		t.Fatalf("translation not inside the cross-reference:\n%s", story)
	}
}

// A forced line break inside a cross-reference stays inside it, and so does
// the text after it.
func TestIDML_LineBreakInsideCrossReferenceStaysInside(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Subject to change. ")),
		it.CrossRef("xr1",
			it.CSR("", it.Content("See the product details,\u2028which are online at")),
			it.CSR(`FontStyle="Bold"`, it.Content(" example.com ")),
			it.CSR("", it.Content("for every model.")),
		),
	)
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	tr := map[string]string{}
	for _, s := range segs {
		tr[s.Key] = strings.NewReplacer(
			"Subject to change.", "Änderungen vorbehalten.",
			"See the product details,", "Die Produktdetails,",
			"which are online at", "die online stehen unter",
			"for every model.", "für jedes Modell.",
		).Replace(s.RichText)
	}
	story := pt.ReadParts(t, reconstructIDML(t, src, tr))[it.StoryPart("u1")]
	start := strings.Index(story, `<CrossReferenceSource Self="xr1"`)
	end := strings.Index(story, "</CrossReferenceSource>")
	if start < 0 || end < start {
		t.Fatalf("cross-reference missing:\n%s", story)
	}
	xref := story[start:end]
	for _, want := range []string{"Die Produktdetails,", "\u2028", "die online stehen unter", " example.com ", "für jedes Modell."} {
		if !strings.Contains(xref, want) {
			t.Errorf("%q not inside the cross-reference:\n%s", want, story)
		}
	}
}

// A forced line break inside a hyperlink stays inside it too.
func TestIDML_LineBreakInsideHyperlinkStaysInside(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Read the notes in "),
		it.Link("ht1", it.Content("the guide,\u2028chapter 2")),
		it.Content(" before you start."),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	tr := map[string]string{}
	for _, s := range segs {
		tr[s.Key] = strings.NewReplacer(
			"Read the notes in", "Lesen Sie die Hinweise in",
			"the guide,", "der Anleitung,",
			"chapter 2", "Kapitel 2",
			"before you start.", "vor dem Start.",
		).Replace(s.RichText)
	}
	story := pt.ReadParts(t, reconstructIDML(t, src, tr))[it.StoryPart("u1")]
	start := strings.Index(story, `<HyperlinkTextSource Self="ht1"`)
	end := strings.Index(story, "</HyperlinkTextSource>")
	if start < 0 || end < start {
		t.Fatalf("link missing:\n%s", story)
	}
	link := story[start:end]
	for _, want := range []string{"der Anleitung,", "\u2028", "Kapitel 2"} {
		if !strings.Contains(link, want) {
			t.Errorf("%q not inside the link:\n%s", want, story)
		}
	}
}

// A break the translation moves in front of the link goes where the text
// around it is, so the link keeps its text.
func TestIDML_LineBreakMovedBeforeALinkLeavesItsText(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Read the notes in "),
		it.Link("ht1", it.Content("the guide,\u2028chapter 2")),
		it.Content(" before you start."),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	tr := `Lesen<x id="2" ctype="lb"/>Sie <g id="1" ctype="x-html-a">die Anleitung,</g> <g id="3" ctype="x-html-a">Kapitel 2</g>.`
	story := pt.ReadParts(t, reconstructIDML(t, src, map[string]string{segs[0].Key: tr}))[it.StoryPart("u1")]
	start := strings.Index(story, `<HyperlinkTextSource Self="ht1"`)
	end := strings.Index(story, "</HyperlinkTextSource>")
	if start < 0 || end < start || !strings.Contains(story[start:end], "die Anleitung,") {
		t.Fatalf("link text not inside the link:\n%s", story)
	}
	if strings.Contains(story[start:end], "\u2028") || !strings.Contains(story, "Lesen\u2028Sie") {
		t.Errorf("the break is not where the translation put it:\n%s", story)
	}
}
