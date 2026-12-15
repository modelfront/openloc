package parser

import (
	"archive/zip"
	"encoding/xml"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Cell comments become notes of the segment of their cell, as "Author: text",
// or the text alone when the comment names no author. Excel keeps two kinds:
//   - plain comments (notes), which excelize reads;
//   - threaded comments, with replies and a resolved state, in a part of
//     their own, authors in the workbook's persons part. Beside each thread
//     Excel saves a plain comment with fallback text for older readers; the
//     thread replaces it. Replies follow the comment in file order; a
//     resolved thread is skipped.
//
// Comments are optional to the translation: a comment part that cannot be
// read gives no notes (or, for threads, leaves the plain fallback), never a
// failed parse. Every part read here is bounded by checkXLSX's size budget.

// xlsxComments reads the comments of one workbook, sheet by sheet.
type xlsxComments struct {
	f *excelize.File
	// pkg is nil when the package cannot be read; threads are then skipped.
	pkg *xlsxPackage
	// persons are the threaded comment authors by id, read on first use.
	persons map[string]string
}

func newXLSXComments(f *excelize.File, content []byte) *xlsxComments {
	pkg, err := readXLSXPackage(content)
	if err != nil {
		pkg = nil
	}
	return &xlsxComments{f: f, pkg: pkg}
}

// XLSXComment is one comment on a cell: a note, or one entry of a threaded
// comment. Author is "" when the file names nobody.
type XLSXComment struct {
	Author string
	Text   string
}

// note is the comment as a segment note: "Author: text", or the text alone.
func (c XLSXComment) note() string {
	if c.Author == "" {
		return c.Text
	}
	return c.Author + ": " + c.Text
}

// XLSXSheetComments returns the comments of sheet of the open workbook f,
// read from content, keyed by cell reference ("A1"): replies follow their
// comment, a resolved thread is left out, at most MaxNotes a cell. Use it
// inside WithXLSX.
func XLSXSheetComments(f *excelize.File, content []byte, sheet string) map[string][]XLSXComment {
	return newXLSXComments(f, content).sheetComments(sheet)
}

// sheetNotes returns sheet's comments as notes, keyed by cell reference ("A1").
func (c *xlsxComments) sheetNotes(sheet string) map[string][]string {
	comments := c.sheetComments(sheet)
	if comments == nil {
		return nil
	}
	notes := make(map[string][]string, len(comments))
	for cell, list := range comments {
		for _, cm := range list {
			notes[cell] = appendNotes(notes[cell], cm.note())
		}
	}
	return notes
}

// sheetComments returns sheet's plain comments and threads by cell; a cell
// with a thread drops the plain fallback Excel saves beside it.
func (c *xlsxComments) sheetComments(sheet string) map[string][]XLSXComment {
	comments := xlsxPlainComments(c.f, sheet)
	threads, covered, ok := c.threadComments(sheet)
	if !ok {
		return comments
	}
	if comments == nil {
		comments = map[string][]XLSXComment{}
	}
	for cell := range covered {
		delete(comments, cell)
	}
	for cell, list := range threads {
		comments[cell] = list
	}
	return comments
}

// xlsxPlainComments returns the plain comments of sheet by cell.
func xlsxPlainComments(f *excelize.File, sheet string) map[string][]XLSXComment {
	comments, err := f.GetComments(sheet)
	if err != nil || len(comments) == 0 {
		return nil
	}
	out := make(map[string][]XLSXComment, len(comments))
	for _, cm := range comments {
		cell := xlsxCommentCell(cm.Cell)
		if c, ok := xlsxPlainComment(cm); ok && len(out[cell]) < MaxNotes {
			out[cell] = append(out[cell], c)
		}
	}
	return out
}

// xlsxPlainComment reads one plain comment; ok is false when it has no text.
// Excel writes the author's name as the comment's first line ("Ann:"); it is
// dropped so the name is not repeated.
func xlsxPlainComment(cm excelize.Comment) (XLSXComment, bool) {
	var b strings.Builder
	b.WriteString(cm.Text)
	for _, run := range cm.Paragraph {
		b.WriteString(run.Text)
	}
	text := strings.TrimSpace(b.String())
	author := strings.TrimSpace(cm.Author)
	if author != "" {
		if rest, ok := strings.CutPrefix(text, author+":"); ok {
			text = strings.TrimSpace(rest)
		}
	}
	return XLSXComment{Author: author, Text: text}, text != ""
}

// xlsxCommentCell normalizes a comment's cell reference ("$a$1" → "A1").
func xlsxCommentCell(ref string) string {
	return strings.ToUpper(strings.ReplaceAll(ref, "$", ""))
}

// xlsxThreadedComment is one entry of a threaded comments part.
type xlsxThreadedComment struct {
	ref, id, parentID, personID string
	done                        bool
	text                        strings.Builder
}

// threadComments returns sheet's threaded comments by cell, and every cell
// that has a thread, resolved ones included, whose plain fallback is
// dropped. ok is false when the sheet has no threaded comments part that can
// be read.
func (c *xlsxComments) threadComments(sheet string) (comments map[string][]XLSXComment, covered map[string]bool, ok bool) {
	entries, ok := c.readThreads(sheet)
	if !ok {
		return nil, nil, false
	}
	persons := c.personNames()
	replies := map[string][]*xlsxThreadedComment{}
	for _, e := range entries {
		if e.parentID != "" {
			replies[e.parentID] = append(replies[e.parentID], e)
		}
	}
	comments, covered = map[string][]XLSXComment{}, map[string]bool{}
	// A root id the file repeats takes its replies once, with the first root:
	// ids are the file's to choose, and every root taking every reply would
	// multiply them.
	answered := map[string]bool{}
	for _, e := range entries {
		cell := xlsxCommentCell(e.ref)
		covered[cell] = true
		if e.parentID != "" || e.done {
			continue
		}
		thread := []*xlsxThreadedComment{e}
		if !answered[e.id] {
			answered[e.id] = true
			thread = append(thread, replies[e.id]...)
		}
		for _, entry := range thread {
			if len(comments[cell]) >= MaxNotes {
				break
			}
			if text := strings.TrimSpace(entry.text.String()); text != "" {
				comments[cell] = append(comments[cell], XLSXComment{Author: persons[entry.personID], Text: text})
			}
		}
	}
	return comments, covered, true
}

// readThreads reads the entries of sheet's threaded comments part, in file
// order.
func (c *xlsxComments) readThreads(sheet string) ([]*xlsxThreadedComment, bool) {
	if c.pkg == nil {
		return nil, false
	}
	var sheetPart string
	for _, s := range c.pkg.sheets {
		if s.name == sheet {
			sheetPart = s.part
		}
	}
	part, ok := c.related(sheetPart, "/threadedComment")
	if !ok {
		return nil, false
	}
	var (
		entries []*xlsxThreadedComment
		cur     *xlsxThreadedComment
		inText  bool
	)
	err := streamXMLTokens(part, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "threadedComment":
				cur = &xlsxThreadedComment{}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "ref":
						cur.ref = a.Value
					case "id":
						cur.id = a.Value
					case "parentId":
						cur.parentID = a.Value
					case "personId":
						cur.personID = a.Value
					case "done":
						cur.done = a.Value == "1" || a.Value == "true"
					}
				}
				entries = append(entries, cur)
			case "text":
				inText = cur != nil
			}
		case xml.CharData:
			if inText {
				cur.text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "text":
				inText = false
			case "threadedComment":
				cur, inText = nil, false
			}
		}
		return nil
	})
	return entries, err == nil
}

// personNames reads the threaded comment authors once. A missing or
// unreadable persons part gives no names.
func (c *xlsxComments) personNames() map[string]string {
	if c.persons != nil {
		return c.persons
	}
	c.persons = map[string]string{}
	part, ok := c.related(c.pkg.workbook, "/person")
	if !ok {
		return c.persons
	}
	names := map[string]string{}
	err := streamXML(part, func(el xml.StartElement) {
		if el.Name.Local != "person" {
			return
		}
		var id, name string
		for _, a := range el.Attr {
			switch a.Name.Local {
			case "id":
				id = a.Value
			case "displayName":
				name = strings.TrimSpace(a.Value)
			}
		}
		if id != "" && name != "" {
			names[id] = name
		}
	})
	if err == nil {
		c.persons = names
	}
	return c.persons
}

// related returns the part source's relationship of the type suffix typ
// points at, if both exist.
func (c *xlsxComments) related(source, typ string) (*zip.File, bool) {
	if source == "" {
		return nil, false
	}
	rels, err := readRelationships(c.pkg.parts, path.Join(path.Dir(source), "_rels", path.Base(source)+".rels"))
	if err != nil {
		return nil, false
	}
	target, ok := rels.byTypeSuffix(typ)
	if !ok {
		return nil, false
	}
	f, ok := c.pkg.parts[resolvePart(path.Dir(source), target)]
	return f, ok
}
