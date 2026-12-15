package pptxtest

import (
	"fmt"
	"strings"
)

// Comments. PowerPoint writes two kinds: legacy comments (p:cmLst, one part
// per slide, authors in commentAuthors.xml) and modern ones (p188:cmLst,
// threaded, anchored to a shape or the slide, authors in authors.xml). Both
// are opt-in: a deck without them builds exactly as before.

// NSP188 is the namespace of modern comments and their authors.
const NSP188 = "http://schemas.microsoft.com/office/powerpoint/2018/8/main"

const (
	nsAC = "http://schemas.microsoft.com/office/drawing/2013/main/command"
	nsPC = "http://schemas.microsoft.com/office/powerpoint/2013/main/command"

	modernCommentsRelType = "http://schemas.microsoft.com/office/2018/10/relationships/comments"
	modernAuthorsRelType  = "http://schemas.microsoft.com/office/2018/10/relationships/authors"
)

// Presentation relationship ids of the author parts, below the slides' rId10+.
const (
	commentAuthorsRelID = "rId8"
	authorsRelID        = "rId9"
)

// CommentPart is one comment part of a slide. XML is the whole part, as
// LegacyComments or ModernComments write it, or anything a test needs.
type CommentPart struct {
	Modern bool
	XML    string
}

// LegacyComments is a legacy comment part holding the given p:cm elements.
func LegacyComments(cms ...string) string {
	return xmlHeader + `<p:cmLst ` + nsDecl + `>` + strings.Join(cms, "") + `</p:cmLst>`
}

// LegacyComment is a legacy comment by the author with the given id.
func LegacyComment(authorID, idx int, text string) string {
	return fmt.Sprintf(`<p:cm authorId="%d" dt="2026-01-01T00:00:00.000" idx="%d"><p:pos x="10" y="10"/><p:text>%s</p:text></p:cm>`, authorID, idx, Esc(text))
}

// LegacyAuthors is a commentAuthors part; author i has id i.
func LegacyAuthors(names ...string) string {
	var b strings.Builder
	for i, n := range names {
		fmt.Fprintf(&b, `<p:cmAuthor id="%d" name="%s" initials="X" lastIdx="1" clrIdx="%d"/>`, i, EscAttr(n), i)
	}
	return xmlHeader + `<p:cmAuthorLst ` + nsDecl + `>` + b.String() + `</p:cmAuthorLst>`
}

// ModernComments is a modern comment part holding the given p188:cm elements.
func ModernComments(cms ...string) string {
	return xmlHeader + `<p188:cmLst xmlns:a="` + NSA + `" xmlns:r="` + NSR + `" xmlns:p188="` + NSP188 + `">` +
		strings.Join(cms, "") + `</p188:cmLst>`
}

// ModernComment is a modern comment. shapeID 0 anchors it to the slide;
// status is "" or "resolved"; replies are Reply elements.
func ModernComment(id, authorID string, shapeID int, status, text string, replies ...string) string {
	attrs := fmt.Sprintf(`id="%s" authorId="%s" created="2026-01-01T00:00:00.000"`, id, authorID)
	if status != "" {
		attrs += ` status="` + status + `"`
	}
	anchor := `<pc:sldMkLst xmlns:pc="` + nsPC + `"><pc:docMk/><pc:sldMk cId="0" sldId="256"/></pc:sldMkLst>`
	if shapeID != 0 {
		anchor = fmt.Sprintf(`<ac:deMkLst xmlns:ac="%s"><pc:docMk xmlns:pc="%s"/><pc:sldMk xmlns:pc="%s" cId="0" sldId="256"/><ac:spMk id="%d" creationId="{00000000-0000-0000-0000-000000000000}"/></ac:deMkLst>`, nsAC, nsPC, nsPC, shapeID)
	}
	var rl string
	if len(replies) > 0 {
		rl = `<p188:replyLst>` + strings.Join(replies, "") + `</p188:replyLst>`
	}
	return `<p188:cm ` + attrs + `>` + anchor + `<p188:pos x="10" y="10"/>` + rl + commentBody(text) + `</p188:cm>`
}

// Reply is a reply to a modern comment.
func Reply(id, authorID, text string) string {
	return fmt.Sprintf(`<p188:reply id="%s" authorId="%s" created="2026-01-01T00:00:00.000">`, id, authorID) + commentBody(text) + `</p188:reply>`
}

// commentBody is a modern comment's text body; each line is a paragraph.
func commentBody(text string) string {
	var paras []string
	for _, line := range strings.Split(text, "\n") {
		paras = append(paras, P(R("", line)))
	}
	return txBody("p188", paras)
}

// ModernAuthors is an authors part; author ids[i] is named names[i].
func ModernAuthors(ids []string, names ...string) string {
	var b strings.Builder
	for i, id := range ids {
		fmt.Fprintf(&b, `<p188:author id="%s" name="%s" initials="X" userId="u%d" providerId="None"/>`, id, EscAttr(names[i]), i)
	}
	return xmlHeader + `<p188:authorLst xmlns:a="` + NSA + `" xmlns:r="` + NSR + `" xmlns:p188="` + NSP188 + `">` + b.String() + `</p188:authorLst>`
}

// commentParts returns slide n's comment parts and their relationships, and
// adds their content types.
func (s Slide) commentParts(n int, ct *strings.Builder) (rels []string, parts []part) {
	for i, c := range s.Comments {
		rid := fmt.Sprintf("rId%d", 9+i)
		if c.Modern {
			name := fmt.Sprintf("modernComment_%d_%d.xml", n, i+1)
			rels = append(rels, `<Relationship Id="`+rid+`" Type="`+modernCommentsRelType+`" Target="../comments/`+name+`"/>`)
			ct.WriteString(override("/ppt/comments/"+name, "application/vnd.ms-powerpoint.comments+xml"))
			parts = append(parts, part{"ppt/comments/" + name, c.XML})
			continue
		}
		name := fmt.Sprintf("comment%d_%d.xml", n, i+1)
		rels = append(rels, rel(rid, "comments", "../comments/"+name))
		ct.WriteString(override("/ppt/comments/"+name, "application/vnd.openxmlformats-officedocument.presentationml.comments+xml"))
		parts = append(parts, part{"ppt/comments/" + name, c.XML})
	}
	return rels, parts
}

// authorParts returns the deck's comment author parts and their
// presentation relationships, and adds their content types.
func (d Deck) authorParts(ct *strings.Builder) (rels []string, parts []part) {
	if d.CommentAuthors != "" {
		rels = append(rels, rel(commentAuthorsRelID, "commentAuthors", "commentAuthors.xml"))
		ct.WriteString(override("/ppt/commentAuthors.xml", "application/vnd.openxmlformats-officedocument.presentationml.commentAuthors+xml"))
		parts = append(parts, part{"ppt/commentAuthors.xml", d.CommentAuthors})
	}
	if d.Authors != "" {
		rels = append(rels, `<Relationship Id="`+authorsRelID+`" Type="`+modernAuthorsRelType+`" Target="authors.xml"/>`)
		ct.WriteString(override("/ppt/authors.xml", "application/vnd.ms-powerpoint.authors+xml"))
		parts = append(parts, part{"ppt/authors.xml", d.Authors})
	}
	return rels, parts
}
