package parser

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
	pt "openloc/internal/parser/pptxtest"
)

func reconstructIDML(t *testing.T, content []byte, translations map[string]string) []byte {
	t.Helper()
	out, err := IDML{}.Reconstruct(content, translations)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	return out
}

func TestIDML_RoundTripKeepsUntouchedPartsAndFormatting(t *testing.T) {
	doc := it.Doc{
		Spreads: []string{it.TextFrame("tf1", "u1", "ub", "") + it.TextFrame("tf2", "u2", "ub", "")},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal,
				it.CSR("", it.Content("Press ")),
				it.CSR(`FontStyle="Bold"`, it.Content("Start")),
				it.CSR("", it.Content(" now."), it.Br(), it.Content("Keep me.")),
			)},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("Other story")))},
		},
	}
	src := it.Build(doc)
	segs := parseIDML(t, src)
	trans := map[string]string{segs[0].Key: `Drücken Sie jetzt <g id="1" ctype="bold">Start</g>.`}
	out := reconstructIDML(t, src, trans)

	// The mimetype stays the first entry, stored, as InDesign requires.
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatalf("first entry = %s (method %d)", zr.File[0].Name, zr.File[0].Method)
	}
	before, after := pt.ReadParts(t, src), pt.ReadParts(t, out)
	for name, body := range before {
		if name == it.StoryPart("u1") {
			continue
		}
		if after[name] != body {
			t.Errorf("untouched part %s changed", name)
		}
	}

	story := after[it.StoryPart("u1")]
	if !strings.Contains(story, `<CharacterStyleRange AppliedCharacterStyle="CharacterStyle/$ID/[No character style]" FontStyle="Bold"><Content>Start</Content></CharacterStyleRange>`) {
		t.Errorf("bold chip lost its style:\n%s", story)
	}
	if !strings.Contains(story, "<Content>Keep me.</Content>") {
		t.Errorf("untranslated paragraph lost:\n%s", story)
	}
	again := parseIDML(t, out)
	got := strings.Join(texts(again), "|")
	if got != "Drücken Sie jetzt Start.|Keep me.|Other story" {
		t.Fatalf("re-parsed texts = %q", got)
	}
	if again[0].RichText != `Drücken Sie jetzt <g id="1" ctype="bold">Start</g>.` {
		t.Fatalf("re-parsed rich = %s", again[0].RichText)
	}
}

func TestIDML_NothingTranslatedReturnsTheOriginal(t *testing.T) {
	src := it.Build(oneStory(it.PSR(normal, it.CSR("", it.Content("Text")))))
	if out := reconstructIDML(t, src, nil); !bytes.Equal(out, src) {
		t.Fatal("an export without translations changed the file")
	}
}

func TestIDML_RoundTripLinksBreaksAndPlaceholders(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("See "),
		it.Link("ht1", it.Content("the guide")),
		it.Content(" on page "),
		"<Content><?ACE 18?></Content>",
		it.Content(",\u2028thanks"),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	if len(segs) != 1 {
		t.Fatalf("segments = %q", texts(segs))
	}
	want := `See <g id="1" ctype="x-html-a">the guide</g> on page <x id="2" ctype="x-xml-ACE"/>,<x id="3" ctype="lb"/>thanks`
	if segs[0].RichText != want {
		t.Fatalf("rich = %s", segs[0].RichText)
	}
	// The translator moves the link and the page number and adds a break.
	tr := `Auf Seite <x id="2" ctype="x-xml-ACE"/> steht <g id="1" ctype="x-html-a">die Anleitung</g>.<x id="3" ctype="lb"/>Danke<x id="4" ctype="lb"/>!`
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: tr})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if strings.Count(story, `<HyperlinkTextSource Self="ht1"`) != 1 {
		t.Fatalf("link written %d times:\n%s", strings.Count(story, `Self="ht1"`), story)
	}
	if !strings.Contains(story, `<HyperlinkTextSource Self="ht1" Name="link" Hidden="false"><Content>die Anleitung</Content></HyperlinkTextSource>`) {
		t.Errorf("link text not inside the link:\n%s", story)
	}
	if !strings.Contains(story, "<?ACE 18?>") {
		t.Errorf("page number lost:\n%s", story)
	}
	// The break after the full stop starts a new sentence.
	again := strings.Join(texts(parseIDML(t, out)), "|")
	if again != "Auf Seite  steht die Anleitung.|Danke\n!" {
		t.Fatalf("re-parsed texts = %q", again)
	}
}

func TestIDML_RoundTripNestedTableAndOuterParagraph(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Intro text."),
		it.Table("t1", it.PSR(normal, it.CSR("", it.Content("Cell")))),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "[Intro text.]", segs[1].Key: "[Cell]"})
	got := strings.Join(texts(parseIDML(t, out)), "|")
	if got != "[Intro text.]|[Cell]" {
		t.Fatalf("texts = %q", got)
	}
	// Only the cell translated: the outer paragraph keeps its bytes.
	cellOnly := reconstructIDML(t, src, map[string]string{segs[1].Key: "Zelle"})
	story := pt.ReadParts(t, cellOnly)[it.StoryPart("u1")]
	if !strings.Contains(story, "<Content>Intro text.</Content>") || !strings.Contains(story, "<Content>Zelle</Content>") {
		t.Fatalf("story =\n%s", story)
	}
}

func TestIDML_RoundTripSentencesAndJoins(t *testing.T) {
	body := it.PSR(normal, it.CSR("", it.Content("One sentence here. Another one follows. A third.")))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	if len(segs) != 3 {
		t.Fatalf("segments = %q", texts(segs))
	}
	block := strings.TrimSuffix(segs[0].Key, "#1")
	// The second sentence keeps its source; the first and third are
	// translated, the third under a key that joins it with the second.
	out := reconstructIDML(t, src, map[string]string{
		segs[0].Key:    "Ein Satz hier.",
		block + "#2-3": "Zwei weitere.",
	})
	got := strings.Join(texts(parseIDML(t, out)), " ")
	if got != "Ein Satz hier. Zwei weitere." {
		t.Fatalf("texts = %q", got)
	}
	blocks, err := IDML{}.SentenceBlocks(src)
	if err != nil || len(blocks) != 1 || len(blocks[0].Keys) != 3 {
		t.Fatalf("SentenceBlocks = %+v, %v", blocks, err)
	}
}

func TestIDML_HiddenConditionTextStaysInPlace(t *testing.T) {
	doc := oneStory(it.PSR(normal,
		it.CSR("", it.Content("Shown.")),
		it.CSR(`AppliedConditions="Condition/Draft"`, it.Content(" Draft.")),
	))
	doc.Conditions = []it.Condition{{Self: "Condition/Draft", Hidden: true}}
	src := it.Build(doc)
	segs := parseIDML(t, src)
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "Gezeigt."})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if !strings.Contains(story, `AppliedConditions="Condition/Draft"><Content> Draft.</Content>`) {
		t.Fatalf("hidden condition text lost:\n%s", story)
	}
}

func TestIDML_LinkIsWrittenOnceWhenItsPiecesMove(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Please read "),
		it.Link("ht1", "<Content>the guide<?ACE 7?> here</Content>"),
		it.Content(" today or tomorrow"),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	want := `Please read <g id="1" ctype="x-html-a">the guide</g><x id="2" ctype="x-xml-ACE"/><g id="3" ctype="x-html-a"> here</g> today or tomorrow`
	if len(segs) != 1 || segs[0].RichText != want {
		t.Fatalf("segments = %+v", segs)
	}
	// The special character that sat in the link moves after the text.
	tr := `<g id="1" ctype="x-html-a">Die Anleitung</g><g id="3" ctype="x-html-a"> hier</g> heute oder morgen lesen<x id="2" ctype="x-xml-ACE"/>`
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: tr})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if n := strings.Count(story, `Self="ht1"`); n != 1 {
		t.Fatalf("link written %d times:\n%s", n, story)
	}
	if !strings.Contains(story, "<?ACE 7?>") {
		t.Fatalf("special character lost:\n%s", story)
	}
}

func TestIDML_ObjectDroppedFromTranslationIsKept(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Intro "),
		it.Table("t1", it.PSR(normal, it.CSR("", it.Content("Cell")))),
		it.Content(" text."),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	if !strings.Contains(segs[0].RichText, `ctype="x-xml-Table"`) {
		t.Fatalf("table chip missing: %s", segs[0].RichText)
	}
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "Einleitung ohne Tabelle.", segs[1].Key: "Zelle"})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if strings.Count(story, `<Table Self="t1"`) != 1 || !strings.Contains(story, "<Content>Zelle</Content>") {
		t.Fatalf("table lost or written twice:\n%s", story)
	}
}

// designmap.xml names every link source, so a translation without the
// link's chip still writes the link element.
func TestIDML_LinkDroppedFromTranslationIsKept(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Read "),
		it.Link("ht1", it.Content("the guide")),
		it.Content(" today or tomorrow, please."),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "Bitte heute oder morgen lesen."})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if n := strings.Count(story, `<HyperlinkTextSource Self="ht1"`); n != 1 {
		t.Fatalf("link written %d times:\n%s", n, story)
	}
	if !strings.Contains(story, "<Content>Bitte heute oder morgen lesen.</Content>") {
		t.Fatalf("translation missing:\n%s", story)
	}
}

// An XML element keeps its Self, which the document's XML structure names,
// so one whose chip the translation dropped is written too.
func TestIDML_XMLElementDroppedFromTranslationIsKept(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Order "),
		`<XMLElement Self="di2i3" MarkupTag="XMLTag/sku"><Content>A-100</Content></XMLElement>`,
		it.Content(" today or tomorrow, please."),
	))
	src := it.Build(oneStory(body))
	segs := parseIDML(t, src)
	if !strings.Contains(segs[0].RichText, `<g id="1"`) {
		t.Fatalf("XML element chip missing: %s", segs[0].RichText)
	}
	out := reconstructIDML(t, src, map[string]string{segs[0].Key: "Bitte heute oder morgen bestellen."})
	story := pt.ReadParts(t, out)[it.StoryPart("u1")]
	if n := strings.Count(story, `<XMLElement Self="di2i3"`); n != 1 {
		t.Fatalf("XML element written %d times:\n%s", n, story)
	}
}
