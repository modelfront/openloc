package parser

import (
	"context"
	"encoding/base64"
	"errors"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
)

const layoutGraphic = `<Color Self="Color/Black" Space="CMYK" ColorValue="0 0 0 100"/>` +
	`<Color Self="Color/Navy" Space="RGB" ColorValue="15 46 102"/>` +
	`<Color Self="Color/Cyan" Space="CMYK" ColorValue="100 0 0 0"/>` +
	`<Tint Self="Tint/Navy 50" BaseColor="Color/Navy" TintValue="50"/>`

const layoutStyles = `<RootParagraphStyleGroup>` +
	`<ParagraphStyle Self="ParagraphStyle/$ID/[No paragraph style]" PointSize="12" FontStyle="Regular" FillColor="Color/Black"><Properties><AppliedFont type="string">Minion Pro</AppliedFont></Properties></ParagraphStyle>` +
	`<ParagraphStyle Self="ParagraphStyle/Body" PointSize="10" Justification="CenterAlign" FillColor="Color/Navy"><Properties><AppliedFont type="string">Inter</AppliedFont><BasedOn type="string">$ID/[No paragraph style]</BasedOn></Properties></ParagraphStyle>` +
	`<ParagraphStyle Self="ParagraphStyle/Heading" PointSize="24"><Properties><BasedOn type="object">ParagraphStyle/Body</BasedOn></Properties></ParagraphStyle>` +
	`</RootParagraphStyleGroup><RootCharacterStyleGroup>` +
	`<CharacterStyle Self="CharacterStyle/Strong" FontStyle="Extrabold"/>` +
	`</RootCharacterStyleGroup>`

func readLayout(t *testing.T, doc it.Doc) IDMLLayout {
	t.Helper()
	l, err := ReadIDMLLayout(context.Background(), it.Build(doc))
	if err != nil {
		t.Fatalf("ReadIDMLLayout: %v", err)
	}
	return l
}

func layoutText(ps []IDMLParagraph) string {
	var b strings.Builder
	for _, p := range ps {
		for _, r := range p.Runs {
			if r.Break {
				b.WriteString("\n")
			}
			b.WriteString(r.Text)
		}
		b.WriteString("|")
		b.WriteString(layoutText(p.Inline))
	}
	return b.String()
}

// Items keep their place, outline and colours; hidden items and items on
// the pasteboard are not drawn.
func TestIDMLLayout_ItemsColoursAndPlaces(t *testing.T) {
	doc := it.Doc{
		Layers:  []it.Layer{{Self: "ub"}, {Self: "hid", Hidden: true}},
		Graphic: layoutGraphic,
		Spreads: []string{
			it.Shape("Rectangle", "r1", `FillColor="Color/Navy" StrokeColor="Color/Cyan" StrokeWeight="2"`, 10, 20, 110, 70) +
				it.Shape("Rectangle", "r2", `FillColor="Tint/Navy 50"`, 200, 20, 300, 70) +
				it.Shape("Oval", "o1", `FillColor="Color/Cyan" Visible="false"`, 10, 100, 60, 150) +
				it.Shape("Oval", "o2", `FillColor="Color/Cyan" ItemLayer="hid"`, 10, 100, 60, 150) +
				it.Shape("Rectangle", "r3", `FillColor="Color/Cyan"`, -300, 10, -100, 60) +
				it.GroupT("g1", "0.5 0 0 0.5 100 100", it.Shape("Rectangle", "r4", `FillColor="Color/Cyan"`, 0, 0, 40, 40)),
		},
		Stories: []it.Story{},
	}
	l := readLayout(t, doc)
	if len(l.Spreads) != 1 || len(l.Spreads[0].Pages) != 1 {
		t.Fatalf("spreads = %+v", l.Spreads)
	}
	items := l.Spreads[0].Items
	if len(items) != 3 {
		t.Fatalf("drew %d items, want 3 (no hidden, no pasteboard): %+v", len(items), items)
	}
	if items[0].Fill != "#0f2e66" || items[0].Stroke != "#00ffff" || items[0].StrokeWidth != 2 {
		t.Errorf("rectangle colours = %q %q %v", items[0].Fill, items[0].Stroke, items[0].StrokeWidth)
	}
	if items[0].Box != (IDMLBox{10, 20, 100, 50}) || items[0].Path != "" {
		t.Errorf("rectangle outline = %+v %q", items[0].Box, items[0].Path)
	}
	if items[1].Fill != "#8797b3" {
		t.Errorf("tinted fill = %q, want navy at 50%%", items[1].Fill)
	}
	if got := items[2].Matrix; got != (IDMLMatrix{0.5, 0, 0, 0.5, 100, 100}) {
		t.Errorf("grouped item matrix = %v", got)
	}
}

// Text takes its look from the paragraph style, the styles it is based on,
// the character style and the ranges' own settings.
func TestIDMLLayout_TextStyles(t *testing.T) {
	doc := it.Doc{
		Graphic: layoutGraphic,
		Styles:  layoutStyles,
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{{Self: "u1", Body: `<ParagraphStyleRange AppliedParagraphStyle="ParagraphStyle/Heading">` +
			it.CSR("", it.Content("Title"), it.Br()) + `</ParagraphStyleRange>` +
			`<ParagraphStyleRange AppliedParagraphStyle="ParagraphStyle/Body" Justification="RightAlign">` +
			`<CharacterStyleRange AppliedCharacterStyle="CharacterStyle/Strong"><Content>Bold</Content></CharacterStyleRange>` +
			it.CSR(`Position="Superscript" FillColor="Color/Cyan"`, it.Content("1")) +
			it.CSR("", it.Content("Line one\u2028line two")) + `</ParagraphStyleRange>`}},
	}
	l := readLayout(t, doc)
	text := l.Spreads[0].Items[0].Text
	if got := layoutText(text.Paragraphs); got != "Title|Bold1Line one\nline two|" {
		t.Fatalf("text = %q", got)
	}
	title := text.Paragraphs[0].Runs[0]
	if title.Size != 24 || title.Font != "Inter" || title.Color != "#0f2e66" || text.Paragraphs[0].Align != "center" {
		t.Errorf("heading run = %+v, align %q", title, text.Paragraphs[0].Align)
	}
	body := text.Paragraphs[1]
	if body.Align != "right" || body.Runs[0].Weight != 800 || body.Runs[0].Size != 10 {
		t.Errorf("body = %q %+v", body.Align, body.Runs[0])
	}
	if sup := body.Runs[1]; sup.Baseline != 1 || sup.Color != "#00ffff" {
		t.Errorf("superscript run = %+v", sup)
	}
}

// A run keeps the line spacing and letter spacing its own range sets, and
// the weight its font style names.
func TestIDMLLayout_RunSpacingAndWeight(t *testing.T) {
	doc := it.Doc{
		Styles:  layoutStyles,
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR("$ID/NormalParagraphStyle",
			`<CharacterStyleRange FontStyle="45 Light" PointSize="9.75" Tracking="-20"><Properties><Leading type="unit">11</Leading></Properties><Content>Light</Content></CharacterStyleRange>`,
			it.CSR(`FontStyle="95 Black"`, it.Content("Black")),
			it.CSR(`FontStyle="Semibold Italic"`, it.Content("Semi")),
			it.CSR(`FontStyle="55 Roman"`, it.Content("Roman")),
		)}},
	}
	runs := readLayout(t, doc).Spreads[0].Items[0].Text.Paragraphs[0].Runs
	if r := runs[0]; r.Weight != 300 || r.Tracking != -20 || r.Leading != 11 {
		t.Errorf("light run = %+v", r)
	}
	for i, want := range []int{900, 600, 400} {
		if got := runs[i+1].Weight; got != want {
			t.Errorf("run %q weight = %d, want %d", runs[i+1].Text, got, want)
		}
	}
	if !runs[2].Italic {
		t.Errorf("semibold italic run lost its italic")
	}
}

// A story threaded through two frames draws once, in the first; text keeps
// the preview's segment marks.
func TestIDMLLayout_ThreadedStoryAndMarks(t *testing.T) {
	marked := "\uE000\uE011\uE001Hello\uE002\uE011\uE003"
	doc := it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 100, 100) + it.FrameAt("f2", "u1", it.DefaultLayer, 200, 10, 300, 100)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content(marked)))}},
	}
	// InDesign names the next frame of a thread; the last frame names none.
	thread := strings.NewReplacer(
		`Self="f1" ParentStory="u1" ItemLayer="ub" PreviousTextFrame="n" NextTextFrame="n"`, `Self="f1" ParentStory="u1" ItemLayer="ub" PreviousTextFrame="n" NextTextFrame="f2"`,
		`Self="f2" ParentStory="u1" ItemLayer="ub" PreviousTextFrame="n" NextTextFrame="n"`, `Self="f2" ParentStory="u1" ItemLayer="ub" PreviousTextFrame="f1" NextTextFrame="n"`,
	)
	doc.Spreads[0] = thread.Replace(doc.Spreads[0])
	items := readLayout(t, doc).Spreads[0].Items
	if len(items) != 2 || layoutText(items[0].Text.Paragraphs) != marked+"|" || len(items[1].Text.Paragraphs) != 0 {
		t.Fatalf("items = %+v", items)
	}
	if !items[0].Text.Threaded || !items[1].Text.Threaded {
		t.Errorf("threaded = %v, %v; want both frames", items[0].Text.Threaded, items[1].Text.Threaded)
	}

	// The thread's last frame stored first draws the whole story, and is still
	// a frame of a thread.
	doc.Spreads[0] = thread.Replace(it.FrameAt("f2", "u1", it.DefaultLayer, 200, 10, 300, 100) + it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 100, 100))
	items = readLayout(t, doc).Spreads[0].Items
	if first := items[0].Text; layoutText(first.Paragraphs) != marked+"|" || !first.Threaded {
		t.Errorf("last frame met first: %+v", first)
	}
}

// A page shows the items of the parent page it applies; a parent page no
// page uses shows on its own only when it holds text.
func TestIDMLLayout_ParentPages(t *testing.T) {
	doc := it.Doc{
		Graphic: layoutGraphic,
		Spreads: []string{
			it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 100, 100),
			it.FrameAt("f2", "u2", it.DefaultLayer, 10, 10, 100, 100),
		},
		SpreadMasters: []string{"m1", ""},
		MasterSpreads: []string{
			it.Shape("Rectangle", "mr", `FillColor="Color/Navy"`, 0, 0, 612, 50),
			it.FrameAt("mf", "u3", it.DefaultLayer, 10, 700, 300, 750),
			it.Shape("Rectangle", "mr2", `FillColor="Color/Cyan"`, 0, 0, 612, 50),
		},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Page one")))},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("Page two")))},
			{Self: "u3", Body: it.PSR(normal, it.CSR("", it.Content("Unused parent footer")))},
		},
	}
	l := readLayout(t, doc)
	var captions []string
	for _, sp := range l.Spreads {
		captions = append(captions, sp.Caption)
	}
	if got := strings.Join(captions, "|"); got != "Spread 1|Spread 2|Parent page B-Master" {
		t.Fatalf("captions = %q", got)
	}
	first := l.Spreads[0].Items
	if len(first) != 2 || first[0].Fill != "#0f2e66" || first[1].Text == nil {
		t.Fatalf("spread 1 should draw the parent's rectangle under its frame: %+v", first)
	}
	if len(l.Spreads[1].Items) != 1 {
		t.Errorf("spread 2 applies no parent page: %+v", l.Spreads[1].Items)
	}
}

// An embedded picture is read while the media budget lasts; a linked one
// keeps its file name.
func TestIDMLLayout_Pictures(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake"))
	embedded := `<Image Self="i1" ItemTransform="1 0 0 1 0 0"><Properties><Contents><![CDATA[` + png + `]]></Contents><GraphicBounds Left="0" Top="0" Right="50" Bottom="40"/></Properties></Image>`
	linked := `<Image Self="i2" ItemTransform="1 0 0 1 0 0"><Link Self="l1" LinkResourceURI="file:C:/Work/Links/photo%201.jpg"/></Image>`
	doc := it.Doc{Spreads: []string{
		it.Shape("Rectangle", "r1", "", 10, 10, 60, 50, embedded) + it.Shape("Rectangle", "r2", "", 100, 10, 160, 50, linked),
	}}
	items := readLayout(t, doc).Spreads[0].Items
	if img := items[0].Image; img == nil || img.ContentType != "image/png" || img.Box != (IDMLBox{0, 0, 50, 40}) {
		t.Fatalf("embedded = %+v", items[0].Image)
	}
	if img := items[1].Image; img == nil || img.Data != nil || img.Link != "photo 1.jpg" {
		t.Fatalf("linked = %+v", items[1].Image)
	}
	old := maxIDMLLayoutMedia
	maxIDMLLayoutMedia = 4
	defer func() { maxIDMLLayoutMedia = old }()
	if img := readLayout(t, doc).Spreads[0].Items[0].Image; img.Data != nil {
		t.Errorf("a picture past the media budget was embedded")
	}
}

// Text placed on no page, and a frame anchored in the text, still show.
func TestIDMLLayout_UnplacedAndAnchoredText(t *testing.T) {
	doc := it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Main"), it.AnchoredFrame("af", "u2")))},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("Callout")))},
			{Self: "u3", Body: it.PSR(normal, it.CSR("", it.Content("Nowhere")))},
		},
	}
	l := readLayout(t, doc)
	if got := layoutText(l.Spreads[0].Items[0].Text.Paragraphs); got != "Main|Callout|" {
		t.Errorf("frame text = %q", got)
	}
	last := l.Spreads[len(l.Spreads)-1]
	if last.Caption != "Text placed on no page" || layoutText(last.Loose) != "Nowhere|" {
		t.Errorf("last spread = %q %q", last.Caption, layoutText(last.Loose))
	}
}

func TestIDMLLayout_RefusesWhatParseRefuses(t *testing.T) {
	if _, err := ReadIDMLLayout(context.Background(), []byte("not a zip")); !errors.Is(err, ErrIDMLMalformed) {
		t.Fatalf("err = %v", err)
	}
	orig := parseIDMLPart
	parseIDMLPart = func([]byte, xmlParseOptions) (*xmlDoc, error) { panic("boom") }
	defer func() { parseIDMLPart = orig }()
	_, err := ReadIDMLLayout(context.Background(), it.Build(oneStory(it.PSR(normal, it.CSR("", it.Content("x"))))))
	if !errors.Is(err, errRecoveredPanic) {
		t.Fatalf("err = %v", err)
	}
}

// A shape that sets no colour of its own, such as a compound path, takes the
// colour of the group around it.
func TestIDMLLayout_ShapeTakesItsGroupsColour(t *testing.T) {
	doc := it.Doc{
		Graphic: layoutGraphic,
		Spreads: []string{`<Group Self="g1" FillColor="Color/Navy" ItemTransform="1 0 0 1 0 0">` +
			it.Shape("Polygon", "p1", "", 10, 10, 60, 60) + `</Group>`},
	}
	items := readLayout(t, doc).Spreads[0].Items
	if len(items) != 1 || items[0].Fill != "#0f2e66" {
		t.Fatalf("items = %+v", items)
	}
}

// A crafted row number makes a table of the rows that exist, not of the
// number's size.
func TestIDMLLayout_TableRowsComeFromTheCells(t *testing.T) {
	table := `<Table Self="t1"><Row Self="r0" Name="0"/><Row Self="r1" Name="1"/><Column Self="c0" SingleColumnWidth="100"/>` +
		`<Cell Self="a" Name="0:0">` + it.PSR(normal, it.CSR("", it.Content("First"))) + `</Cell>` +
		`<Cell Self="b" Name="0:2000000000">` + it.PSR(normal, it.CSR("", it.Content("Last"))) + `</Cell></Table>`
	doc := it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Intro"), table))}},
	}
	paras := readLayout(t, doc).Spreads[0].Items[0].Text.Paragraphs
	tbl := paras[0].Inline[0].Table
	if tbl == nil || len(tbl.Rows) != 2 || layoutText(tbl.Rows[0][0].Paragraphs) != "First|" || len(tbl.Rows[1]) != 0 {
		t.Fatalf("table = %+v, want its two rows and no cell past them", tbl)
	}
}

// A row that cells from the row above cover entirely stays a row, so the
// rows below keep their columns.
func TestIDMLLayout_TableKeepsCoveredRows(t *testing.T) {
	cell := func(name, text, span string) string {
		return `<Cell Self="` + name + `" Name="` + name + `" RowSpan="` + span + `">` + it.PSR(normal, it.CSR("", it.Content(text))) + `</Cell>`
	}
	table := `<Table Self="t1"><Row Self="r0" Name="0"/><Row Self="r1" Name="1"/><Row Self="r2" Name="2"/>` +
		cell("0:0", "A", "2") + cell("1:0", "B", "2") + cell("0:2", "C", "1") + cell("1:2", "D", "1") + `</Table>`
	doc := it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 200)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Intro"), table))}},
	}
	tbl := readLayout(t, doc).Spreads[0].Items[0].Text.Paragraphs[0].Inline[0].Table
	if len(tbl.Rows) != 3 || len(tbl.Rows[1]) != 0 || len(tbl.Rows[2]) != 2 || tbl.Rows[0][0].RowSpan != 2 {
		t.Fatalf("rows = %+v", tbl.Rows)
	}
}

// On a spread with two pages on one side, as a gatefold has, each page
// shows the parent page at its own place.
func TestIDMLLayout_ParentPageAtTheSamePlace(t *testing.T) {
	mp := func(x float64) idmlMasterPage { return idmlMasterPage{box: IDMLBox{x, 0, 100, 100}} }
	mps := []idmlMasterPage{mp(-100), mp(0), mp(100)}
	if got := idmlSameSide(mps, 2, IDMLBox{100, 0, 100, 100}); got.box.X != 100 {
		t.Errorf("third page got the parent page at %v, want the third", got.box.X)
	}
	if got := idmlSameSide(mps[:2], 0, IDMLBox{0, 0, 100, 100}); got.box.X != 0 {
		t.Errorf("a lone right page got the parent page at %v, want the right one", got.box.X)
	}
}

// Parent page items drawn on many pages count against one budget, so a
// small file cannot make the preview draw millions of copies.
func TestIDMLLayout_ParentPageCopiesAreBudgeted(t *testing.T) {
	old := maxIDMLLayoutItems
	maxIDMLLayoutItems = 50
	defer func() { maxIDMLLayoutItems = old }()
	var masterItems strings.Builder
	for i := range 10 {
		masterItems.WriteString(it.Shape("Rectangle", "m"+strconv.Itoa(i), "", 0, 0, 10, 10))
	}
	spreads := make([]string, 10)
	masters := make([]string, 10)
	for i := range spreads {
		masters[i] = "m1"
	}
	doc := it.Doc{Spreads: spreads, SpreadMasters: masters, MasterSpreads: []string{masterItems.String()}}
	_, err := ReadIDMLLayout(context.Background(), it.Build(doc))
	if !errors.Is(err, ErrIDMLTooLarge) {
		t.Fatalf("err = %v, want ErrIDMLTooLarge for 100 drawn items past a budget of 50", err)
	}
}

// An item's own transparency is kept: its opacity and its gradient feather.
func TestIDMLLayout_Transparency(t *testing.T) {
	see := `<TransparencySetting><BlendingSetting Opacity="40"/><GradientFeatherSetting Applied="true" Angle="-52.6"/></TransparencySetting>`
	off := `<TransparencySetting><GradientFeatherSetting Applied="false" Angle="30"/></TransparencySetting>`
	doc := it.Doc{Spreads: []string{
		it.Shape("Rectangle", "r1", "", 0, 0, 10, 10, see) + it.Shape("Rectangle", "r2", "", 20, 0, 30, 10, off) + it.Shape("Rectangle", "r3", "", 40, 0, 50, 10),
	}}
	items := readLayout(t, doc).Spreads[0].Items
	if got := items[0]; got.Transparency != 0.6 || !got.Fade || got.FadeAngle != -52.6 {
		t.Errorf("see-through item = transparency %v, fade %v at %v; want 0.6, a fade at -52.6", got.Transparency, got.Fade, got.FadeAngle)
	}
	if items[0].FadeRadial {
		t.Error("a linear fade reads as radial")
	}
	for i, got := range items[1:] {
		if got.Transparency != 0 || got.Fade {
			t.Errorf("item %d = transparency %v, fade %v; want opaque, no fade", i+2, got.Transparency, got.Fade)
		}
	}
}

// A radial gradient feather fades from the middle out.
func TestIDMLLayout_RadialFade(t *testing.T) {
	round := `<TransparencySetting><GradientFeatherSetting Applied="true" Type="Radial" Angle="0"/></TransparencySetting>`
	got := readLayout(t, it.Doc{Spreads: []string{it.Shape("Rectangle", "r1", "", 0, 0, 10, 10, round)}}).Spreads[0].Items[0]
	if !got.Fade || !got.FadeRadial {
		t.Errorf("fade %v, radial %v; want a radial fade", got.Fade, got.FadeRadial)
	}
}

// A parent spread's items are copied onto each of its pages, and those
// copies count toward the budget even when no page uses the parent page.
func TestIDMLLayout_ParentSpreadCopiesAreBudgeted(t *testing.T) {
	old := maxIDMLLayoutItems
	maxIDMLLayoutItems = 50
	defer func() { maxIDMLLayoutItems = old }()
	var items strings.Builder
	for i := range 30 {
		items.WriteString(it.Shape("Rectangle", "m"+strconv.Itoa(i), "", 0, 0, 10, 10))
	}
	doc := it.Doc{Spreads: []string{""}, MasterSpreads: []string{items.String()}}
	_, err := ReadIDMLLayout(context.Background(), it.Build(doc))
	if !errors.Is(err, ErrIDMLTooLarge) {
		t.Fatalf("err = %v, want ErrIDMLTooLarge for 30 items and their 30 copies past a budget of 50", err)
	}
}

// A spread with more pages than InDesign allows has no page to measure
// against, so its items are all kept.
func TestIDMLPages_TooManyPages(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<idPkg:Spread><Spread>`)
	for range maxIDMLSpreadPages + 1 {
		b.WriteString(`<Page GeometricBounds="0 0 10 10" ItemTransform="1 0 0 1 0 0"/>`)
	}
	b.WriteString(`</Spread></idPkg:Spread>`)
	d, err := parseXMLDoc([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	sp := idmlSpreadElement(d.root)
	if _, ok := idmlPages(&xmlNode{name: "Spread", children: sp.children[:1]}); !ok {
		t.Fatal("one page does not read: the test proves nothing")
	}
	if _, ok := idmlPages(sp); ok {
		t.Error("a spread past the page cap has pages")
	}
}

// With facing pages, a page shows the parent page on its own side: the
// first spread is a lone right-hand page.
func TestIDMLLayout_FacingParentPagesBySide(t *testing.T) {
	w := it.PageWidth
	doc := it.Doc{
		FacingPages:   true,
		Graphic:       layoutGraphic,
		Spreads:       []string{it.Shape("Rectangle", "body", "", 50, -300, 300, -200)},
		SpreadMasters: []string{"m1"},
		MasterSpreads: []string{
			it.FrameAt("left", "u1", it.DefaultLayer, -w+20, 300, -20, 350) + it.FrameAt("right", "u2", it.DefaultLayer, 20, 300, w-20, 350),
		},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR(normal, it.CSR("", it.Content("Left footer")))},
			{Self: "u2", Body: it.PSR(normal, it.CSR("", it.Content("Right footer")))},
		},
	}
	// The builder writes both pages on every spread; make the first spread a
	// lone right-hand page, as InDesign does.
	content := it.BuildWith(doc, map[string]string{"Spreads/Spread_s1.xml": strings.Replace(
		it.Parts(doc)["Spreads/Spread_s1.xml"], `<Page Self="s1p1" Name="1" AppliedMaster="m1" GeometricBounds="0 0 792 612" ItemTransform="1 0 0 1 -612 -396"/>`, "", 1)})
	l, err := ReadIDMLLayout(context.Background(), content)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, item := range l.Spreads[0].Items {
		if item.Text != nil {
			texts = append(texts, layoutText(item.Text.Paragraphs))
		}
	}
	if got := strings.Join(texts, ""); got != "Right footer|" {
		t.Fatalf("the right-hand page shows %q, want the right parent page's footer", got)
	}
}

// Each part is read once, so a document whose spreads take most of the
// unzip budget still previews.
func TestIDMLLayout_ReadsEachPartOnce(t *testing.T) {
	doc := oneStory(it.PSR(normal, it.CSR("", it.Content("Text"))))
	content := it.Build(doc)
	parts := it.Parts(doc)
	spread := len(parts["Spreads/Spread_s1.xml"])
	// The parts the reader opens: the container and the XML backing story
	// are never read.
	total := 0
	for _, name := range []string{"mimetype", "designmap.xml", "Spreads/Spread_s1.xml", it.StoryPart("u1")} {
		total += len(parts[name])
	}
	old := maxIDMLLayoutUnzipped
	// Room for every part once, not for the spread twice.
	maxIDMLLayoutUnzipped = uint64(total + spread/2)
	defer func() { maxIDMLLayoutUnzipped = old }()
	if _, err := ReadIDMLLayout(context.Background(), content); err != nil {
		t.Fatalf("a document within the budget read once: %v", err)
	}
}

// The preview's reader at the element budget stays within a server's
// memory, as the translation parser does (TestIDML_HeapAtTheElementBudget).
func TestIDMLLayout_HeapAtTheElementBudget(t *testing.T) {
	const perParagraph = 4
	para := `<ParagraphStyleRange AppliedParagraphStyle="P"><CharacterStyleRange AppliedCharacterStyle="C" PointSize="9"><Content>Short text for a paragraph</Content><Br/></CharacterStyleRange></ParagraphStyleRange>`
	content := it.Build(it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 10, 10, 300, 700)},
		Stories: []it.Story{{Self: "u1", Body: strings.Repeat(para, (maxIDMLLayoutElements-200)/perParagraph)}},
	})
	runtime.GC()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	l, err := ReadIDMLLayout(context.Background(), content)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("a package within the budget was refused: %v", err)
	}
	grown := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("reading the layout of a %d KB package at the element budget allocated %d MB", len(content)>>10, grown>>20)
	const maxHeap = 800 << 20
	if grown > maxHeap {
		t.Errorf("reading the layout allocated %d MB, want under %d MB", grown>>20, maxHeap>>20)
	}
	runtime.KeepAlive(l)
}
