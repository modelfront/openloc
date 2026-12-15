package parser

import (
	"errors"
	"strings"
)

// Slide comments are not translated, but Parse reads them into the notes of
// the segments they are about. PowerPoint writes two kinds, told apart by the
// namespace of the part's root element:
//   - modern comments (p188:cmLst): threaded, anchored to a shape or to the
//     slide, authors in authors.xml. A comment anchored to a shape is a note
//     of that shape's paragraphs and alt text, as "Author: text", its replies
//     after it in file order. A resolved thread is skipped.
//   - legacy comments (p:cmLst): a position on the slide and a text, authors
//     in commentAuthors.xml.
//
// A comment anchored to the slide, to a shape the slide does not have, or a
// legacy comment, is a note of every unit of the slide's own content (not
// its speaker notes), as "Slide comment (Author): text".
//
// Comments are optional to the translation: a comment or author part that is
// missing or malformed gives no notes or no names, never a failed parse. A
// part over the deck's budgets still stops it.

const (
	pptxRelComments       = "/comments"
	pptxRelCommentAuthors = "/commentAuthors"
	pptxRelAuthors        = "/authors"
	pptxNSModernComments  = "http://schemas.microsoft.com/office/powerpoint/2018/8/main"
)

// pptxShapeMarkers are the elements a modern comment's anchor names a shape
// with, by its cNvPr id.
var pptxShapeMarkers = map[string]bool{"spMk": true, "grpSpMk": true, "graphicFrameMk": true, "picMk": true, "cxnSpMk": true}

// pptxAuthors are comment author names by id, per kind of comment.
type pptxAuthors struct {
	legacy map[string]string
	modern map[string]string
}

// pptxComment is one comment thread: the comment, then its replies.
type pptxComment struct {
	// shapeID is the shape the comment is anchored to; "" is the slide.
	shapeID string
	entries []pptxCommentEntry
}

type pptxCommentEntry struct {
	author string
	text   string
}

// slideComments adds the comments of slide to the notes of units, the
// slide's own content, in file order.
func (c *pptxCollector) slideComments(slide string, units []*pptxUnit) error {
	if len(units) == 0 {
		return nil
	}
	parts, err := c.pkg.existingRelated(slide, pptxRelComments)
	if err != nil {
		return err
	}
	var comments []pptxComment
	for _, part := range parts {
		cms, err := c.readComments(part)
		if errors.Is(err, ErrPPTXTooLarge) {
			return err
		}
		if err != nil {
			continue
		}
		comments = append(comments, cms...)
	}
	attachPPTXComments(comments, units)
	return nil
}

// pptxCommentNotes are the notes of one comment and its place in file order.
type pptxCommentNotes struct {
	seq   int
	notes []string
}

// attachPPTXComments adds each comment to the notes of the units of its
// shape, or of every unit when it is about the slide or no unit has its
// shape. The comments are grouped once, per shape and for the whole slide,
// each group holding no more notes than one unit keeps (the slide's half of
// that, so a shape's own comments always fit), and every unit then
// merges its shape's group with the slide's in file order: the cost per unit
// is the note cap, however many comments the slide has.
func attachPPTXComments(comments []pptxComment, units []*pptxUnit) {
	shapes := map[string]bool{}
	for _, u := range units {
		if u.shapeID != "" {
			shapes[u.shapeID] = true
		}
	}
	byShape := map[string][]pptxCommentNotes{}
	var slide []pptxCommentNotes
	shapeCount := map[string]int{}
	slideCount := 0
	for seq, cm := range comments {
		slideWide := cm.shapeID == "" || !shapes[cm.shapeID]
		notes := pptxNotesOf(cm, slideWide)
		if len(notes) == 0 {
			continue
		}
		if slideWide {
			// Cut to the room left, so one long thread cannot crowd out the
			// shapes' own comments.
			if room := maxInheritedNotes - slideCount; room > 0 {
				notes = notes[:min(len(notes), room)]
				slide = append(slide, pptxCommentNotes{seq, notes})
				slideCount += len(notes)
			}
			continue
		}
		if shapeCount[cm.shapeID] < MaxNotes {
			byShape[cm.shapeID] = append(byShape[cm.shapeID], pptxCommentNotes{seq, notes})
			shapeCount[cm.shapeID] += len(notes)
		}
	}
	if len(slide) == 0 && len(byShape) == 0 {
		return
	}
	for _, u := range units {
		own, all := byShape[u.shapeID], slide
		for (len(own) > 0 || len(all) > 0) && len(u.notes) < MaxNotes {
			if len(all) == 0 || (len(own) > 0 && own[0].seq < all[0].seq) {
				u.notes = appendNotes(u.notes, own[0].notes...)
				own = own[1:]
				continue
			}
			u.notes = appendNotes(u.notes, all[0].notes...)
			all = all[1:]
		}
	}
}

// pptxNotesOf is what comment cm says, one note per entry: "Author: text",
// or "Slide comment (Author): text" for a comment about the whole slide.
func pptxNotesOf(cm pptxComment, slideWide bool) []string {
	var notes []string
	for _, e := range cm.entries {
		if e.text == "" {
			continue
		}
		switch {
		case slideWide && e.author != "":
			notes = append(notes, "Slide comment ("+e.author+"): "+e.text)
		case slideWide:
			notes = append(notes, "Slide comment: "+e.text)
		case e.author != "":
			notes = append(notes, e.author+": "+e.text)
		default:
			notes = append(notes, e.text)
		}
	}
	return notes
}

// readComments reads one comment part through the package's budgets and
// drops its DOM afterwards. A part that is no comment list has none.
func (c *pptxCollector) readComments(part string) ([]pptxComment, error) {
	doc, err := c.pkg.doc(part)
	if err != nil {
		return nil, err
	}
	defer c.pkg.drop(part)
	if doc.root.name != "cmLst" {
		return nil, nil
	}
	authors, err := c.commentAuthors()
	if err != nil {
		return nil, err
	}
	var out []pptxComment
	if pptxRootNamespace(doc) == pptxNSModernComments {
		for _, cm := range doc.root.childrenNamed("cm") {
			if cm.attr("status") == "resolved" {
				continue
			}
			thread := pptxComment{shapeID: pptxCommentShape(cm)}
			thread.entries = append(thread.entries, pptxCommentEntry{authors.modern[cm.attr("authorId")], pptxCommentBody(doc.src, xmlChild(cm, "txBody"))})
			for _, r := range xmlChild(cm, "replyLst").childrenNamed("reply") {
				thread.entries = append(thread.entries, pptxCommentEntry{authors.modern[r.attr("authorId")], pptxCommentBody(doc.src, xmlChild(r, "txBody"))})
			}
			out = append(out, thread)
		}
		return out, nil
	}
	for _, cm := range doc.root.childrenNamed("cm") {
		text := strings.TrimSpace(pptxRunText(doc.src, xmlChild(cm, "text")))
		out = append(out, pptxComment{entries: []pptxCommentEntry{{authors.legacy[cm.attr("authorId")], text}}})
	}
	return out, nil
}

// pptxCommentShape returns the id of the shape a modern comment is anchored
// to, or "" for the slide. The anchor lists (deMkLst, txMkLst) name the
// shape's enclosing groups first, so the last marker is the shape itself.
func pptxCommentShape(cm *xmlNode) string {
	var id string
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		for _, ch := range n.children {
			if pptxShapeMarkers[ch.name] && ch.attr("id") != "" {
				id = ch.attr("id")
			}
			walk(ch)
		}
	}
	for _, ch := range cm.children {
		if strings.HasSuffix(ch.name, "MkLst") {
			walk(ch)
		}
	}
	return id
}

// pptxCommentBody returns the plain text of a modern comment's text body,
// one line per paragraph.
func pptxCommentBody(src string, body *xmlNode) string {
	var lines []string
	for _, p := range body.childrenNamed("p") {
		var b strings.Builder
		for _, n := range p.children {
			switch n.name {
			case "r", "fld":
				b.WriteString(pptxRunText(src, xmlChild(n, "t")))
			case "br":
				b.WriteByte('\n')
			}
		}
		lines = append(lines, b.String())
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// commentAuthors reads the deck's comment author names once. A missing or
// malformed author part gives no names.
func (c *pptxCollector) commentAuthors() (*pptxAuthors, error) {
	if c.authors != nil {
		return c.authors, nil
	}
	a := &pptxAuthors{legacy: map[string]string{}, modern: map[string]string{}}
	pres, err := c.pkg.existingRelated("", pptxRelOfficeDocument)
	if err != nil {
		return nil, err
	}
	if len(pres) > 0 {
		for typ, names := range map[string]map[string]string{pptxRelCommentAuthors: a.legacy, pptxRelAuthors: a.modern} {
			parts, err := c.pkg.existingRelated(pres[0], typ)
			if err != nil {
				return nil, err
			}
			for _, part := range parts {
				if err := c.readAuthors(part, names); err != nil {
					return nil, err
				}
			}
		}
	}
	c.authors = a
	return a, nil
}

// readAuthors adds the id → name pairs of an author part to names. Only an
// error over the deck's budgets is returned.
func (c *pptxCollector) readAuthors(part string, names map[string]string) error {
	doc, err := c.pkg.doc(part)
	if errors.Is(err, ErrPPTXTooLarge) {
		return err
	}
	if err != nil {
		return nil
	}
	defer c.pkg.drop(part)
	for _, n := range doc.root.children {
		if id, name := n.attr("id"), strings.TrimSpace(n.attr("name")); id != "" && name != "" {
			names[id] = name
		}
	}
	return nil
}

// pptxRootNamespace returns the namespace URI of doc's root element.
func pptxRootNamespace(doc *xmlDoc) string {
	prefix := strings.TrimSuffix(elementPrefix(doc.root.startTag(doc.src)), ":")
	for _, a := range doc.root.attrs {
		if (prefix == "" && a.Name.Space == "" && a.Name.Local == "xmlns") || (prefix != "" && a.Name.Space == "xmlns" && a.Name.Local == prefix) {
			return a.Value
		}
	}
	return ""
}
