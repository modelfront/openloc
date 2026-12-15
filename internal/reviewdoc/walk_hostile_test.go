package reviewdoc

import (
	"context"
	"strings"
	"testing"
)

// A comment anchored in a row that a later w:tblHeader turns into a header
// row names a row the reader never keeps. Reading such a file must refuse
// nothing and crash nothing: the row and its comment are left out.
func TestRead_CommentInRowThatBecomesHeader(t *testing.T) {
	tbl, _ := sampleTable()
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			last := strings.LastIndex(s, "</w:tr>")
			s = s[:last] + `<w:tc><w:p><w:r><w:commentReference w:id="9"/></w:r></w:p></w:tc><w:trPr><w:tblHeader/></w:trPr>` + s[last:]
			return strp(s)
		},
		"word/comments.xml": func(string) *string {
			return strp(`<w:comments xmlns:w="` + nsW + `"><w:comment w:id="9" w:author="X"><w:p><w:r><w:t>orphan</w:t></w:r></w:p></w:comment></w:comments>`)
		},
	})
	doc, err := ReadDOCX(context.Background(), docx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got, want := len(doc.Rows), len(tbl.Rows)-1; got != want {
		t.Fatalf("rows = %d, want %d (the last row became a header row)", got, want)
	}
	for _, row := range doc.Rows {
		if len(row.FileComments) != 0 {
			t.Errorf("row %s carries %+v; the comment's row was not kept", row.Key, row.FileComments)
		}
	}
}

// A table a reviewer inserts into a cell may have a header row of its own.
// It marks nothing about the review row around it, which stays a data row
// and keeps its Word comment.
func TestRead_NestedTableHeaderKeepsTheReviewRow(t *testing.T) {
	tbl, _ := sampleTable()
	tbl.Rows[0].Comments = nil
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			s = strings.Replace(s, `<w:r><w:t xml:space="preserve">Hallo Welt</w:t></w:r>`,
				`<w:r><w:t xml:space="preserve">Hallo Welt</w:t></w:r><w:r><w:commentReference w:id="4"/></w:r>`, 1)
			s = strings.Replace(s, `<w:p/></w:tc>`,
				`<w:tbl><w:tr><w:trPr><w:tblHeader/></w:trPr><w:tc><w:p><w:r><w:t>inner</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/></w:tc>`, 1)
			return strp(s)
		},
		"word/comments.xml": func(string) *string {
			return strp(`<w:comments xmlns:w="` + nsW + `"><w:comment w:id="4" w:author="Anna"><w:p><w:r><w:t>keep me</w:t></w:r></w:p></w:comment></w:comments>`)
		},
	})
	doc, err := ReadDOCX(context.Background(), docx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(doc.Rows) != len(tbl.Rows) {
		t.Fatalf("rows = %d, want %d: the nested header row dropped a review row", len(doc.Rows), len(tbl.Rows))
	}
	if c := doc.Rows[0].FileComments; len(c) != 1 || c[0].Text != "keep me" {
		t.Errorf("first row's comments = %+v, want the one anchored in it", c)
	}
}

// The same in a middle row: the comment of a row that becomes a header row
// must not slide onto the next row the reader keeps.
func TestRead_CommentOfAMiddleHeaderRowStaysOff(t *testing.T) {
	tbl, _ := sampleTable()
	for i := range tbl.Rows {
		tbl.Rows[i].Comments = nil
	}
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			// The second </w:tr> closes the first data row (the first closes the header).
			end := strings.Index(s, "</w:tr>")
			end += strings.Index(s[end+1:], "</w:tr>") + 1
			s = s[:end] + `<w:tc><w:p><w:r><w:commentReference w:id="5"/></w:r></w:p></w:tc><w:trPr><w:tblHeader/></w:trPr>` + s[end:]
			return strp(s)
		},
		"word/comments.xml": func(string) *string {
			return strp(`<w:comments xmlns:w="` + nsW + `"><w:comment w:id="5" w:author="X"><w:p><w:r><w:t>not the next row's</w:t></w:r></w:p></w:comment></w:comments>`)
		},
	})
	doc, err := ReadDOCX(context.Background(), docx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(doc.Rows) != len(tbl.Rows)-1 {
		t.Fatalf("rows = %d, want %d (the first data row became a header row)", len(doc.Rows), len(tbl.Rows)-1)
	}
	for _, row := range doc.Rows {
		if len(row.FileComments) != 0 {
			t.Errorf("row %s carries %+v: the comment slid onto a kept row", row.Key, row.FileComments)
		}
	}
}

// Word saves a soft hyphen (U+00AD) and a non-breaking hyphen (U+2011) as
// their own elements, not as text. Both come back as the character, in the
// target and in a Word comment, so an unchanged row reads as unchanged.
func TestRead_HyphenElementsReadAsCharacters(t *testing.T) {
	const (
		target  = "Donau\u00addampf\u2011schiff"
		comment = "Keep Dampf\u00adschiff\u2011Name"
	)
	tbl := Table{
		Meta: Meta{FileID: 1, FileName: "a.txt", SourceLanguage: "en", TargetLanguage: "de"},
		Rows: []Row{{Number: "1", Key: "k1", SourceRich: "Steamboat", TargetRich: target,
			Comments: []Comment{{Author: "Team", Text: comment}}}},
	}
	asElements := func(s string) *string {
		s = strings.ReplaceAll(s, "\u00ad", `</w:t><w:softHyphen/><w:t xml:space="preserve">`)
		s = strings.ReplaceAll(s, "\u2011", `</w:t><w:noBreakHyphen/><w:t xml:space="preserve">`)
		return strp(s)
	}
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": asElements,
		"word/comments.xml": asElements,
	})
	for _, name := range []string{"word/document.xml", "word/comments.xml"} {
		p := part(t, docx, name)
		if !strings.Contains(p, "<w:softHyphen/>") || !strings.Contains(p, "<w:noBreakHyphen/>") || strings.ContainsAny(p, "\u00ad\u2011") {
			t.Fatalf("%s: the rewrite did not turn both hyphens into their elements", name)
		}
	}
	doc := mustRead(t, docx)
	if len(doc.Rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(doc.Rows))
	}
	if doc.Rows[0].Target != target {
		t.Errorf("target = %q, want %q", doc.Rows[0].Target, target)
	}
	if c := doc.Rows[0].FileComments; len(c) != 1 || c[0].Text != comment {
		t.Errorf("comment = %+v, want %q", c, comment)
	}
}
