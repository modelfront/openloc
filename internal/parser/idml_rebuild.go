package parser

import (
	"slices"
	"strings"
)

// Export rebuilds a translated paragraph style range whole. Its paragraphs
// become a list of outputs, each placed in the element it belongs in: a
// character style range, a link, an XML element. The writer opens and
// closes those elements as the place changes, so text keeps the look of
// the run it came from and a chip keeps the look of its source run wherever
// the translator moved it.
//
// A character style range carries no id and may be written as often as the
// text needs. A link or an XML element has an id (Self) that must stay
// unique, so it is written once; text that would reopen it goes into the
// element around it. The designmap names every link source, so a link or an
// XML element whose chip the translation dropped is still written, empty.

// idmlOut is one output: text or a special character inside a Content
// element, or markup copied as it is (a Br, an object).
type idmlOut struct {
	ctx     *xmlNode
	text    string
	special string
	raw     string
	// open only makes ctx the open element, so it is written even when
	// nothing goes in it.
	open bool
}

// rebuild returns the style range's markup with its translations. raw
// returns an object's source markup with the translations of the style
// ranges inside it.
func (g *idmlGroup) rebuild(src string, raw func(*xmlNode) string) string {
	var outs []idmlOut
	for _, para := range g.paras {
		if para.unit == nil || !slices.Contains(para.has, true) {
			for _, it := range para.items {
				outs = append(outs, idmlItemOut(it, raw))
			}
		} else {
			outs = append(outs, para.outs(raw)...)
			for _, n := range para.wrappers() {
				outs = append(outs, idmlOut{ctx: n, open: true})
			}
		}
		if para.end != nil {
			outs = append(outs, idmlOut{ctx: para.end.parent, raw: src[para.end.node.outerStart:para.end.node.outerEnd]})
		}
	}
	w := &idmlWriter{src: src, opened: map[*xmlNode]bool{}}
	w.b.WriteString(g.node.startTag(src))
	w.headers(g.node)
	for _, o := range outs {
		w.write(o)
	}
	w.switchTo(g.node)
	w.flush()
	w.b.WriteString(g.node.endTag(src))
	return w.b.String()
}

// wrappers returns the links and XML elements the paragraph's items sit in,
// in source order.
func (para *idmlPara) wrappers() []*xmlNode {
	var out []*xmlNode
	seen := map[*xmlNode]bool{}
	for _, it := range para.items {
		for _, n := range idmlChain(it.parent) {
			if n.name != "CharacterStyleRange" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

func idmlItemOut(it idmlItem, raw func(*xmlNode) string) idmlOut {
	switch it.kind {
	case idmlText:
		return idmlOut{ctx: it.parent, text: it.text}
	case idmlLine:
		return idmlOut{ctx: it.parent, text: "\u2028"}
	case idmlSpecial:
		return idmlOut{ctx: it.parent, special: it.text}
	}
	return idmlOut{ctx: it.parent, raw: raw(it.node)}
}

// outs returns a translated paragraph's outputs. Text around and between
// sentences, and sentences without a translation, keep their source.
func (para *idmlPara) outs(raw func(*xmlNode) string) []idmlOut {
	p := para.unit.para
	var outs []idmlOut
	emitted := make([]bool, len(p.sentences))
	sourceText := func(piece, from, to int) {
		if from < to {
			outs = append(outs, idmlOut{ctx: p.pieces[piece].rPr, text: p.plain[from:to]})
		}
	}
	sourceElement := func(piece int) { outs = append(outs, idmlPieceOut(p.pieces[piece], raw)) }

	for _, s := range p.spans {
		piece := p.pieces[s.piece]
		if s.start == s.end {
			if k := p.sentenceAt(s); k >= 0 && para.has[k] {
				continue
			}
			sourceElement(s.piece)
			continue
		}
		cursor := s.start
		for k, sent := range p.sentences {
			a, b := max(s.start, sent.rng.Start), min(s.end, sent.rng.End)
			if a >= b {
				continue
			}
			if piece.kind == pptxText {
				sourceText(s.piece, cursor, a)
			}
			switch {
			case para.has[k]:
				if !emitted[k] {
					outs = append(outs, idmlTranslationOuts(p, para.trans[k], sent.chips, raw)...)
					emitted[k] = true
				}
			case piece.kind == pptxText:
				sourceText(s.piece, a, b)
			default:
				sourceElement(s.piece)
			}
			cursor = b
		}
		switch {
		case piece.kind == pptxText:
			sourceText(s.piece, cursor, s.end)
		case cursor == s.start:
			sourceElement(s.piece)
		}
	}
	return outs
}

func idmlPieceOut(piece pptxPiece, raw func(*xmlNode) string) idmlOut {
	switch piece.kind {
	case pptxBreak:
		return idmlOut{ctx: piece.rPr, text: "\u2028"}
	case pptxField:
		return idmlOut{ctx: piece.rPr, special: piece.text}
	}
	return idmlOut{ctx: piece.rPr, raw: raw(piece.node)}
}

// idmlTranslationOuts turns a translation into outputs. Text outside chips
// goes where the base text sits; text in <g id="N"> where chip N's text sat.
// <x id="N"/> writes chip N's special character or object, once. A line
// break chip that is not a source one, and "\n" in the text, become a forced
// line break. An object the translation dropped is written after it, so a
// table or an anchored frame is never lost.
func idmlTranslationOuts(p *pptxParagraph, tr string, chips []int, raw func(*xmlNode) string) []idmlOut {
	var outs []idmlOut
	stack := []*xmlNode{p.pieces[p.basePiece].rPr}
	current := func() *xmlNode { return stack[len(stack)-1] }
	used := map[int]bool{}
	text := func(s string) {
		for i, line := range strings.Split(s, "\n") {
			if i > 0 {
				outs = append(outs, idmlOut{ctx: current(), text: "\u2028"})
			}
			if line != "" {
				outs = append(outs, idmlOut{ctx: current(), text: line})
			}
		}
	}
	chipPiece := func(id int) (pptxPiece, bool) {
		if id < 1 || id > len(chips) {
			return pptxPiece{}, false
		}
		return p.pieces[chips[id-1]], true
	}
	for i := 0; i < len(tr); {
		if tr[i] != '<' {
			j := strings.IndexByte(tr[i:], '<')
			if j < 0 {
				j = len(tr) - i
			}
			text(tr[i : i+j])
			i += j
			continue
		}
		tag, next, ok := scanChipTag(tr, i)
		if !ok {
			text("<")
			i++
			continue
		}
		switch {
		case tag.closing:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case tag.name == "x":
			piece, ok := chipPiece(tag.id)
			switch {
			case tag.ctype == "lb" && !(ok && piece.kind == pptxBreak):
				text("\n")
			case ok && piece.kind != pptxText && !used[chips[tag.id-1]]:
				used[chips[tag.id-1]] = true
				o := idmlPieceOut(piece, raw)
				// A break goes where the text around it is. One that sits in the
				// link or cross-reference the text before it is in stays there:
				// leaving would close that element, which is written once, and
				// push the link's text after the break out of it.
				if piece.kind == pptxBreak && !idmlInOpenLink(outs, piece.rPr) {
					o.ctx = current()
				}
				outs = append(outs, o)
			}
		case tag.selfClosing:
		default:
			if piece, ok := chipPiece(tag.id); ok && piece.kind == pptxText {
				stack = append(stack, piece.rPr)
			} else {
				stack = append(stack, current())
			}
		}
		i = next
	}
	for _, c := range chips {
		if piece := p.pieces[c]; piece.kind == pptxOpaque && !used[c] {
			used[c] = true
			outs = append(outs, idmlPieceOut(piece, raw))
		}
	}
	return outs
}

// idmlInOpenLink says whether n is inside a link or cross-reference that the
// last output is in too.
func idmlInOpenLink(outs []idmlOut, n *xmlNode) bool {
	if len(outs) == 0 {
		return false
	}
	last := idmlChain(outs[len(outs)-1].ctx)
	for _, e := range idmlChain(n) {
		if (e.name == "HyperlinkTextSource" || e.name == "CrossReferenceSource") && slices.Contains(last, e) {
			return true
		}
	}
	return false
}

// idmlWriter writes outputs, opening and closing the elements they sit in.
type idmlWriter struct {
	b      strings.Builder
	src    string
	stack  []*xmlNode
	opened map[*xmlNode]bool
	// content is the Content element being written.
	content strings.Builder
}

func (w *idmlWriter) write(o idmlOut) {
	w.switchTo(o.ctx)
	switch {
	case o.open:
	case o.raw != "":
		w.flush()
		w.b.WriteString(o.raw)
	case o.special != "":
		w.content.WriteString(o.special)
	default:
		w.content.WriteString(pptxEscapeText(o.text))
	}
}

// switchTo makes ctx the open element. A link or XML element written before
// is not opened again; its text goes into the element around it.
func (w *idmlWriter) switchTo(ctx *xmlNode) {
	var target []*xmlNode
	for _, n := range idmlChain(ctx) {
		if n.name == "CharacterStyleRange" || !w.opened[n] || slices.Contains(w.stack, n) {
			target = append(target, n)
		}
	}
	k := 0
	for k < len(w.stack) && k < len(target) && w.stack[k] == target[k] {
		k++
	}
	if k == len(w.stack) && k == len(target) {
		return
	}
	w.flush()
	for i := len(w.stack) - 1; i >= k; i-- {
		w.b.WriteString(w.stack[i].endTag(w.src))
	}
	w.stack = w.stack[:k]
	for _, n := range target[k:] {
		w.b.WriteString(n.startTag(w.src))
		w.headers(n)
		w.opened[n] = true
		w.stack = append(w.stack, n)
	}
}

// headers writes the properties and XML attributes of an element, which
// come before its content.
func (w *idmlWriter) headers(n *xmlNode) {
	for _, c := range n.children {
		if c.name == "Properties" || c.name == "XMLAttribute" {
			w.b.WriteString(w.src[c.outerStart:c.outerEnd])
		}
	}
}

func (w *idmlWriter) flush() {
	if w.content.Len() == 0 {
		return
	}
	w.b.WriteString("<Content>" + w.content.String() + "</Content>")
	w.content.Reset()
}
