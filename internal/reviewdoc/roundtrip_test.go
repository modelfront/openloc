package reviewdoc

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"openloc/internal/parser"
)

// A file nobody edited reads back as exactly the stored targets: the
// re-import sees no change, tags and line breaks included.
func TestRoundTrip_UneditedFileChangesNothing(t *testing.T) {
	tbl, segs := sampleTable()
	doc := mustRead(t, mustWrite(t, tbl))

	if !doc.HasMeta || doc.Meta.JobID != 11 || doc.Meta.FileID != 22 || doc.Meta.TargetLanguage != "de" {
		t.Errorf("meta not read back: %+v (has %v)", doc.Meta, doc.HasMeta)
	}
	if doc.LastModifiedBy != "OpenLoc" {
		t.Errorf("lastModifiedBy = %q", doc.LastModifiedBy)
	}
	if len(doc.Rows) != 3 {
		t.Fatalf("rows = %d, want 3 (header row skipped)", len(doc.Rows))
	}
	if doc.Rows[2].Key != "para:3/a&b" || doc.Rows[1].Number != "1.1" {
		t.Errorf("row keys/numbers wrong: %+v", doc.Rows)
	}

	res := Match(doc, segs)
	if len(res.Rejected) != 0 {
		t.Fatalf("rejected %+v", res.Rejected)
	}
	want := []Update{
		{Key: "u1", Target: "Hallo Welt"},
		{Key: "u2", Target: segs[1].Target, TargetRich: segs[1].TargetRich},
		{Key: "para:3/a&b", Target: "Tom & Jerry <tag>"},
	}
	if !reflect.DeepEqual(res.Updates, want) {
		t.Errorf("updates\n got %+v\nwant %+v", res.Updates, want)
	}
	// The exported comment comes back; the import skips it as a duplicate.
	if len(res.Notes) != 1 || res.Notes[0].Author != "Bob" || res.Notes[0].Text != "Brand name, keep it." {
		t.Errorf("notes = %+v", res.Notes)
	}
}

// The file opens in Word with Track Changes on, tags locked, keys hidden in
// content controls.
func TestWrite_FileShape(t *testing.T) {
	tbl, _ := sampleTable()
	docx := mustWrite(t, tbl)
	if s := part(t, docx, "word/settings.xml"); !strings.Contains(s, "<w:trackRevisions/>") {
		t.Error("Track Changes is not on")
	}
	doc := part(t, docx, "word/document.xml")
	for _, want := range []string{
		`<w:tag w:val="openloc-seg:para:3/a&amp;b"/>`,
		`<w:tag w:val="openloc-tag"/><w:lock w:val="sdtContentLocked"/>`,
		`<w:t xml:space="preserve">&lt;1&gt;</w:t>`,
		`<w:tblHeader/>`,
		"Locked (not imported)",
		`<w:commentReference w:id="0"/>`,
		`<w:t xml:space="preserve">Match</w:t>`,
		`<w:t xml:space="preserve">MT, edited</w:t>`,
		`<w:t xml:space="preserve">101%</w:t>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("document.xml lacks %q", want)
		}
	}
	if c := part(t, docx, "word/comments.xml"); !strings.Contains(c, `w:author="Bob"`) {
		t.Error("existing comment not written as a Word comment")
	}
}

// Word's tracked changes: the accepted view keeps insertions and moves in,
// deletions out.
func TestRead_AcceptedViewOfTrackedChanges(t *testing.T) {
	tbl, segs := sampleTable()
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			old := `<w:r><w:t xml:space="preserve">Hallo Welt</w:t></w:r>`
			if !strings.Contains(s, old) {
				t.Fatal("fixture drifted")
			}
			edited := `<w:del w:id="90" w:author="Anna"><w:r><w:delText>Hallo</w:delText></w:r></w:del>` +
				`<w:ins w:id="91" w:author="Anna"><w:r><w:t>Guten Tag</w:t></w:r></w:ins>` +
				`<w:moveFrom w:id="92"><w:r><w:t>gone</w:t></w:r></w:moveFrom>` +
				`<w:r><w:t xml:space="preserve"> Welt</w:t></w:r>` +
				`<w:moveTo w:id="93"><w:r><w:t>!</w:t></w:r></w:moveTo>`
			return strp(strings.Replace(s, old, edited, 1))
		},
	})
	res := Match(mustRead(t, docx), segs)
	if res.Updates[0].Target != "Guten Tag Welt!" {
		t.Errorf("accepted view = %q, want %q", res.Updates[0].Target, "Guten Tag Welt!")
	}
}

// A reviewer who edits with Track Changes off is read the same way.
func TestRead_EditWithoutTracking(t *testing.T) {
	tbl, segs := sampleTable()
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			return strp(strings.Replace(s, `>Speichern<`, `>Sichern<`, 1))
		},
	})
	res := Match(mustRead(t, docx), segs)
	u := res.Updates[1]
	if u.TargetRich != `Jetzt <g id="1" ctype="bold">Sichern</g> klicken<x id="2" ctype="lb"/>` || u.Target != "Jetzt Sichern klicken\n" {
		t.Errorf("update = %+v", u)
	}
}

// A deleted tag rejects the row; the others still import.
func TestMatch_BrokenTagRejectsRow(t *testing.T) {
	tbl, segs := sampleTable()
	closing := regexp.MustCompile(`<w:sdt><w:sdtPr><w:alias w:val="Tag"/><w:tag w:val="openloc-tag"/><w:lock w:val="sdtContentLocked"/></w:sdtPr><w:sdtContent><w:r><w:rPr><w:rStyle w:val="OpenLocTag"/></w:rPr><w:t xml:space="preserve">&lt;/1&gt;</w:t></w:r></w:sdtContent></w:sdt>`)
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			if !closing.MatchString(s) {
				t.Fatal("fixture drifted")
			}
			return strp(closing.ReplaceAllString(s, ""))
		},
	})
	res := Match(mustRead(t, docx), segs)
	if len(res.Rejected) != 1 || res.Rejected[0] != (Reject{Key: "u2", Number: "1.1", Reason: RejectTags}) {
		t.Errorf("rejected = %+v", res.Rejected)
	}
	if len(res.Updates) != 2 {
		t.Errorf("the other rows must still import, got %+v", res.Updates)
	}
}

// Google Docs and LibreOffice may drop content controls: the labels stay as
// text and the row matches by its number while its source is unchanged.
func TestMatch_FlattenedControlsFallBackToNumber(t *testing.T) {
	tbl, segs := sampleTable()
	sdtOpen := regexp.MustCompile(`<w:sdt><w:sdtPr>.*?</w:sdtPr><w:sdtContent>`)
	flatten := func(s string) *string {
		s = sdtOpen.ReplaceAllString(s, "")
		return strp(strings.ReplaceAll(s, `</w:sdtContent></w:sdt>`, ""))
	}
	res := Match(mustRead(t, rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{"word/document.xml": flatten})), segs)
	if len(res.Rejected) != 0 || len(res.Updates) != 3 || res.Updates[1].Key != "u2" || res.Updates[1].TargetRich != segs[1].TargetRich {
		t.Errorf("flattened file: updates %+v, rejected %+v", res.Updates, res.Rejected)
	}

	// A number no segment has: the split was joined back since the export.
	segs[1].Number = "3"
	res = Match(mustRead(t, rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{"word/document.xml": flatten})), segs)
	if len(res.Rejected) != 1 || res.Rejected[0] != (Reject{Number: "1.1", Reason: RejectUnknownRow}) {
		t.Errorf("rejected = %+v, want row 1.1 unknown", res.Rejected)
	}
	segs[1].Number = "1.1"

	// The segment's source changed since export: the number is not enough.
	segs[0].SourceRich = "Hello there"
	res = Match(mustRead(t, rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{"word/document.xml": flatten})), segs)
	if len(res.Rejected) != 1 || res.Rejected[0] != (Reject{Number: "1", Reason: RejectSourceChanged}) {
		t.Errorf("rejected = %+v", res.Rejected)
	}
}

// Rows the reviewer deleted are simply absent; a copied row is rejected.
func TestMatch_DeletedAndDuplicatedRows(t *testing.T) {
	tbl, segs := sampleTable()
	tbl.Rows = []Row{tbl.Rows[1], tbl.Rows[1]}
	res := Match(mustRead(t, mustWrite(t, tbl)), segs)
	if len(res.Updates) != 1 || res.Updates[0].Key != "u2" {
		t.Errorf("updates = %+v", res.Updates)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Reason != RejectDuplicate {
		t.Errorf("rejected = %+v", res.Rejected)
	}
}

// Comment-column text and Word comments both become notes on their row.
func TestRead_Comments(t *testing.T) {
	tbl, segs := sampleTable()
	tbl.Rows[2].Comments = nil
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string {
			// The first row's empty Comment cell gets text in two paragraphs,
			// and a Word comment is anchored in its target.
			s = strings.Replace(s, `<w:p/></w:tc>`, `<w:p><w:r><w:t>Too formal.</w:t></w:r></w:p><w:p><w:r><w:t>Use du.</w:t></w:r></w:p></w:tc>`, 1)
			s = strings.Replace(s, `<w:r><w:t xml:space="preserve">Hallo Welt</w:t></w:r>`,
				`<w:commentRangeStart w:id="7"/><w:r><w:t xml:space="preserve">Hallo Welt</w:t></w:r><w:commentRangeEnd w:id="7"/><w:r><w:commentReference w:id="7"/></w:r>`, 1)
			return strp(s)
		},
		"word/comments.xml": func(string) *string {
			return strp(`<w:comments xmlns:w="` + nsW + `"><w:comment w:id="7" w:author="Anna Reviewer"><w:p><w:r><w:t>Check the</w:t></w:r></w:p><w:p><w:r><w:t>greeting</w:t></w:r></w:p></w:comment></w:comments>`)
		},
	})
	res := Match(mustRead(t, docx), segs)
	want := []Note{
		{Key: "u1", Text: "Too formal. Use du."},
		{Key: "u1", Author: "Anna Reviewer", Text: "Check the\ngreeting"},
	}
	if !reflect.DeepEqual(res.Notes, want) {
		t.Errorf("notes\n got %+v\nwant %+v", res.Notes, want)
	}
}

// An editor that drops the custom properties leaves no meta; the rows still
// read.
func TestRead_WithoutCustomProperties(t *testing.T) {
	tbl, _ := sampleTable()
	docx := rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"docProps/custom.xml": func(string) *string { return nil },
	})
	doc := mustRead(t, docx)
	if doc.HasMeta || len(doc.Rows) != 3 {
		t.Errorf("has meta %v, rows %d", doc.HasMeta, len(doc.Rows))
	}
	// The heading still names the language the file was exported for.
	if doc.HeaderTargetLanguage != "de" {
		t.Errorf("header target language %q, want de", doc.HeaderTargetLanguage)
	}
}

// Only a language code counts: a file name with an arrow in the title does not.
func TestHeaderLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"en → fr, exported 2026-11-13 10:00 UTC":    "fr",
		"en → pt-BR, exported 2026-11-13 10:00 UTC": "pt-BR",
		"Review: a → b notes.docx":                  "",
		"no arrow here":                             "",
		"Review: Brochure EN → DE, v2.docx":         "",
		"Review: EN → DE, exported draft.docx":      "",
	} {
		if got := headerLanguage(in); got != want {
			t.Errorf("headerLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRead_RefusesWhatIsNotAReviewFile(t *testing.T) {
	cases := map[string]struct {
		content []byte
		want    error
	}{
		"not a zip":           {[]byte("hello"), parser.ErrOOXMLMalformed},
		"password-protected":  {append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 512)...), parser.ErrOOXMLEncrypted},
		"docx without table":  {noTableDocx(t), ErrNotReviewFile},
		"broken document.xml": {brokenXMLDocx(t), parser.ErrOOXMLMalformed},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadDOCX(context.Background(), c.content); !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func noTableDocx(t *testing.T) []byte {
	tbl, _ := sampleTable()
	return rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(string) *string {
			return strp(`<w:document xmlns:w="` + nsW + `"><w:body><w:p><w:r><w:t>Just a letter</w:t></w:r></w:p></w:body></w:document>`)
		},
	})
}

func brokenXMLDocx(t *testing.T) []byte {
	tbl, _ := sampleTable()
	return rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
		"word/document.xml": func(s string) *string { return strp(s[:len(s)/2]) },
	})
}

// An untouched row returns the stored plain text even where it differs from
// the plain text the rich text gives, so the re-import never sees a change
// the reviewer did not make.
func TestMatch_UntouchedRowKeepsStoredPlainText(t *testing.T) {
	tbl, segs := sampleTable()
	segs[1].Target = "Jetzt Speichern klicken" // stored without the line break's "\n"
	res := Match(mustRead(t, mustWrite(t, tbl)), segs)
	if got := res.Updates[1].Target; got != "Jetzt Speichern klicken" {
		t.Errorf("untouched row target = %q, want the stored text", got)
	}
}
