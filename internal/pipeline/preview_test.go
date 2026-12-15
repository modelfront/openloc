package pipeline

import (
	"bytes"
	"context"
	"html"
	"io"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/parser/idmltest"
	"openloc/internal/parser/pptxtest"
	"openloc/internal/preview"
	"openloc/internal/preview/previewtest"
	"openloc/internal/ptr"
)

const previewTenant, previewFile = 1, 1

// previewService serves source as the stored upload of a file in format,
// with one translation row per parsed segment: segment i gets id 100+i and
// the translation translate returns for its source ("" leaves it untranslated).
func previewService(t *testing.T, format db.FileFormat, source []byte, translate func(src string) string) (*Service, []parser.Segment) {
	t.Helper()
	p, err := parser.GetParserFor(string(format), true)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse(source)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	mq := newMockQuerier()
	mq.addFileProject(previewFile, 1, nil, "en", []string{"fr"})
	f := mq.files[previewFile]
	f.Format = format
	mq.files[previewFile] = f
	var rows []db.ListApprovedForExportRow
	for i, s := range segs {
		key := s.Key
		row := db.ListApprovedForExportRow{SegmentID: int64(100 + i), SegmentKey: &key, SourceText: s.Text, Status: "draft"}
		if s.RichText != "" {
			rich := s.RichText
			row.SourceRichText = &rich
		}
		if tr := translate(s.Text); tr != "" {
			row.ActiveText = &tr
		}
		rows = append(rows, row)
	}
	mq.approvedForExport[fileLangKey(previewFile, "fr")] = rows
	return NewService(mq, &passthroughTxRunner{q: mq}, memStorage(source)), segs
}

func renderPreview(t *testing.T, svc *Service, side preview.Side) preview.Document {
	t.Helper()
	doc, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, "fr", side, "")
	if err != nil {
		t.Fatalf("PreviewFile: %v", err)
	}
	return doc
}

func upper(s string) string { return strings.ToUpper(s) }

// Every segment of a text format shows up as one marked range holding the
// text the preview promised: the translation on the target side, the source
// where it is untranslated or on the source side.
func TestPreviewFile_TextFormatsMarkEverySegment(t *testing.T) {
	cases := []struct {
		name   string
		format db.FileFormat
		source string
		// in is a fragment of the rendered output that shows a marked
		// segment kept its place in the document's structure.
		in string
	}{
		{"html", db.FileFormatHtml, `<html><head><title>Doc</title></head><body><h1>Title here</h1><p>First sentence. Second sentence.</p><ul><li>An item</li></ul></body></html>`, "<h1>"},
		{"markdown", db.FileFormatMarkdown, "# Title here\n\nFirst sentence. Second sentence.\n\n- An item\n", "<h1>"},
		{"txt", db.FileFormatTxt, "First line here.\nSecond line here.\n", "<pre>"},
		{"mdx", db.FileFormatMdx, "---\ntitle: Page title\n---\n\nimport Card from './Card'\n\n# Title here\n\nFirst sentence. Second sentence.\n\n<Card title=\"Card text\" href=\"/x\" />\n\n- An item\n", "<h1>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, segs := previewService(t, c.format, []byte(c.source), func(src string) string {
				if strings.Contains(src, "Second") {
					return "" // untranslated: shows its source
				}
				return upper(src)
			})
			for _, side := range []preview.Side{preview.SideTarget, preview.SideSource} {
				doc := renderPreview(t, svc, side)
				if doc.Kind != preview.KindHTML {
					t.Fatalf("%s kind = %q", side, doc.Kind)
				}
				texts := previewtest.Texts(doc.HTML)
				for i, s := range segs {
					want := s.Text
					if side == preview.SideTarget && !strings.Contains(s.Text, "Second") {
						want = upper(s.Text)
					}
					if c.format == db.FileFormatMarkdown {
						want = strings.TrimSpace(strings.TrimLeft(want, "#-"))
					}
					if got := texts[int64(100+i)]; got != want {
						t.Errorf("%s: segment %d (%q) shows %q, want %q", side, i, s.Key, got, want)
					}
				}
				if !strings.Contains(previewtest.Strip(doc.HTML), c.in) {
					t.Errorf("%s: output lost its structure (%s):\n%s", side, c.in, doc.HTML)
				}
			}
		})
	}
}

// A deck renders as slides, each segment marked in its shape, its table
// cell or the speaker notes, with the translation in place.
func TestPreviewFile_DeckMarksEverySegment(t *testing.T) {
	const inch = 914400
	deck := pptxtest.Build(pptxtest.Deck{Slides: []pptxtest.Slide{{
		Shapes: pptxtest.At(pptxtest.TextBox(2, pptxtest.P(pptxtest.R(`lang="en-US"`, "Quarterly results"))), inch, inch, 6*inch, inch) +
			pptxtest.Table(3, []string{pptxtest.P(pptxtest.R(`lang="en-US"`, "Second region"))}),
		Notes: pptxtest.P(pptxtest.R(`lang="en-US"`, "Thank the team.")),
	}}})
	svc, segs := previewService(t, db.FileFormatPptx, deck, func(src string) string {
		if strings.Contains(src, "Second") {
			return ""
		}
		return upper(src)
	})
	if len(segs) != 3 {
		t.Fatalf("parsed %d segments, want 3", len(segs))
	}
	doc := renderPreview(t, svc, preview.SideTarget)
	if doc.Kind != preview.KindHTML {
		t.Fatalf("kind = %q", doc.Kind)
	}
	texts := previewtest.Texts(doc.HTML)
	for i, s := range segs {
		want := upper(s.Text)
		if strings.Contains(s.Text, "Second") {
			want = s.Text
		}
		if got := texts[int64(100+i)]; got != want {
			t.Errorf("segment %d (%q) shows %q, want %q", i, s.Key, got, want)
		}
	}
	if !strings.Contains(doc.HTML, `class="slide"`) {
		t.Error("the deck did not render as slides")
	}
}

// Every segment of an InDesign document shows up marked: in its frame, in a
// table cell, on a parent page, translated or not.
func TestPreviewFile_IDMLMarksEverySegment(t *testing.T) {
	svc, segs := previewService(t, db.FileFormatIdml, idmltest.Build(idmltest.JourneyDoc()), func(src string) string {
		if src == "Length" {
			return ""
		}
		return upper(src)
	})
	if len(segs) != 6 {
		t.Fatalf("parsed %d segments, want 6", len(segs))
	}
	doc := renderPreview(t, svc, preview.SideTarget)
	if doc.Kind != preview.KindHTML {
		t.Fatalf("kind = %q, reason %q", doc.Kind, doc.Reason)
	}
	texts := previewtest.Texts(doc.HTML)
	for i, s := range segs {
		want := upper(s.Text)
		if s.Text == "Length" {
			want = s.Text
		}
		if got := texts[int64(100+i)]; got != want {
			t.Errorf("segment %d (%q) shows %q, want %q", i, s.Key, got, want)
		}
	}
	if !strings.Contains(doc.HTML, `class="spread"`) {
		t.Error("the document did not render as spreads")
	}
}

var markupTag = regexp.MustCompile(`<[^>]+>`)

// Every text of an SVG drawing shows up marked in the drawing, translated or
// not, and Illustrator's private copy of the artwork stays out.
func TestPreviewFile_SVGMarksEverySegment(t *testing.T) {
	src, err := os.ReadFile("../parser/testdata/svg/illustrator.svg")
	if err != nil {
		t.Fatal(err)
	}
	svc, segs := previewService(t, db.FileFormatSvg, src, func(src string) string {
		if src == "Safe & sound" {
			return ""
		}
		return upper(src)
	})
	if len(segs) != 4 {
		t.Fatalf("parsed %d segments, want 4", len(segs))
	}
	doc := renderPreview(t, svc, preview.SideTarget)
	if doc.Kind != preview.KindHTML {
		t.Fatalf("kind = %q, reason %q", doc.Kind, doc.Reason)
	}
	texts := previewtest.Texts(doc.HTML)
	for i, s := range segs {
		want := upper(s.Text)
		if s.Text == "Safe & sound" {
			want = s.Text
		}
		// The untranslated segment keeps its <tspan>; compare what it shows.
		if got := html.UnescapeString(markupTag.ReplaceAllString(texts[int64(100+i)], "")); got != want {
			t.Errorf("segment %d (%q) shows %q, want %q", i, s.Key, got, want)
		}
	}
	if !strings.Contains(doc.HTML, "<svg ") || strings.Contains(doc.HTML, "eJzs") {
		t.Errorf("the drawing did not render as SVG without Illustrator's data:\n%s", doc.HTML)
	}
}

// A Markdown heading and list item stay a heading and a list item: the open
// mark goes after their block syntax.
func TestPreviewFile_MarkdownKeepsBlockSyntax(t *testing.T) {
	svc, _ := previewService(t, db.FileFormatMarkdown, []byte("## Heading\n\n1. First\n"), upper)
	out := previewtest.Strip(renderPreview(t, svc, preview.SideTarget).HTML)
	if !strings.Contains(out, "<h2>HEADING</h2>") || !strings.Contains(out, "<ol>") {
		t.Fatalf("block syntax lost:\n%s", out)
	}
}

// The pieces of a split segment are folded back into one block for the
// export, and each piece keeps its own range.
func TestPreviewFile_SplitPiecesKeepTheirOwnIDs(t *testing.T) {
	source := []byte("<html><body><p>Alpha beta gamma</p></body></html>")
	svc, segs := previewService(t, db.FileFormatHtml, source, func(string) string { return "" })
	if len(segs) != 1 {
		t.Fatalf("segments = %+v", segs)
	}
	key := segs[0].Key
	one, two := "ALPHA", "BETA GAMMA"
	gap := " "
	rows := []db.ListApprovedForExportRow{
		{SegmentID: 7, SegmentKey: ptr.To(key + "~1"), ExportKey: &key, SourceText: "Alpha", ActiveText: &one},
		{SegmentID: 8, SegmentKey: ptr.To(key + "~2"), ExportKey: &key, SourceText: "beta gamma", ActiveText: &two, GapBefore: &gap},
	}
	svc.queries.(*mockQuerier).approvedForExport[fileLangKey(previewFile, "fr")] = rows
	doc := renderPreview(t, svc, preview.SideTarget)
	texts := previewtest.Texts(doc.HTML)
	if texts[7] != "ALPHA" || texts[8] != "BETA GAMMA" {
		t.Fatalf("ranges = %v\n%s", texts, doc.HTML)
	}
	if !strings.Contains(previewtest.Strip(doc.HTML), "<p>ALPHA BETA GAMMA</p>") {
		t.Errorf("pieces not folded into their block:\n%s", doc.HTML)
	}
}

// countingStorage serves the same bytes for any path and counts how many
// were read.
type countingStorage struct {
	data []byte
	read *int
}

func (c countingStorage) Download(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(&countingReader{r: bytes.NewReader(c.data), n: c.read}), nil
}

type countingReader struct {
	r io.Reader
	n *int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += n
	return n, err
}

// A document too large to render whole says so, having read no more of the
// upload than the limit.
func TestPreviewFile_TooLargeIsUnavailable(t *testing.T) {
	old := previewMaxBytes
	previewMaxBytes = func(string) int { return 16 }
	defer func() { previewMaxBytes = old }()
	upload := []byte(strings.Repeat("A line longer than sixteen bytes.\n", 200))
	svc, _ := previewService(t, db.FileFormatTxt, upload, upper)
	read := 0
	svc.storage = countingStorage{data: upload, read: &read}
	doc := renderPreview(t, svc, preview.SideTarget)
	if doc.Kind != preview.KindUnavailable || doc.Reason == "" || doc.HTML != "" {
		t.Fatalf("doc = %+v, want unavailable with a reason", doc)
	}
	if read > 16+1 {
		t.Errorf("read %d bytes of a %d-byte upload to find it too large", read, len(upload))
	}
}

// A deck may be larger than any other previewed document: its size is
// pictures, which the rebuild copies as they are. A text file of the same
// size is too large, and a deck past its own limit is too, found without
// reading the rest of it.
func TestPreviewFile_DeckLimitIsLargerThanTheDocumentLimit(t *testing.T) {
	over := preview.MaxDocumentBytes + 1<<20

	small, _ := previewService(t, db.FileFormatTxt, []byte("Hello there.\n"), upper)
	small.storage = memStorage(bytes.Repeat([]byte("A line of text.\n"), over/16))
	if doc := renderPreview(t, small, preview.SideTarget); doc.Kind != preview.KindUnavailable || doc.Reason != preview.TooLargeReason {
		t.Fatalf("a %d-byte text file: kind %q, reason %q; want too large", over, doc.Kind, doc.Reason)
	}

	picture := make([]byte, over)
	// Incompressible, so the zip stays past the limit.
	if _, err := rand.NewChaCha8([32]byte{}).Read(picture); err != nil {
		t.Fatal(err)
	}
	deck := pptxtest.Build(pptxtest.Deck{Slides: []pptxtest.Slide{{
		Shapes: pptxtest.TextBox(2, pptxtest.P(pptxtest.R(`lang="en-US"`, "Quarterly results"))) + pptxtest.Picture(3, "Photo"),
		Image:  picture,
	}}})
	if len(deck) <= preview.MaxDocumentBytes {
		t.Fatalf("deck is %d bytes, want over %d", len(deck), preview.MaxDocumentBytes)
	}
	svc, _ := previewService(t, db.FileFormatPptx, deck, upper)
	doc := renderPreview(t, svc, preview.SideTarget)
	if doc.Kind != preview.KindHTML || !strings.Contains(previewtest.Strip(doc.HTML), "QUARTERLY RESULTS") {
		t.Fatalf("a %d-byte deck: kind %q, reason %q; want its slides", len(deck), doc.Kind, doc.Reason)
	}

	huge := make([]byte, preview.MaxDeckBytes+1<<20)
	read := 0
	svc.storage = countingStorage{data: huge, read: &read}
	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindUnavailable || doc.Reason != preview.TooLargeReason {
		t.Fatalf("a %d-byte deck: kind %q, reason %q; want too large", len(huge), doc.Kind, doc.Reason)
	}
	// The first 20 MB, then the deck again from the start once it has a
	// place, never past the limit.
	if want := previewGateBytes + 1 + preview.MaxDeckBytes + 1; read > want {
		t.Errorf("read %d bytes of a %d-byte deck to find it too large, want at most %d", read, len(huge), want)
	}
}

func TestPreviewFile_FormatWithoutLayoutIsUnavailable(t *testing.T) {
	svc, _ := previewService(t, db.FileFormatJsonI18n, []byte(`{"a":"Hello"}`), upper)
	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindUnavailable {
		t.Fatalf("kind = %q", doc.Kind)
	}
}

func TestPreviewFile_OtherTenantsFileIsNotFound(t *testing.T) {
	svc, _ := previewService(t, db.FileFormatTxt, []byte("Hello there.\n"), upper)
	if _, err := svc.PreviewFile(context.Background(), previewTenant+1, previewFile, "fr", preview.SideTarget, ""); err == nil {
		t.Fatal("another tenant's file rendered")
	}
}

// A workbook's cells carry the ids of the segments they show: the target
// column on the target side, the source column on the source side.
func TestPreviewFile_WorkbookCellsCarrySegmentIDs(t *testing.T) {
	wb := excelize.NewFile()
	for cell, v := range map[string]string{"A1": "en", "B1": "fr", "A2": "Hello", "A3": "Goodbye"} {
		if err := wb.SetCellValue("Sheet1", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	var upload bytes.Buffer
	if err := wb.Write(&upload); err != nil {
		t.Fatal(err)
	}
	wb.Close()
	svc, segs := previewService(t, db.FileFormatXlsx, upload.Bytes(), func(src string) string {
		if src == "Hello" {
			return "Bonjour"
		}
		return ""
	})
	if len(segs) != 2 {
		t.Fatalf("segments = %+v", segs)
	}
	target := renderPreview(t, svc, preview.SideTarget)
	if target.Kind != preview.KindHTML || target.Sheet != "Sheet1" {
		t.Fatalf("doc = %+v", target)
	}
	for _, want := range []string{`<td data-seg="100">Bonjour</td>`, `<td data-seg="101"></td>`, `<td>Hello</td>`} {
		if !strings.Contains(target.HTML, want) {
			t.Errorf("target side lacks %s:\n%s", want, target.HTML)
		}
	}
	source := renderPreview(t, svc, preview.SideSource)
	for _, want := range []string{`<td data-seg="100">Hello</td>`, `<td data-seg="101">Goodbye</td>`} {
		if !strings.Contains(source.HTML, want) {
			t.Errorf("source side lacks %s:\n%s", want, source.HTML)
		}
	}
}

// A multilingual workbook writes each language into its own column, so on the
// target side the segment is the cell in the job language's column: not its
// source cell, and not another language's column.
func TestPreviewFile_MultilingualWorkbookMarksTheLanguageColumn(t *testing.T) {
	wb := excelize.NewFile()
	for cell, v := range map[string]string{"A1": "Name", "B1": "French", "C1": "German", "A2": "Blue chair"} {
		if err := wb.SetCellValue("Sheet1", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	var upload bytes.Buffer
	if err := wb.Write(&upload); err != nil {
		t.Fatal(err)
	}
	wb.Close()
	layoutJSON := []byte(`{"sheets":[{"name":"Sheet1","header_row":true,"columns":["A"],"target_columns":[{"language":"fr","column":"B"},{"language":"de","column":"C"}]}]}`)
	layout, err := parser.ParseXLSXLayout(layoutJSON)
	if err != nil {
		t.Fatal(err)
	}
	p, err := parser.GetParserWith("xlsx", parser.ParseOptions{InlineHTML: true, XLSXLayout: layout})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse(upload.Bytes())
	if err != nil || len(segs) != 1 {
		t.Fatalf("segments = %+v, err = %v", segs, err)
	}
	translations := map[string]string{"fr": "Chaise bleue", "de": "Blauer Stuhl"}
	for lang, translated := range translations {
		t.Run(lang, func(t *testing.T) {
			mq := newMockQuerier()
			mq.addFileProject(previewFile, 1, nil, "en", []string{lang})
			f := mq.files[previewFile]
			f.Format = db.FileFormatXlsx
			f.XlsxLayout = layoutJSON
			mq.files[previewFile] = f
			mq.approvedForExport[fileLangKey(previewFile, lang)] = []db.ListApprovedForExportRow{
				{SegmentID: 100, SegmentKey: &segs[0].Key, SourceText: segs[0].Text, ActiveText: ptr.To(translated), Status: "draft"},
			}
			svc := NewService(mq, &passthroughTxRunner{q: mq}, memStorage(upload.Bytes()))

			target, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, lang, preview.SideTarget, "")
			if err != nil {
				t.Fatalf("PreviewFile: %v", err)
			}
			if want := `<td data-seg="100">` + translated + `</td>`; !strings.Contains(target.HTML, want) {
				t.Errorf("target side lacks %s:\n%s", want, target.HTML)
			}
			if got := strings.Count(target.HTML, `data-seg=`); got != 1 {
				t.Errorf("target side marks %d cells, want only the %s column's:\n%s", got, lang, target.HTML)
			}
			source, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, lang, preview.SideSource, "")
			if err != nil {
				t.Fatalf("PreviewFile: %v", err)
			}
			if want := `<td data-seg="100">Blue chair</td>`; !strings.Contains(source.HTML, want) {
				t.Errorf("source side lacks %s:\n%s", want, source.HTML)
			}
		})
	}
}
