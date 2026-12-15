package preview

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	it "openloc/internal/parser/idmltest"
)

const idmlGraphic = `<Color Self="Color/Navy" Space="RGB" ColorValue="15 46 102"/>`

func renderIDML(t *testing.T, doc it.Doc) Document {
	t.Helper()
	d, err := RenderIDML(context.Background(), it.Build(doc))
	if err != nil {
		t.Fatalf("RenderIDML: %v", err)
	}
	if d.Kind != KindHTML {
		t.Fatalf("kind = %q, reason %q", d.Kind, d.Reason)
	}
	return d
}

// A spread draws its page, and each item at its place through its own
// transform, its outline as a path when it is not a plain rectangle.
func TestRenderIDML_PagesItemsAndOutlines(t *testing.T) {
	oval := `<Oval Self="o1" ItemLayer="ub" FillColor="Color/Navy" ItemTransform="0 1 -1 0 300 100"><Properties><PathGeometry><GeometryPathType PathOpen="false"><PathPointArray>` +
		`<PathPointType Anchor="0 -20" LeftDirection="-11 -20" RightDirection="11 -20"/>` +
		`<PathPointType Anchor="20 0" LeftDirection="20 -11" RightDirection="20 11"/>` +
		`<PathPointType Anchor="0 20" LeftDirection="11 20" RightDirection="-11 20"/>` +
		`<PathPointType Anchor="-20 0" LeftDirection="-20 11" RightDirection="-20 -11"/>` +
		`</PathPointArray></GeometryPathType></PathGeometry></Properties></Oval>`
	d := renderIDML(t, it.Doc{Graphic: idmlGraphic, Spreads: []string{oval}})
	for _, want := range []string{
		`<p class="cap">Spread 1</p>`,
		`class="page" style="left:0.000cqw;top:0.000cqw;width:100.000cqw;height:129.412cqw"`,
		`transform:translate(49.020cqw,16.340cqw) matrix(0.0000,1.0000,-1.0000,0.0000,0,0)`,
		`<path d="M0.00 -20.00C11.00 -20.00 20.00 -11.00 20.00 0.00`,
		`fill="#0f2e66"`,
	} {
		if !strings.Contains(d.HTML, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

// An embedded picture is drawn; a linked one shows its file name, escaped.
func TestRenderIDML_Pictures(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake"))
	embedded := `<Image Self="i1" ItemTransform="1 0 0 1 0 0"><Properties><Contents><![CDATA[` + png + `]]></Contents></Properties></Image>`
	linked := `<Image Self="i2" ItemTransform="1 0 0 1 0 0"><Link Self="l1" LinkResourceURI="file:C:/Links/%3Cb%3Eart.psd"/></Image>`
	d := renderIDML(t, it.Doc{Spreads: []string{
		it.Shape("Rectangle", "r1", "", 10, 10, 60, 50, embedded) + it.Shape("Rectangle", "r2", "", 100, 10, 160, 50, linked),
	}})
	if !strings.Contains(d.HTML, "background-image:url(data:image/png;base64,"+png+")") {
		t.Error("the embedded picture is not drawn")
	}
	if !strings.Contains(d.HTML, `<div class="ph">&lt;b&gt;art.psd</div>`) {
		t.Error("the linked picture does not show its escaped file name")
	}
}

// A see-through item draws with its opacity, a faded one with a mask that
// fades it toward its angle.
func TestRenderIDML_Transparency(t *testing.T) {
	see := `<TransparencySetting><BlendingSetting Opacity="40"/><GradientFeatherSetting Applied="true" Angle="-52.6"/></TransparencySetting>`
	d := renderIDML(t, it.Doc{Graphic: idmlGraphic, Spreads: []string{
		`<Rectangle Self="r1" FillColor="Color/Navy" ItemTransform="1 0 0 1 0 0"><Properties><PathGeometry><GeometryPathType PathOpen="false"><PathPointArray>` +
			`<PathPointType Anchor="0 0"/><PathPointType Anchor="0 10"/><PathPointType Anchor="10 10"/><PathPointType Anchor="10 0"/>` +
			`</PathPointArray></GeometryPathType></PathGeometry></Properties>` + see + `</Rectangle>`,
	}})
	want := `background:#0f2e66;opacity:0.40;mask-image:linear-gradient(142.6deg,#000,transparent)`
	if !strings.Contains(d.HTML, want) {
		t.Errorf("page is missing %s", want)
	}
	round := `<TransparencySetting><GradientFeatherSetting Applied="true" Type="Radial"/></TransparencySetting>`
	if r := renderIDML(t, it.Doc{Spreads: []string{it.Shape("Rectangle", "r1", "", 0, 0, 10, 10, round)}}); !strings.Contains(r.HTML, "mask-image:radial-gradient(closest-side,#000,transparent)") {
		t.Error("a radial fade does not fade from the middle out")
	}
	if plain := renderIDML(t, it.Doc{Spreads: []string{it.Shape("Rectangle", "r1", "", 0, 0, 10, 10)}}); strings.Contains(plain.HTML, "opacity:") || strings.Contains(plain.HTML, "mask-image") {
		t.Error("an opaque item draws with opacity or a mask")
	}
}

// A picture on a parent page that two pages use is drawn under both, with
// its data written once.
func TestRenderIDML_PictureOnAParentPageIsWrittenOnce(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake"))
	embedded := `<Image Self="i1" ItemTransform="1 0 0 1 0 0"><Properties><Contents><![CDATA[` + png + `]]></Contents></Properties></Image>`
	d := renderIDML(t, it.Doc{
		Spreads:       []string{"", ""},
		SpreadMasters: []string{"m1", "m1"},
		MasterSpreads: []string{it.Shape("Rectangle", "r1", "", 10, 10, 60, 50, embedded)},
	})
	if n := strings.Count(d.HTML, png); n != 1 {
		t.Errorf("picture data written %d times, want 1", n)
	}
	if n := strings.Count(d.HTML, `class="pic img0"`); n != 2 {
		t.Errorf("picture drawn %d times, want under both pages", n)
	}
}

// A document the reader refuses, past its element budget or its read time,
// shows as too large to preview, not as an error.
func TestRenderIDML_ReaderRefusalIsTooLarge(t *testing.T) {
	huge := it.Build(it.Doc{Spreads: []string{strings.Repeat("<x/>", 600_000)}})
	t.Run("element budget", func(t *testing.T) {
		d, err := RenderIDML(context.Background(), huge)
		if err != nil || d.Kind != KindUnavailable || d.Reason != TooLargeReason {
			t.Fatalf("got %+v, %v; want too large", d, err)
		}
	})
	t.Run("read time", func(t *testing.T) {
		old := maxLayoutReadTime
		maxLayoutReadTime = 0
		defer func() { maxLayoutReadTime = old }()
		d, err := RenderIDML(context.Background(), it.Build(it.Doc{Spreads: []string{""}}))
		if err != nil || d.Kind != KindUnavailable || d.Reason != TooLargeReason {
			t.Fatalf("got %+v, %v; want too large", d, err)
		}
	})
}

// Runs carry their font, size, colour and position; text keeps its marks.
func TestRenderIDML_Text(t *testing.T) {
	marked := "\uE000\uE011\uE001Hello\uE002\uE011\uE003"
	d := renderIDML(t, it.Doc{
		Graphic: idmlGraphic,
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 0, 0, 306, 100)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR("$ID/NormalParagraphStyle",
			`<CharacterStyleRange PointSize="18" FillColor="Color/Navy" FontStyle="Bold"><Properties><AppliedFont type="string">Raleway</AppliedFont></Properties><Content>`+marked+`</Content></CharacterStyleRange>`,
			it.CSR(`Position="Superscript" PointSize="10"`, it.Content("1")),
		)}},
	})
	for _, want := range []string{
		marked,
		`font-size:2.941cqw;line-height:3.529cqw;font-weight:700;color:#0f2e66;font-family:&#34;Raleway&#34;,&#34;Helvetica Neue&#34;,Arial,sans-serif`,
		// A raised run gets no line height of its own: it never makes its line taller.
		`<span style="vertical-align:super;font-size:0.980cqw">1</span>`,
	} {
		if !strings.Contains(d.HTML, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

// A line is as tall as the largest leading on it, each run carrying its
// own, and a run draws in its font weight and letter spacing, so text fills
// its frame as in InDesign.
func TestRenderIDML_LeadingTrackingAndWeight(t *testing.T) {
	d := renderIDML(t, it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 0, 0, 306, 100)},
		Stories: []it.Story{
			{Self: "u1", Body: it.PSR("$ID/NormalParagraphStyle",
				`<CharacterStyleRange FontStyle="45 Light" PointSize="9.75" Tracking="-20"><Properties><Leading type="unit">11</Leading></Properties><Content>Light text</Content></CharacterStyleRange>`,
				`<CharacterStyleRange PointSize="10"><Properties><Leading type="unit">2</Leading></Properties><Content>tight`+"\u2028"+`</Content></CharacterStyleRange>`,
			) + it.PSR("$ID/NormalParagraphStyle",
				it.CSR(`PointSize="18"`, it.Content("Auto")),
			)},
		},
	})
	// Sizes and leading as a share of the 612pt spread.
	for _, want := range []string{
		`<p style="text-align:left;line-height:0"><span style="font-size:1.593cqw;line-height:1.797cqw;font-weight:300;letter-spacing:-0.020em">Light text</span>`,
		`<span style="font-size:1.634cqw;line-height:0.327cqw">tight</span><span style="line-height:0.327cqw"><br></span>`,
		// Automatic leading: 120% of the size.
		`<span style="font-size:2.941cqw;line-height:3.529cqw">Auto</span>`,
	} {
		if !strings.Contains(d.HTML, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

// A frame whose story goes on in another frame, or that sets its text in
// columns, is not checked for text that does not fit: the preview draws the
// whole thread in its first frame and balances columns, where InDesign fills
// one frame or column before the next.
func TestRenderIDML_FramesNotCheckedForOverset(t *testing.T) {
	story := func(self, text string) it.Story {
		return it.Story{Self: self, Body: it.PSR("$ID/NormalParagraphStyle", it.CSR("", it.Content(text)))}
	}
	threaded := strings.Replace(it.FrameAt("f1", "u1", it.DefaultLayer, 0, 0, 100, 100), `NextTextFrame="n"`, `NextTextFrame="f2"`, 1)
	columns := strings.Replace(it.FrameAt("f3", "u3", it.DefaultLayer, 0, 200, 100, 300), `</TextFrame>`, `<TextFramePreference TextColumnCount="2"/></TextFrame>`, 1)
	d := renderIDML(t, it.Doc{
		Spreads: []string{threaded + it.FrameAt("f2", "u1", it.DefaultLayer, 200, 0, 300, 100) + columns + it.FrameAt("f4", "u4", it.DefaultLayer, 0, 400, 100, 500)},
		Stories: []it.Story{story("u1", "Threaded"), story("u3", "In columns"), story("u4", "Plain")},
	})
	for _, text := range []string{"Threaded", "In columns", "Plain"} {
		i := strings.Index(d.HTML, text)
		open := strings.LastIndex(d.HTML[:i], `<div class="tx"`)
		tag := d.HTML[open : open+strings.Index(d.HTML[open:], ">")]
		if off := strings.Contains(tag, `data-overset="off"`); off != (text != "Plain") {
			t.Errorf("%s: text box %s", text, tag)
		}
	}
}

func TestRenderIDML_PastThePageBudgetIsTooLarge(t *testing.T) {
	old := maxLayoutPageBytes
	maxLayoutPageBytes = 100
	defer func() { maxLayoutPageBytes = old }()
	d, err := RenderIDML(context.Background(), it.Build(it.JourneyDoc()))
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindUnavailable || d.Reason != TooLargeReason {
		t.Fatalf("kind %q, reason %q", d.Kind, d.Reason)
	}
}

func TestFallbackFont(t *testing.T) {
	for font, want := range map[string]string{
		"Minion Pro": "Georgia,serif", "Times New Roman": "Georgia,serif", "Source Sans Pro": `"Helvetica Neue",Arial,sans-serif`,
		"Raleway": `"Helvetica Neue",Arial,sans-serif`, "": `"Helvetica Neue",Arial,sans-serif`,
	} {
		if got := fallbackFont(font); got != want {
			t.Errorf("fallbackFont(%q) = %s, want %s", font, got, want)
		}
	}
}

// Markup in a story is text: it is escaped, never run.
func TestRenderIDML_EscapesStoryText(t *testing.T) {
	d := renderIDML(t, it.Doc{
		Spreads: []string{it.FrameAt("f1", "u1", it.DefaultLayer, 0, 0, 306, 100)},
		Stories: []it.Story{{Self: "u1", Body: it.PSR("$ID/NormalParagraphStyle", it.CSR("", it.Content(`<script>alert(1)</script> & "quotes"`)))}},
	})
	if strings.Contains(d.HTML, "<script>") {
		t.Fatal("story markup reached the page as markup")
	}
	if !strings.Contains(d.HTML, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;quotes&#34;") {
		t.Errorf("story text is not shown escaped")
	}
}

// An InDesign file, like a deck, previews up to the upload limit; other
// documents up to 20 MB.
func TestMaxBytes(t *testing.T) {
	for format, want := range map[string]int{"idml": MaxDeckBytes, "pptx": MaxDeckBytes, "docx": MaxDocumentBytes, "html": MaxDocumentBytes} {
		if got := MaxBytes(format); got != want {
			t.Errorf("MaxBytes(%q) = %d, want %d", format, got, want)
		}
	}
}
