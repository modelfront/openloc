package reviewdoc

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

	"openloc/internal/inlinetag"
)

// Column widths in twentieths of a point, filling a landscape Letter page
// with half-inch margins: #, Source, Target, Comment, Match, Status. The
// reader takes the first four by position, so new columns go after Comment.
var colWidths = [6]int{700, 4700, 4700, 2200, 1000, 1100}

// instructions is the paragraph above the table, in plain words for a
// reviewer who has never seen a CAT tool.
var instructions = []string{
	"How to review:",
	"• Edit only the Target column. Track Changes is on, so your edits are marked.",
	"• Write remarks in the Comment column, or add Word comments.",
	hintTags,
	"• Do not change the # column and do not add rows. You may delete rows you do not review.",
	hintLocked,
	hintMatch,
	"• Save the file as .docx and send it back.",
}

// WriteDOCX builds the review file for t. word/document.xml is written into
// the zip row by row, so a large file is held only compressed.
func WriteDOCX(t Table) ([]byte, error) {
	if t.Meta.ExportedAt.IsZero() {
		t.Meta.ExportedAt = time.Now()
	}
	withComments := false
	for _, r := range t.Rows {
		if len(r.Comments) > 0 {
			withComments = true
			break
		}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, write func(io.Writer) error) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: t.Meta.ExportedAt})
		if err != nil {
			return fmt.Errorf("add %s: %w", name, err)
		}
		if err := write(w); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
		return nil
	}
	text := func(body string) func(io.Writer) error {
		return func(w io.Writer) error {
			_, err := io.WriteString(w, body)
			return err
		}
	}
	var comments string
	parts := []struct {
		name  string
		write func(io.Writer) error
	}{
		{"[Content_Types].xml", text(contentTypes(withComments))},
		{"_rels/.rels", text(packageRels)},
		{partDocument, func(w io.Writer) (err error) {
			comments, err = writeDocument(w, t)
			return err
		}},
		{"word/_rels/document.xml.rels", text(documentRels(withComments))},
		{"word/styles.xml", text(stylesXML)},
		{"word/settings.xml", text(settingsXML)},
		{partCore, text(coreXML(t.Meta))},
		{partCustom, text(customXML(t.Meta))},
	}
	for _, p := range parts {
		if err := add(p.name, p.write); err != nil {
			return nil, err
		}
	}
	if withComments {
		if err := add(partComments, text(comments)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("close review file: %w", err)
	}
	return buf.Bytes(), nil
}

// writeDocument writes word/document.xml to w, one row at a time, and returns
// word/comments.xml when any row has comments.
func writeDocument(w io.Writer, t Table) (comments string, err error) {
	var b, cb strings.Builder
	flush := func() error {
		_, err := io.WriteString(w, b.String())
		b.Reset()
		return err
	}
	b.WriteString(xmlHeader)
	b.WriteString(`<w:document xmlns:w="` + nsW + `" xmlns:r="` + nsR + `"><w:body>`)
	para(&b, "Title", "Review: "+t.Meta.FileName)
	para(&b, "", headingLine(t.Meta))
	for _, line := range instructions {
		para(&b, "", line)
	}
	b.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="0" w:type="auto"/>`)
	b.WriteString(`<w:tblLayout w:type="fixed"/><w:tblCaption w:val="OpenLoc review table"/></w:tblPr><w:tblGrid>`)
	for _, w := range colWidths {
		fmt.Fprintf(&b, `<w:gridCol w:w="%d"/>`, w)
	}
	b.WriteString(`</w:tblGrid>`)
	headerRow(&b)
	commentID := 0
	for _, r := range t.Rows {
		writeRow(&b, &cb, r, &commentID)
		if err := flush(); err != nil {
			return "", err
		}
	}
	b.WriteString(`</w:tbl><w:p/>`)
	b.WriteString(`<w:sectPr><w:pgSz w:w="15840" w:h="12240" w:orient="landscape"/>`)
	b.WriteString(`<w:pgMar w:top="720" w:right="720" w:bottom="720" w:left="720" w:header="360" w:footer="360" w:gutter="0"/></w:sectPr>`)
	b.WriteString(`</w:body></w:document>`)
	if err := flush(); err != nil {
		return "", err
	}
	if commentID == 0 {
		return "", nil
	}
	return xmlHeader + `<w:comments xmlns:w="` + nsW + `">` + cb.String() + `</w:comments>`, nil
}

func para(b *strings.Builder, style, text string) {
	b.WriteString(`<w:p>`)
	if style != "" {
		b.WriteString(`<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`)
	}
	textRuns(b, text, "")
	b.WriteString(`</w:p>`)
}

func headerRow(b *strings.Builder) {
	b.WriteString(`<w:tr><w:trPr><w:tblHeader/><w:cantSplit/></w:trPr>`)
	for i, h := range []string{"#", "Source", "Target", "Comment", "Match", "Status"} {
		cellOpen(b, i, headFill)
		b.WriteString(`<w:p>`)
		textRuns(b, h, `<w:b/>`)
		b.WriteString(`</w:p></w:tc>`)
	}
	b.WriteString(`</w:tr>`)
}

func cellOpen(b *strings.Builder, col int, fill string) {
	fmt.Fprintf(b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, colWidths[col])
	if fill != "" {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/>`)
	}
	b.WriteString(`</w:tcPr>`)
}

func writeRow(b, cb *strings.Builder, r Row, commentID *int) {
	tbl := inlinetag.NewTable()
	source := inlinetag.EncodeWith(tbl, r.SourceRich)
	target := inlinetag.EncodeWith(tbl, r.TargetRich)
	targetFill := ""
	if r.Locked {
		targetFill = greyFill
	}
	b.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)

	cellOpen(b, 0, greyFill)
	b.WriteString(`<w:p><w:sdt><w:sdtPr><w:alias w:val="Segment"/><w:tag w:val="` + esc(keyTagPrefix+r.Key) + `"/>`)
	b.WriteString(`<w:lock w:val="sdtContentLocked"/></w:sdtPr><w:sdtContent>`)
	textRuns(b, r.Number, "")
	b.WriteString(`</w:sdtContent></w:sdt></w:p></w:tc>`)

	cellOpen(b, 1, greyFill)
	b.WriteString(`<w:p>`)
	chipRuns(b, source, tbl, false)
	b.WriteString(`</w:p></w:tc>`)

	cellOpen(b, 2, targetFill)
	b.WriteString(`<w:p>`)
	var ids []int
	for _, c := range r.Comments {
		ids = append(ids, *commentID)
		fmt.Fprintf(b, `<w:commentRangeStart w:id="%d"/>`, *commentID)
		writeComment(cb, *commentID, c)
		*commentID++
	}
	chipRuns(b, target, tbl, true)
	for _, id := range ids {
		fmt.Fprintf(b, `<w:commentRangeEnd w:id="%d"/><w:r><w:commentReference w:id="%d"/></w:r>`, id, id)
	}
	b.WriteString(`</w:p></w:tc>`)

	cellOpen(b, 3, "")
	b.WriteString(`<w:p/></w:tc>`)

	for i, label := range []string{r.Match, statusLabel(r)} {
		cellOpen(b, 4+i, greyFill)
		b.WriteString(`<w:p>`)
		textRuns(b, label, `<w:color w:val="`+mutedText+`"/>`)
		b.WriteString(`</w:p></w:tc>`)
	}
	b.WriteString(`</w:tr>`)
}

func statusLabel(r Row) string {
	if r.Locked {
		return "Locked (not imported)"
	}
	switch r.Status {
	case StatusConfirmed:
		return "Confirmed"
	case StatusDraft:
		return "Draft"
	default:
		return "Not translated"
	}
}

// chipRuns writes chip text: text runs, and each label in the tag style. In
// the target, a label is a locked content control, so Word will not let the
// reviewer delete or edit it.
func chipRuns(b *strings.Builder, chips string, tbl *inlinetag.Table, locked bool) {
	for _, p := range inlinetag.Split(chips, tbl) {
		if !p.Label {
			textRuns(b, p.Text, "")
			continue
		}
		if locked {
			b.WriteString(`<w:sdt><w:sdtPr><w:alias w:val="Tag"/><w:tag w:val="` + tagControl + `"/>`)
			b.WriteString(`<w:lock w:val="sdtContentLocked"/></w:sdtPr><w:sdtContent>`)
		}
		textRuns(b, p.Text, `<w:rStyle w:val="OpenLocTag"/>`)
		if locked {
			b.WriteString(`</w:sdtContent></w:sdt>`)
		}
	}
}

// textRuns writes text as one run, a line break as <w:br/> and a tab as
// <w:tab/>. rPr is the run's properties, without the wrapping element.
func textRuns(b *strings.Builder, text, rPr string) {
	if text == "" {
		return
	}
	b.WriteString(`<w:r>`)
	if rPr != "" {
		b.WriteString(`<w:rPr>` + rPr + `</w:rPr>`)
	}
	start := 0
	flush := func(end int) {
		if end > start {
			b.WriteString(`<w:t xml:space="preserve">` + esc(text[start:end]) + `</w:t>`)
		}
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			flush(i)
			b.WriteString(`<w:br/>`)
			start = i + 1
		case '\t':
			flush(i)
			b.WriteString(`<w:tab/>`)
			start = i + 1
		case '\r':
			flush(i)
			start = i + 1
		}
	}
	flush(len(text))
	b.WriteString(`</w:r>`)
}

func writeComment(cb *strings.Builder, id int, c Comment) {
	author := c.Author
	if author == "" {
		author = "OpenLoc"
	}
	fmt.Fprintf(cb, `<w:comment w:id="%d" w:author="%s"`, id, esc(author))
	if !c.Date.IsZero() {
		cb.WriteString(` w:date="` + c.Date.UTC().Format(time.RFC3339) + `"`)
	}
	cb.WriteString(`>`)
	for _, line := range strings.Split(c.Text, "\n") {
		cb.WriteString(`<w:p>`)
		textRuns(cb, line, "")
		cb.WriteString(`</w:p>`)
	}
	cb.WriteString(`</w:comment>`)
}
