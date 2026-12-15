package parser

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	pt "openloc/internal/parser/pptxtest"
)

// Slide comments become notes of the segments they are about: a comment
// anchored to a shape goes to that shape's text and alt text; a comment on
// the slide, on a shape the slide does not have, or a legacy comment, which
// has no anchor, goes to all of the slide's own text (not its speaker notes).

const (
	authorAnn = "{11111111-1111-1111-1111-111111111111}"
	authorBo  = "{22222222-2222-2222-2222-222222222222}"
)

func commentedDeck() pt.Deck {
	modern := pt.ModernComments(
		pt.ModernComment("{C1}", authorAnn, 3, "", "Use the Q3 figure", pt.Reply("{R1}", authorBo, "Done")),
		pt.ModernComment("{C2}", authorBo, 3, "resolved", "Old remark"),
		pt.ModernComment("{C3}", authorAnn, 0, "", "Check fonts\nand colors"),
		pt.ModernComment("{C4}", "{unknown}", 99, "", "Shape is gone"),
		// A table is anchored by its graphic frame.
		strings.Replace(pt.ModernComment("{C5}", authorBo, 7, "", "Cell note"), "ac:spMk", "ac:graphicFrameMk", 1),
	)
	return pt.Deck{
		Authors:        pt.ModernAuthors([]string{authorAnn, authorBo}, "Ann", "Bo"),
		CommentAuthors: pt.LegacyAuthors("Cy"),
		Slides: []pt.Slide{
			{
				Shapes: pt.Placeholder(2, "title", pt.P(pt.R("", "Quarterly results"))) +
					pt.WithAlt(pt.TextBox(3, pt.P(pt.R("", "Revenue grew.")), pt.P(pt.R("", "Costs fell."))), "Revenue chart") +
					pt.TextBox(4, pt.P(pt.R("", "Thanks"))) +
					pt.Table(7, []string{pt.P(pt.R("", "Cell"))}),
				Notes:    pt.P(pt.R("", "Speaker notes")),
				Comments: []pt.CommentPart{{Modern: true, XML: modern}},
			},
			{
				Shapes: pt.TextBox(2, pt.P(pt.R("", "Second slide"))),
				Comments: []pt.CommentPart{{XML: pt.LegacyComments(
					pt.LegacyComment(0, 1, "Legacy remark"),
					pt.LegacyComment(5, 2, "Who wrote this"),
				)}},
			},
			{Shapes: pt.TextBox(2, pt.P(pt.R("", "No comments")))},
		},
	}
}

type pptxNotesRow struct {
	text  string
	notes []string
}

func pptxNotes(segs []Segment) []pptxNotesRow {
	var out []pptxNotesRow
	for _, s := range segs {
		out = append(out, pptxNotesRow{s.Text, s.Notes})
	}
	return out
}

func TestPPTXParse_CommentsBecomeNotes(t *testing.T) {
	slide1 := []string{"Slide comment (Ann): Check fonts\nand colors", "Slide comment: Shape is gone"}
	shape3 := []string{"Ann: Use the Q3 figure", "Bo: Done", slide1[0], slide1[1]}
	want := []pptxNotesRow{
		{"Quarterly results", slide1},
		{"Revenue grew.", shape3},
		{"Costs fell.", shape3},
		{"Revenue chart", shape3},
		{"Thanks", slide1},
		{"Cell", append(append([]string{}, slide1...), "Bo: Cell note")},
		{"Speaker notes", nil},
		{"Second slide", []string{"Slide comment (Cy): Legacy remark", "Slide comment: Who wrote this"}},
		{"No comments", nil},
	}
	if got := pptxNotes(pptxSegments(t, commentedDeck())); !reflect.DeepEqual(got, want) {
		t.Errorf("notes:\n got %q\nwant %q", got, want)
	}
}

// Every sentence of a commented paragraph carries the comment.
func TestPPTXParse_CommentOnEverySentence(t *testing.T) {
	deck := pt.Deck{Slides: []pt.Slide{{
		Shapes:   pt.TextBox(2, pt.P(pt.R("", "One sentence. Another one."))),
		Comments: []pt.CommentPart{{Modern: true, XML: pt.ModernComments(pt.ModernComment("{C1}", authorAnn, 2, "", "Both"))}},
	}}}
	segs := pptxSegments(t, deck)
	if len(segs) != 2 {
		t.Fatalf("segments = %q, want two sentences", pptxTexts(segs))
	}
	for _, s := range segs {
		if !reflect.DeepEqual(s.Notes, []string{"Both"}) {
			t.Errorf("%q notes = %q", s.Text, s.Notes)
		}
	}
}

// Comments are optional to the translation: a broken or missing comment or
// author part costs the notes it would give, never the file.
func TestPPTXParse_BrokenCommentPartsAreSkipped(t *testing.T) {
	good := pt.ModernComments(pt.ModernComment("{C1}", authorAnn, 2, "", "Kept"))
	deck := pt.Deck{
		Authors: pt.ModernAuthors([]string{authorAnn}, "Ann"),
		Slides: []pt.Slide{{
			Shapes: pt.TextBox(2, pt.P(pt.R("", "Hello"))),
			Comments: []pt.CommentPart{
				{Modern: true, XML: `<p188:cmLst><unclosed>`},
				{Modern: true, XML: good},
				{XML: pt.LegacyComments(pt.LegacyComment(0, 1, "Missing"))},
			},
		}},
	}
	content := withoutPart(t, pt.Build(deck), "ppt/comments/comment1_3.xml")
	cases := []struct {
		name    string
		content []byte
		want    []string
	}{
		{"malformed and missing comment parts", content, []string{"Ann: Kept"}},
		{"authors part is not XML", replacePart(t, content, "ppt/authors.xml", "<p188:authorLst>"), []string{"Kept"}},
		{"authors part missing", withoutPart(t, content, "ppt/authors.xml"), []string{"Kept"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			segs, err := PPTX{}.Parse(tc.content)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := segs[0].Notes; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("notes = %q, want %q", got, tc.want)
			}
		})
	}
}

// replacePart swaps the body of one part of a zip.
func replacePart(t *testing.T, content []byte, name, body string) []byte {
	t.Helper()
	if !hasPart(t, content, name) {
		t.Fatalf("no part %s", name)
	}
	return rewriteZip(t, content, func(w *zip.Writer, f *zip.File) bool {
		if f.Name != name {
			return false
		}
		writeZipEntry(t, w, name, body)
		return true
	})
}

// A comment part counts against the deck's budgets like any part it reads,
// so a huge one stops the parse. Export does not read comments at all.
func TestPPTXParse_HugeCommentPart(t *testing.T) {
	deck := commentedDeck()
	part := "ppt/comments/modernComment_1_1.xml"
	cases := []struct {
		name    string
		content []byte
	}{
		{"declared size over the cap", withDeclaredSizes(t, pt.Build(deck), map[string]uint64{part: maxPPTXUnzipped + 1})},
		{"elements past the element budget", replacePart(t, pt.Build(deck), part,
			pt.ModernComments(strings.Repeat("<p188:x/>", maxPPTXElements+1)))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := (PPTX{}).Parse(tc.content); !errors.Is(err, ErrPPTXTooLarge) {
				t.Fatalf("parse err = %v, want ErrPPTXTooLarge", err)
			}
			if _, err := (PPTX{}).Reconstruct(tc.content, nil); err != nil {
				t.Fatalf("export read the comments: %v", err)
			}
		})
	}
}

// Export copies comment parts as they are, translated or not.
func TestPPTXReconstruct_KeepsComments(t *testing.T) {
	content := pt.Build(commentedDeck())
	segs, err := PPTX{}.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	thanks := pptxSegment(t, segs, "Thanks")
	out := pptxExport(t, content, map[string]string{thanks.Key: "Merci"})
	before, after := zipEntries(t, content), zipEntries(t, out)
	for _, name := range []string{"ppt/comments/modernComment_1_1.xml", "ppt/comments/comment2_1.xml", "ppt/authors.xml", "ppt/commentAuthors.xml", "ppt/slides/_rels/slide1.xml.rels"} {
		if !bytes.Equal(before[name], after[name]) {
			t.Errorf("%s changed", name)
		}
	}
	again, err := PPTX{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := pptxSegment(t, again, "Merci").Notes; !reflect.DeepEqual(got, thanks.Notes) {
		t.Errorf("notes after export = %q, want %q", got, thanks.Notes)
	}
}

// Many slide comments cost each unit at most half the note cap, so a
// shape's own comment, even one written after them, still fits.
func TestPPTXParse_CommentsAreCappedPerUnit(t *testing.T) {
	var legacy []string
	for i := 0; i < MaxNotes*3; i++ {
		legacy = append(legacy, pt.LegacyComment(0, i+1, "Remark"))
	}
	var shapes string
	for i := 0; i < 5; i++ {
		shapes += pt.TextBox(2+i, pt.P(pt.R("", fmt.Sprintf("Line %d", i))))
	}
	deck := pt.Deck{
		Authors:        pt.ModernAuthors([]string{authorAnn}, "Ann"),
		CommentAuthors: pt.LegacyAuthors("Cy"),
		Slides: []pt.Slide{{Shapes: shapes, Comments: []pt.CommentPart{
			{XML: pt.LegacyComments(legacy...)},
			{Modern: true, XML: pt.ModernComments(pt.ModernComment("{C1}", authorAnn, 2, "", "On the first line"))},
		}}},
	}
	for _, row := range pptxNotes(pptxSegments(t, deck)) {
		want := maxInheritedNotes
		if row.text == "Line 0" {
			want++
		}
		if len(row.notes) != want {
			t.Errorf("%q: %d notes, want %d", row.text, len(row.notes), want)
		}
		if row.text == "Line 0" && row.notes[len(row.notes)-1] != "Ann: On the first line" {
			t.Errorf("Line 0: last note %q, want the shape's own comment", row.notes[len(row.notes)-1])
		}
	}
}

// One slide comment thread with more replies than the slide's half of the
// cap is cut to it, so a shape's own comment written after it still fits.
func TestPPTXParse_LongSlideThreadLeavesRoomForTheShape(t *testing.T) {
	var replies []string
	for i := 0; i < MaxNotes; i++ {
		replies = append(replies, pt.Reply(fmt.Sprintf("{R%d}", i), authorAnn, "Reply"))
	}
	deck := pt.Deck{
		Authors: pt.ModernAuthors([]string{authorAnn}, "Ann"),
		Slides: []pt.Slide{{
			Shapes: pt.TextBox(2, pt.P(pt.R("", "Title"))),
			Comments: []pt.CommentPart{{Modern: true, XML: pt.ModernComments(
				pt.ModernComment("{C1}", authorAnn, 0, "", "Whole slide", replies...),
				pt.ModernComment("{C2}", authorAnn, 2, "", "On the title"),
			)}},
		}},
	}
	rows := pptxNotes(pptxSegments(t, deck))
	if len(rows) != 1 || len(rows[0].notes) != maxInheritedNotes+1 || rows[0].notes[maxInheritedNotes] != "Ann: On the title" {
		t.Errorf("notes %q, want %d of the slide thread and the title's own comment", rows[0].notes, maxInheritedNotes)
	}
}
