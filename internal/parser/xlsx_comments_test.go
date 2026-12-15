package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// A cell comment is a note of the segment of its cell, as "Author: text".

// commentedWorkbook builds a cell-mode workbook (no language codes in row 1)
// whose cells carry comments of the shapes Excel writes.
func commentedWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.SetCellValue("Sheet1", "A1", "Welcome"))
	must(f.SetCellValue("Sheet1", "B1", "Checkout"))
	must(f.SetCellValue("Sheet1", "C1", "No comment here"))
	must(f.SetCellValue("Sheet1", "D1", 42))
	// Excel writes the author's name as a bold first run of the comment.
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "A1", Author: "Ann", Paragraph: []excelize.RichTextRun{
		{Text: "Ann:", Font: &excelize.Font{Bold: true}},
		{Text: "\nKeep it short"},
	}}))
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "B1", Author: "Cy", Paragraph: []excelize.RichTextRun{{Text: "Button "}, {Text: "label"}}}))
	// A comment on a cell that is not text belongs to no segment.
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "D1", Author: "Bo", Paragraph: []excelize.RichTextRun{{Text: "Price"}}}))
	_, err := f.NewSheet("Sheet2")
	must(err)
	must(f.SetCellValue("Sheet2", "A1", "Second tab"))
	must(f.AddComment("Sheet2", excelize.Comment{Cell: "A1", Author: "Bo", Paragraph: []excelize.RichTextRun{{Text: "Max 20 characters"}}}))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}

func notesByKey(segs []Segment) map[string][]string {
	out := map[string][]string{}
	for _, s := range segs {
		out[s.Key] = s.Notes
	}
	return out
}

func TestXLSXCells_CommentsBecomeNotes(t *testing.T) {
	segs, err := XLSX{}.Parse(commentedWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := map[string][]string{
		"Sheet1!A1": {"Ann: Keep it short"},
		"Sheet1!B1": {"Cy: Button label"},
		"Sheet1!C1": nil,
		"Sheet2!A1": {"Bo: Max 20 characters"},
	}
	if got := notesByKey(segs); !reflect.DeepEqual(got, want) {
		t.Errorf("notes = %#v, want %#v", got, want)
	}
}

func TestXLSXLayout_CommentsBecomeNotes(t *testing.T) {
	layout := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Sheet1", Columns: []string{"A"}}}}
	segs, err := XLSX{Layout: layout}.Parse(commentedWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := map[string][]string{"Sheet1!A1": {"Ann: Keep it short"}}
	if got := notesByKey(segs); !reflect.DeepEqual(got, want) {
		t.Errorf("notes = %#v, want %#v", got, want)
	}
}

func TestXLSXBilingual_SourceCellCommentBecomesNote(t *testing.T) {
	f := excelize.NewFile()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for cell, v := range map[string]string{"A1": "en", "B1": "fr", "A2": "Hello", "B2": "Bonjour", "A3": "Bye"} {
		must(f.SetCellValue("Sheet1", cell, v))
	}
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "A2", Author: "Ann", Paragraph: []excelize.RichTextRun{{Text: "Greeting on the home page"}}}))
	// A comment on a target cell is not about the source text.
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "B3", Author: "Ann", Paragraph: []excelize.RichTextRun{{Text: "Translator: check"}}}))
	var buf bytes.Buffer
	must(f.Write(&buf))

	segs, err := XLSX{}.Parse(buf.Bytes())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := map[string][]string{"row_2": {"Ann: Greeting on the home page"}, "row_3": nil}
	if got := notesByKey(segs); !reflect.DeepEqual(got, want) {
		t.Errorf("notes = %#v, want %#v", got, want)
	}
}

func TestXLSXCells_ExportKeepsComments(t *testing.T) {
	out, err := XLSX{}.ReconstructForLang(context.Background(), commentedWorkbook(t),
		map[string]string{"Sheet1!A1": "Willkommen", "Sheet2!A1": "Zweiter Reiter"}, ExportLangs{Target: "de"})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, _ := f.GetCellValue("Sheet1", "A1"); got != "Willkommen" {
		t.Errorf("Sheet1!A1 = %q", got)
	}
	for sheet, cells := range map[string][]string{"Sheet1": {"A1", "B1", "D1"}, "Sheet2": {"A1"}} {
		comments, err := f.GetComments(sheet)
		if err != nil {
			t.Fatalf("comments of %s: %v", sheet, err)
		}
		var got []string
		for _, c := range comments {
			got = append(got, c.Cell)
		}
		if !reflect.DeepEqual(got, cells) {
			t.Errorf("%s comments on %v, want %v", sheet, got, cells)
		}
	}
}

// excelize names an author on every comment it writes, so the comment without
// one, as other tools write it, is checked here.
func TestXLSXPlainComment(t *testing.T) {
	for _, c := range []struct {
		in   excelize.Comment
		want string
	}{
		{excelize.Comment{Text: " Check the unit "}, "Check the unit"},
		{excelize.Comment{Author: "Ann", Text: "Ann:"}, ""},
		{excelize.Comment{Author: "Ann", Text: "Annette wrote this"}, "Ann: Annette wrote this"},
	} {
		got := ""
		if cm, ok := xlsxPlainComment(c.in); ok {
			got = cm.note()
		}
		if got != c.want {
			t.Errorf("xlsxPlainComment(%+v) note = %q, want %q", c.in, got, c.want)
		}
	}
}

// threadedWorkbook is a workbook as current Excel saves threaded comments:
// a threaded comments part with the thread, persons naming the authors, and
// beside them a plain comment holding Excel's fallback text for older readers.
func threadedWorkbook(t *testing.T, threaded, persons string) []byte {
	t.Helper()
	f := excelize.NewFile()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.SetCellValue("Sheet1", "A1", "Welcome"))
	must(f.SetCellValue("Sheet1", "B1", "Checkout"))
	must(f.SetCellValue("Sheet1", "C1", "Plain"))
	fallback := "[Threaded comment]\n\nYour version of Excel allows you to read this threaded comment.\n\nComment:\n    Keep it short"
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "A1", Author: "tc={T1}", Paragraph: []excelize.RichTextRun{{Text: fallback}}}))
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "B1", Author: "tc={T3}", Paragraph: []excelize.RichTextRun{{Text: "[Threaded comment] resolved"}}}))
	must(f.AddComment("Sheet1", excelize.Comment{Cell: "C1", Author: "Cy", Paragraph: []excelize.RichTextRun{{Text: "A plain note"}}}))
	var buf bytes.Buffer
	must(f.Write(&buf))

	return rewriteZip(t, buf.Bytes(), func(w *zip.Writer, zf *zip.File) bool {
		rel := func(id, typ, target string) string {
			return `<Relationship Id="` + id + `" Type="http://schemas.microsoft.com/office/2017/10/relationships/` + typ + `" Target="` + target + `"/>`
		}
		switch zf.Name {
		case "xl/worksheets/_rels/sheet1.xml.rels":
			body := strings.Replace(readZipEntry(t, zf), "</Relationships>", rel("rId90", "threadedComment", "../threadedComments/threadedComment1.xml")+"</Relationships>", 1)
			writeZipEntry(t, w, zf.Name, body)
			if threaded != "" {
				writeZipEntry(t, w, "xl/threadedComments/threadedComment1.xml", threaded)
			}
			return true
		case "xl/_rels/workbook.xml.rels":
			body := strings.Replace(readZipEntry(t, zf), "</Relationships>", rel("rId90", "person", "persons/person.xml")+"</Relationships>", 1)
			writeZipEntry(t, w, zf.Name, body)
			if persons != "" {
				writeZipEntry(t, w, "xl/persons/person.xml", persons)
			}
			return true
		}
		return false
	})
}

const (
	threadedComments = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<ThreadedComments xmlns="http://schemas.microsoft.com/office/spreadsheetml/2018/threadedcomments" xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<threadedComment ref="A1" dT="2026-01-01T00:00:00.00" personId="{P1}" id="{T1}"><text>Keep it short</text></threadedComment>` +
		`<threadedComment ref="A1" dT="2026-01-01T00:00:00.00" personId="{P2}" id="{T2}" parentId="{T1}"><text>Agreed &amp; done</text></threadedComment>` +
		`<threadedComment ref="B1" dT="2026-01-01T00:00:00.00" personId="{P1}" id="{T3}" done="1"><text>Old remark</text></threadedComment>` +
		`<threadedComment ref="B1" dT="2026-01-01T00:00:00.00" personId="{P2}" id="{T4}" parentId="{T3}"><text>Fixed</text></threadedComment>` +
		`</ThreadedComments>`
	threadedPersons = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<personList xmlns="http://schemas.microsoft.com/office/spreadsheetml/2018/threadedcomments" xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<person displayName="Ann" id="{P1}" userId="ann" providerId="None"/><person displayName="Bo" id="{P2}" userId="bo" providerId="None"/></personList>`
)

// A threaded comment is read from its thread, not from the fallback text
// Excel saves beside it; a resolved thread is skipped.
func TestXLSXCells_ThreadedCommentsBecomeNotes(t *testing.T) {
	cases := []struct {
		name              string
		threaded, persons string
		a1, b1            []string
	}{
		{"thread with names", threadedComments, threadedPersons, []string{"Ann: Keep it short", "Bo: Agreed & done"}, nil},
		{"persons part missing", threadedComments, "", []string{"Keep it short", "Agreed & done"}, nil},
		{"persons part is not XML", threadedComments, "<personList><unclosed>", []string{"Keep it short", "Agreed & done"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			segs, err := XLSX{}.Parse(threadedWorkbook(t, tc.threaded, tc.persons))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			want := map[string][]string{"Sheet1!A1": tc.a1, "Sheet1!B1": tc.b1, "Sheet1!C1": {"Cy: A plain note"}}
			if got := notesByKey(segs); !reflect.DeepEqual(got, want) {
				t.Errorf("notes = %q, want %q", got, want)
			}
		})
	}
}

// A threaded comments part that cannot be read leaves the plain comments.
func TestXLSXCells_UnreadableThreadedCommentsKeepPlainOnes(t *testing.T) {
	for name, threaded := range map[string]string{"missing": "", "not XML": "<ThreadedComments><unclosed>"} {
		t.Run(name, func(t *testing.T) {
			segs, err := XLSX{}.Parse(threadedWorkbook(t, threaded, threadedPersons))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := notesByKey(segs)["Sheet1!A1"]; len(got) != 1 || !strings.Contains(got[0], "Keep it short") {
				t.Errorf("A1 notes = %q, want the plain comment", got)
			}
		})
	}
}

// Roots that share an id take the replies once, and a cell keeps at most
// the note cap, so a part built to multiply notes costs no more than that.
func TestXLSXCells_ThreadedCommentsCannotMultiply(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><ThreadedComments xmlns="http://schemas.microsoft.com/office/spreadsheetml/2018/threadedcomments">`)
	for i := 0; i < 3; i++ {
		b.WriteString(`<threadedComment ref="A1" personId="{P1}" id="{T1}"><text>Root</text></threadedComment>`)
	}
	for i := 0; i < 3; i++ {
		b.WriteString(`<threadedComment ref="A1" personId="{P2}" id="{R}" parentId="{T1}"><text>Reply</text></threadedComment>`)
	}
	for i := 0; i < MaxNotes*2; i++ {
		b.WriteString(`<threadedComment ref="B1" personId="{P1}" id="{X` + strings.Repeat("x", i) + `}"><text>Many</text></threadedComment>`)
	}
	b.WriteString(`</ThreadedComments>`)
	segs, err := XLSX{}.Parse(threadedWorkbook(t, b.String(), threadedPersons))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	notes := notesByKey(segs)
	want := []string{"Ann: Root", "Bo: Reply", "Bo: Reply", "Bo: Reply", "Ann: Root", "Ann: Root"}
	if !reflect.DeepEqual(notes["Sheet1!A1"], want) {
		t.Errorf("A1 notes = %q, want the replies under the first root only: %q", notes["Sheet1!A1"], want)
	}
	if n := len(notes["Sheet1!B1"]); n != MaxNotes {
		t.Errorf("B1 has %d notes, want %d", n, MaxNotes)
	}
}
