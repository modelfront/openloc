package parser

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
)

const normal = "$ID/NormalParagraphStyle"

// oneStory is a document with one story placed on the first spread.
func oneStory(body string) it.Doc {
	return it.Doc{
		Spreads: []string{it.TextFrame("tf1", "u1", it.DefaultLayer, "")},
		Stories: []it.Story{{Self: "u1", Body: body}},
	}
}

func parseIDML(t *testing.T, content []byte) []Segment {
	t.Helper()
	segs, err := IDML{}.Parse(content)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return segs
}

func texts(segs []Segment) []string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = s.Text
	}
	return out
}

func TestIDML_ParagraphsEndAtBr(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("First paragraph"), it.Br(), it.Content("Second paragraph"), it.Br()),
	) + it.PSR("Heading", it.CSR("", it.Content("Third paragraph")))
	segs := parseIDML(t, it.Build(oneStory(body)))
	got := strings.Join(texts(segs), "|")
	if got != "First paragraph|Second paragraph|Third paragraph" {
		t.Fatalf("texts = %q", got)
	}
	keys := map[string]bool{}
	for _, s := range segs {
		if keys[s.Key] {
			t.Fatalf("duplicate key %q", s.Key)
		}
		keys[s.Key] = true
		if !strings.HasPrefix(s.Key, "Stories/Story_u1.xml") {
			t.Errorf("key %q does not name the story part", s.Key)
		}
		if s.Context != "spread:1" {
			t.Errorf("context = %q, want spread:1", s.Context)
		}
	}
}

func TestIDML_StyleChangesBecomeChips(t *testing.T) {
	body := it.PSR(normal,
		it.CSR("", it.Content("Press ")),
		it.CSR(`FontStyle="Bold"`, it.Content("Start")),
		// Tracking alone changes nothing a translator needs to see.
		it.CSR(`Tracking="20"`, it.Content(" to begin, see ")),
		it.CSR("", it.Link("ht1", it.Content("the guide"))),
		it.CSR("", it.Content(".")),
	)
	segs := parseIDML(t, it.Build(oneStory(body)))
	if len(segs) != 1 {
		t.Fatalf("got %d segments, want 1: %q", len(segs), texts(segs))
	}
	want := `Press <g id="1" ctype="bold">Start</g> to begin, see <g id="2" ctype="x-html-a">the guide</g>.`
	if segs[0].RichText != want {
		t.Fatalf("rich =\n %s\nwant\n %s", segs[0].RichText, want)
	}
	if segs[0].Text != "Press Start to begin, see the guide." {
		t.Fatalf("text = %q", segs[0].Text)
	}
}

func TestIDML_ForcedLineBreakAndSpecialCharacters(t *testing.T) {
	body := it.PSR(normal, it.CSR("",
		it.Content("Line one\u2028line two"),
		"<Content>Page <?ACE 18?> of 9</Content>",
	))
	segs := parseIDML(t, it.Build(oneStory(body)))
	if len(segs) != 1 {
		t.Fatalf("got %d segments: %q", len(segs), texts(segs))
	}
	want := `Line one<x id="1" ctype="lb"/>line twoPage <x id="2" ctype="x-xml-ACE"/> of 9`
	if segs[0].RichText != want {
		t.Fatalf("rich = %s\nwant   %s", segs[0].RichText, want)
	}
}

func TestIDML_SkipsHiddenLayersItemsConditionsAndNotes(t *testing.T) {
	doc := it.Doc{
		Layers:     []it.Layer{{Self: "ub"}, {Self: "hid", Hidden: true}},
		Conditions: []it.Condition{{Self: "Condition/Draft", Hidden: true}, {Self: "Condition/Print"}},
		Spreads: []string{
			it.TextFrame("tf1", "u1", "ub", "") +
				it.TextFrame("tf2", "u2", "hid", "") +
				it.TextFrame("tf3", "u3", "ub", `Visible="false"`),
		},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal,
				it.CSR("", it.Content("Shown text.")),
				it.CSR(`AppliedConditions="Condition/Draft"`, it.Content(" Draft only.")),
				it.CSR(`AppliedConditions="Condition/Print"`, it.Content(" Printed.")),
				it.CSR("", it.Note("Reviewer note")),
			)},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("On a hidden layer")))},
			{Self: "u3", Body: it.PSR(normal, it.CSR("", it.Content("Hidden frame")))},
		},
	}
	segs := parseIDML(t, it.Build(doc))
	got := strings.Join(texts(segs), "|")
	if got != "Shown text.|Printed." {
		t.Fatalf("texts = %q", got)
	}
	for _, s := range segs {
		if strings.Contains(s.RichText+s.Text, "Draft") || strings.Contains(s.RichText+s.Text, "Reviewer") {
			t.Fatalf("hidden text leaked into a segment: %+v", s)
		}
	}
}

func TestIDML_ReadingOrderFollowsSpreads(t *testing.T) {
	doc := it.Doc{
		Spreads: []string{
			it.TextFrame("tf1", "u2", "ub", ""),
			// A story threaded through two frames counts once.
			it.TextFrame("tf2", "u1", "ub", "") + it.TextFrame("tf3", "u1", "ub", ""),
		},
		MasterSpreads: []string{it.TextFrame("tfm", "um", "ub", "")},
		// The designmap lists stories in another order than they are read.
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Second page")))},
			{Self: "um", Body: it.PSR(normal, it.CSR("", it.Content("Master footer")))},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("First page")))},
			{Self: "u9", Body: it.PSR(normal, it.CSR("", it.Content("Unplaced")))},
		},
	}
	segs := parseIDML(t, it.Build(doc))
	got := strings.Join(texts(segs), "|")
	if got != "First page|Second page|Master footer|Unplaced" {
		t.Fatalf("texts = %q", got)
	}
	contexts := []string{segs[0].Context, segs[1].Context, segs[2].Context, segs[3].Context}
	if strings.Join(contexts, ",") != "spread:1,spread:2,master:1,story" {
		t.Fatalf("contexts = %q", contexts)
	}
}

func TestIDML_TablesFootnotesAndAnchoredFrames(t *testing.T) {
	doc := oneStory(it.PSR(normal,
		it.CSR("", it.Content("Before the table."),
			it.Footnote("fn1", it.PSR(normal, it.CSR("", it.Content("A footnote.")))),
			it.Table("t1",
				it.PSR(normal, it.CSR("", it.Content("Cell one"))),
				it.PSR(normal, it.CSR("", it.Content("Cell two")))),
			it.AnchoredFrame("af1", "u5"),
		),
	))
	doc.Stories = append(doc.Stories, it.Story{Self: "u5", Body: it.PSR(normal, it.CSR("", it.Content("Callout")))})
	segs := parseIDML(t, it.Build(doc))
	got := strings.Join(texts(segs), "|")
	if got != "Before the table.|A footnote.|Cell one|Cell two|Callout" {
		t.Fatalf("texts = %q", got)
	}
	if segs[0].RichText != "" {
		t.Errorf("objects at the paragraph's end belong outside the sentence: %s", segs[0].RichText)
	}
	if segs[2].Context != "spread:1/table" || segs[1].Context != "spread:1/footnote" {
		t.Errorf("contexts = %q, %q", segs[1].Context, segs[2].Context)
	}
}

func TestIDML_SentencesSplit(t *testing.T) {
	body := it.PSR(normal, it.CSR("", it.Content("One sentence here. Another one follows.")))
	segs := parseIDML(t, it.Build(oneStory(body)))
	if len(segs) != 2 || !strings.HasSuffix(segs[0].Key, "#1") || !strings.HasSuffix(segs[1].Key, "#2") {
		t.Fatalf("segments = %+v", segs)
	}
}

func TestIDML_Errors(t *testing.T) {
	valid := oneStory(it.PSR(normal, it.CSR("", it.Content("Text"))))
	cases := []struct {
		name    string
		content []byte
		want    error
	}{
		{"not a zip", []byte("not a zip at all"), ErrIDMLMalformed},
		{"an InDesign document renamed", append([]byte{0x06, 0x06, 0xED, 0xF5, 0xD8, 0x1D, 0x46, 0xE5}, make([]byte, 64)...), ErrIDMLMalformed},
		{"wrong mimetype", it.BuildWith(valid, map[string]string{"mimetype": "application/zip"}), ErrIDMLMalformed},
		{"a Word file renamed", zipOf(t, map[string]string{"word/document.xml": "<w:document/>"}), ErrIDMLMalformed},
		{"broken story XML", it.BuildWith(valid, map[string]string{it.StoryPart("u1"): "<Story><unclosed>"}), ErrIDMLMalformed},
		{"no text", it.Build(oneStory(it.PSR(normal, it.CSR("", it.Content("  "))))), ErrIDMLEmpty},
		{"story too large", withDeclaredSizes(t, it.Build(valid), map[string]uint64{it.StoryPart("u1"): maxIDMLUnzipped + 1}), ErrIDMLTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := IDML{}.Parse(tc.content)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want == ErrIDMLEmpty {
				return
			}
			if _, err := (IDML{}).Reconstruct(tc.content, map[string]string{"x": "y"}); err == nil {
				t.Fatal("Reconstruct accepted a file Parse refuses")
			}
		})
	}
}

func TestIDML_RecoversFromPanic(t *testing.T) {
	orig := parseIDMLPart
	parseIDMLPart = func([]byte, xmlParseOptions) (*xmlDoc, error) { panic("parser blew up") }
	t.Cleanup(func() { parseIDMLPart = orig })
	_, err := IDML{}.Parse(it.Build(oneStory(it.PSR(normal, it.CSR("", it.Content("Text"))))))
	if !errors.Is(err, ErrIDMLMalformed) || !errors.Is(err, errRecoveredPanic) {
		t.Fatalf("err = %v", err)
	}
}

// zipOf builds a zip with the given entries.
func zipOf(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range entries {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(fw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIDML_JourneyDoc(t *testing.T) {
	segs := parseIDML(t, it.Build(it.JourneyDoc()))
	got := strings.Join(texts(segs), "|")
	want := "Summer brochure|Our trails open in June.|Book early on our website.|Trail|Length|Printed on recycled paper"
	if got != want {
		t.Fatalf("texts = %q", got)
	}
}

func FuzzIDMLParse(f *testing.F) {
	f.Add(it.Build(it.JourneyDoc()))
	f.Add(it.Build(oneStory(it.PSR(normal, it.CSR(`FontStyle="Bold"`, it.Content("Bold. ")), it.CSR("", it.Content("Plain line"), it.Br(), "<Content><?ACE 18?></Content>")))))
	f.Add([]byte("PK\x03\x04"))
	f.Fuzz(func(t *testing.T, content []byte) {
		segs, err := IDML{}.Parse(content)
		if errors.Is(err, errRecoveredPanic) {
			t.Fatalf("Parse panicked: %v", err)
		}
		if err != nil {
			return
		}
		translations := map[string]string{}
		for _, s := range segs {
			translations[s.Key] = s.RichText + "x"
		}
		if _, err := (IDML{}).Reconstruct(content, translations); err != nil {
			t.Fatalf("a document that parses must export: %v", err)
		}
	})
}

func TestIDML_FormatFromFilename(t *testing.T) {
	if got := FormatFromFilename("Brochure.IDML"); got != "idml" {
		t.Errorf("FormatFromFilename(.idml) = %q, want idml", got)
	}
	p, err := GetParserWith("idml", ParseOptions{Segmenter: segmenterOr(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p.(IDML); !ok || v.Segmenter == nil {
		t.Errorf("GetParserWith(idml) = %#v, want IDML with the file's segmenter", p)
	}
	if !CanExportOriginal("idml") {
		t.Error("an IDML file cannot be exported")
	}
}

func TestIDML_HiddenOnlyWhenEveryConditionIsHiddenAndInHiddenGroups(t *testing.T) {
	doc := it.Doc{
		Conditions: []it.Condition{{Self: "Condition/Draft", Hidden: true}, {Self: "Condition/Print"}},
		Spreads: []string{
			it.TextFrame("tf1", "u1", it.DefaultLayer, "") +
				`<Group Self="g1" Visible="false" ItemLayer="ub">` + it.TextFrame("tf2", "u2", it.DefaultLayer, "") + `</Group>`,
		},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal,
				it.CSR(`AppliedConditions="Condition/Draft Condition/Print"`, it.Content("Shown in print")),
			)},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("In a hidden group")))},
		},
	}
	got := strings.Join(texts(parseIDML(t, it.Build(doc))), "|")
	if got != "Shown in print" {
		t.Fatalf("texts = %q", got)
	}
}

func TestIDML_HiddenAnchoredFramesAreNotTranslated(t *testing.T) {
	doc := it.Doc{
		Layers: []it.Layer{{Self: "ub"}, {Self: "hid", Hidden: true}},
		Spreads: []string{
			it.TextFrame("tf1", "u1", "ub", "") + it.TextFrame("tf2", "u2", "hid", ""),
		},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal, it.CSR("",
				it.Content("Main text."),
				`<TextFrame Self="af1" ParentStory="u3" Visible="false"/>`,
				`<TextFrame Self="af4" ParentStory="u6" ItemLayer="hid"/>`,
				`<Group Self="g1" Visible="false">`+it.AnchoredFrame("af5", "u7")+`</Group>`,
				it.Note("note"),
				`<Note Self="note2">`+it.AnchoredFrame("af2", "u4")+`</Note>`,
			))},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("Hidden layer."), it.AnchoredFrame("af3", "u5")))},
			{Self: "u3", Body: it.PSR(normal, it.CSR("", it.Content("Hidden frame.")))},
			{Self: "u4", Body: it.PSR(normal, it.CSR("", it.Content("In a note.")))},
			{Self: "u5", Body: it.PSR(normal, it.CSR("", it.Content("Anchored on a hidden layer.")))},
			{Self: "u6", Body: it.PSR(normal, it.CSR("", it.Content("Anchored frame on a hidden layer.")))},
			{Self: "u7", Body: it.PSR(normal, it.CSR("", it.Content("Anchored in a hidden group.")))},
		},
	}
	got := strings.Join(texts(parseIDML(t, it.Build(doc))), "|")
	if got != "Main text." {
		t.Fatalf("texts = %q", got)
	}
}

func TestIDML_TooManyElementsIsTooLarge(t *testing.T) {
	body := it.PSR(normal, it.CSR("", it.Content("Text"), strings.Repeat("<Leading/>", maxIDMLElements+1)))
	_, err := IDML{}.Parse(it.Build(oneStory(body)))
	if !errors.Is(err, ErrIDMLTooLarge) {
		t.Fatalf("err = %v, want ErrIDMLTooLarge", err)
	}
}

// A small zip at the element budget must stay well under a server's memory:
// two uploads may parse at once on a 2 GB server. Garbage collection is off
// while it parses, so the heap's growth is everything the parse allocated,
// an upper bound of its peak.
func TestIDML_HeapAtTheElementBudget(t *testing.T) {
	const perParagraph = 4 // ParagraphStyleRange, CharacterStyleRange, Content, Br
	para := `<ParagraphStyleRange AppliedParagraphStyle="P"><CharacterStyleRange AppliedCharacterStyle="C" PointSize="9"><Content>Short text for a paragraph</Content><Br/></CharacterStyleRange></ParagraphStyleRange>`
	content := it.Build(oneStory(strings.Repeat(para, (maxIDMLElements-100)/perParagraph)))
	runtime.GC()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	segs, err := IDML{}.Parse(content)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("a package within the budget was refused: %v", err)
	}
	// About 700 MB at today's budget; twice the elements would pass 1.4 GB.
	const maxHeap = 800 << 20
	if grown := int64(after.HeapAlloc) - int64(before.HeapAlloc); grown > maxHeap {
		t.Errorf("parsing a %d KB package at the element budget allocated %d MB, want under %d MB", len(content)>>10, grown>>20, maxHeap>>20)
	}
	runtime.KeepAlive(segs)
}
