package idmltest

import (
	"fmt"
	"strings"
)

// Esc escapes text for element content.
func Esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

// TextFrame places a story on a layer. attrs are extra attributes, such as
// `Visible="false"`.
func TextFrame(self, story, layer, attrs string) string {
	return fmt.Sprintf(`<TextFrame Self="%s" ParentStory="%s" ItemLayer="%s" PreviousTextFrame="n" NextTextFrame="n" %s/>`,
		self, story, layer, attrs)
}

// FrameAt is a text frame on a layer whose rectangle runs from (x1, y1) to
// (x2, y2) in spread coordinates, written as InDesign writes it: an item
// transform and the path of its corners.
func FrameAt(self, story, layer string, x1, y1, x2, y2 float64) string {
	return fmt.Sprintf(`<TextFrame Self="%s" ParentStory="%s" ItemLayer="%s" PreviousTextFrame="n" NextTextFrame="n" ItemTransform="1 0 0 1 0 0">%s</TextFrame>`,
		self, story, layer, path(x1, y1, x2, y2))
}

// Shape is a page item of kind (Rectangle, Oval, Polygon, TextFrame) with
// extra attributes and content, such as `FillColor="Color/Blue"` and an
// <Image>, its rectangle from (x1, y1) to (x2, y2) in spread coordinates.
func Shape(kind, self, attrs string, x1, y1, x2, y2 float64, content ...string) string {
	if !strings.Contains(attrs, "ItemLayer=") {
		attrs += ` ItemLayer="` + DefaultLayer + `"`
	}
	return fmt.Sprintf(`<%[1]s Self="%[2]s" ItemTransform="1 0 0 1 0 0" %[3]s>%[4]s%[5]s</%[1]s>`,
		kind, self, attrs, path(x1, y1, x2, y2), strings.Join(content, ""))
}

// Group wraps page items in a group moved by (dx, dy).
func Group(self string, dx, dy float64, items ...string) string {
	return GroupT(self, "1 0 0 1 "+num(dx)+" "+num(dy), items...)
}

// GroupT wraps page items in a group with the item transform
// "a b c d tx ty", such as a scale.
func GroupT(self, transform string, items ...string) string {
	return fmt.Sprintf(`<Group Self="%s" ItemTransform="%s">%s</Group>`, self, transform, strings.Join(items, ""))
}

func path(x1, y1, x2, y2 float64) string {
	var b strings.Builder
	b.WriteString(`<Properties><PathGeometry><GeometryPathType PathOpen="false"><PathPointArray>`)
	for _, p := range [][2]float64{{x1, y1}, {x1, y2}, {x2, y2}, {x2, y1}} {
		pt := num(p[0]) + " " + num(p[1])
		fmt.Fprintf(&b, `<PathPointType Anchor="%s" LeftDirection="%s" RightDirection="%s"/>`, pt, pt, pt)
	}
	b.WriteString(`</PathPointArray></GeometryPathType></PathGeometry></Properties>`)
	return b.String()
}

// PSR is a paragraph style range.
func PSR(style string, content ...string) string {
	return fmt.Sprintf(`<ParagraphStyleRange AppliedParagraphStyle="ParagraphStyle/%s">%s</ParagraphStyleRange>`,
		style, strings.Join(content, ""))
}

// CSR is a character style range with the given attributes, such as
// `FontStyle="Bold"`, after the [No character style] style.
func CSR(attrs string, content ...string) string {
	if attrs != "" {
		attrs = " " + attrs
	}
	return fmt.Sprintf(`<CharacterStyleRange AppliedCharacterStyle="CharacterStyle/$ID/[No character style]"%s>%s</CharacterStyleRange>`,
		attrs, strings.Join(content, ""))
}

// Content is a text run, escaped.
func Content(text string) string { return "<Content>" + Esc(text) + "</Content>" }

// Br ends a paragraph.
func Br() string { return "<Br/>" }

// Link is a hyperlink text source around content.
func Link(self string, content ...string) string {
	return fmt.Sprintf(`<HyperlinkTextSource Self="%s" Name="link" Hidden="false">%s</HyperlinkTextSource>`,
		self, strings.Join(content, ""))
}

// CrossRef is a cross-reference source around content: the text InDesign
// generated from the reference's destination.
func CrossRef(self string, content ...string) string {
	return fmt.Sprintf(`<CrossReferenceSource Self="%s" AppliedFormat="xf1" Name="ref" Hidden="false" AppliedCharacterStyle="n">%s</CrossReferenceSource>`,
		self, strings.Join(content, ""))
}

// Table is a table whose cells hold the given paragraphs, one cell per
// argument, in one row.
func Table(self string, cells ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<Table Self="%s" HeaderRowCount="0" FooterRowCount="0" BodyRowCount="1" ColumnCount="%d">`, self, len(cells))
	b.WriteString(`<Row Self="` + self + `r0" Name="0"/>`)
	for i := range cells {
		fmt.Fprintf(&b, `<Column Self="%sc%d" Name="%d"/>`, self, i, i)
	}
	for i, c := range cells {
		fmt.Fprintf(&b, `<Cell Self="%si%d" Name="%d:0" RowSpan="1" ColumnSpan="1">%s</Cell>`, self, i, i, c)
	}
	b.WriteString(`</Table>`)
	return b.String()
}

// Footnote is a footnote holding paragraphs.
func Footnote(self string, paras ...string) string {
	return fmt.Sprintf(`<Footnote Self="%s">%s</Footnote>`, self, strings.Join(paras, ""))
}

// AnchoredFrame is a text frame anchored in a story, placing another story.
func AnchoredFrame(self, story string) string {
	return fmt.Sprintf(`<TextFrame Self="%s" ParentStory="%s" PreviousTextFrame="n" NextTextFrame="n"/>`, self, story)
}

// Note is an InDesign note, which is not translated.
func Note(text string) string {
	return `<Note Self="note1">` + PSR("$ID/NormalParagraphStyle", CSR("", Content(text))) + `</Note>`
}
