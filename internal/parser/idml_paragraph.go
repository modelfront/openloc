package parser

import (
	"fmt"
	"sort"
	"strings"

	"openloc/internal/segmentation"
)

// In a story, a paragraph style range (ParagraphStyleRange) holds character
// style ranges (CharacterStyleRange), which hold the text (Content), the
// paragraph ends (Br) and inline objects: links, tables, footnotes,
// anchored frames. A paragraph ends at each Br, so one style range holds
// one or more paragraphs, and one character style range can span two.
//
// Each paragraph becomes a run paragraph like a PowerPoint one: text in the
// most common look is the base, text that looks different becomes a <g>
// chip, and a forced line break (U+2028), a special character (a processing
// instruction such as <?ACE 18?>, the page number) and an inline object
// become <x> chips. Export rebuilds the whole style range (idml_rebuild.go).

// idmlNoiseAttrs are character attributes a translator need not see: the
// language, and kerning and tracking, which fit the source text to its frame.
var idmlNoiseAttrs = map[string]bool{
	"AppliedLanguage": true,
	"KerningMethod":   true,
	"KerningValue":    true,
	"Tracking":        true,
}

// idmlItemKind is what one item of a style range is.
type idmlItemKind int

const (
	idmlText    idmlItemKind = iota // text of a Content element
	idmlLine                        // U+2028 in a Content element
	idmlSpecial                     // a processing instruction in a Content element
	idmlObject                      // any other element, copied as it is
	idmlParaEnd                     // Br
)

// idmlItem is one piece of a style range in source order. parent is the
// element the item sits in: a character style range, a link, an XML element.
type idmlItem struct {
	kind   idmlItemKind
	node   *xmlNode
	parent *xmlNode
	// text is the decoded text of a text item, or the markup of a special
	// character.
	text string
}

// idmlGroup is one paragraph style range and its paragraphs.
type idmlGroup struct {
	part  string
	node  *xmlNode
	depth int
	paras []*idmlPara
	// translated marks a group Reconstruct rebuilds, and rebuilt is its
	// new markup.
	translated bool
	rebuilt    string
}

// idmlPara is one paragraph: its items without the Br that ends it, the Br,
// and the run paragraph when it has text.
type idmlPara struct {
	group *idmlGroup
	items []idmlItem
	end   *idmlItem
	unit  *pptxUnit
	// trans and has are its sentences' translations (Reconstruct only).
	trans []string
	has   []bool
}

// idmlCollector walks the stories in reading order.
type idmlCollector struct {
	pkg     *idmlPackage
	seg     *segmentation.Segmenter
	visited map[string]bool
	units   []*idmlPara
	// anchored are the stories of frames anchored in the story being read.
	anchored []string
}

func (c *idmlCollector) run(parentPages bool) error {
	placed, err := c.pkg.placedStories(parentPages)
	if err != nil {
		return err
	}
	for _, s := range placed {
		if err := c.story(s.part, s.context); err != nil {
			return err
		}
	}
	return nil
}

// story reads one story, then the stories anchored in it.
func (c *idmlCollector) story(part, context string) error {
	if c.visited[part] {
		return nil
	}
	c.visited[part] = true
	d, err := c.pkg.doc(part)
	if err != nil {
		return err
	}
	root := xmlChild(d.root, "Story")
	if root == nil {
		return fmt.Errorf("%w: %s holds no Story", ErrIDMLMalformed, part)
	}
	c.anchored = nil
	if err := c.container(part, d.src, root, context, 0); err != nil {
		return err
	}
	anchored := c.anchored
	for _, sp := range anchored {
		if err := c.story(sp, context); err != nil {
			return err
		}
	}
	return nil
}

// container reads the paragraph style ranges inside n: a story, a cell, a
// footnote, an XML element, or an inline object that may hold them.
func (c *idmlCollector) container(part, src string, n *xmlNode, context string, depth int) error {
	for _, ch := range n.children {
		switch ch.name {
		case "ParagraphStyleRange":
			if err := c.group(part, src, ch, context, depth); err != nil {
				return err
			}
		case "Properties":
		default:
			if err := c.object(part, src, ch, context, depth); err != nil {
				return err
			}
		}
	}
	return nil
}

// object reads the text inside an inline object or any other element: a
// frame anchored in the story queues its own story, and a table or a
// footnote holds paragraph style ranges.
func (c *idmlCollector) object(part, src string, n *xmlNode, context string, depth int) error {
	switch n.name {
	case "Note", "Change":
		// Notes are for the team, not the reader; tracked changes are
		// copied as they are.
		return nil
	}
	if id := n.attr("ParentStory"); id != "" {
		if sp, ok := c.pkg.storyPart[id]; ok && !c.pkg.itemHidden(n) {
			c.anchored = append(c.anchored, sp)
		}
	}
	return c.container(part, src, n, context+idmlObjectContext(n), depth)
}

// group reads one paragraph style range: its paragraphs, each followed by
// the inline objects in it.
func (c *idmlCollector) group(part, src string, n *xmlNode, context string, depth int) error {
	g := &idmlGroup{part: part, node: n, depth: depth}
	var items []idmlItem
	c.items(src, n, &items)
	para := &idmlPara{group: g}
	for i := range items {
		if items[i].kind == idmlParaEnd {
			para.end = &items[i]
			g.paras = append(g.paras, para)
			para = &idmlPara{group: g}
			continue
		}
		para.items = append(para.items, items[i])
	}
	if len(para.items) > 0 || len(g.paras) == 0 {
		g.paras = append(g.paras, para)
	}
	// The path starts at the Story inside the part's idPkg:Story root.
	key := part + strings.TrimPrefix(xmlNodePath(n), "/Story")
	for i, para := range g.paras {
		rp, err := newIDMLParagraph(src, para.items, c.seg)
		if err != nil {
			return err
		}
		if rp != nil {
			para.unit = &pptxUnit{part: part, key: fmt.Sprintf("%s/p[%d]", key, i+1), context: context, para: rp}
			c.units = append(c.units, para)
		}
		for _, it := range para.items {
			if it.kind == idmlObject && !c.hiddenCSR(it.node) {
				if err := c.object(part, src, it.node, context, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func idmlObjectContext(n *xmlNode) string {
	switch n.name {
	case "Table":
		return "/table"
	case "Footnote":
		return "/footnote"
	}
	return ""
}

func (c *idmlCollector) hiddenCSR(n *xmlNode) bool {
	return n.name == "CharacterStyleRange" && c.pkg.conditionHidden(n)
}

// items appends the items inside n in source order. Character style ranges,
// links and XML elements are looked into; one that holds no item, or a
// character style range a hidden condition hides, is an object.
func (c *idmlCollector) items(src string, n *xmlNode, out *[]idmlItem) {
	for _, ch := range n.children {
		switch ch.name {
		case "Properties", "XMLAttribute":
			// Written again with the element that holds them.
		case "Content":
			contentItems(src, ch, n, out)
		case "Br":
			*out = append(*out, idmlItem{kind: idmlParaEnd, node: ch, parent: n})
		case "CharacterStyleRange", "HyperlinkTextSource", "CrossReferenceSource", "XMLElement":
			before := len(*out)
			if !c.hiddenCSR(ch) {
				c.items(src, ch, out)
			}
			if len(*out) == before {
				*out = append(*out, idmlItem{kind: idmlObject, node: ch, parent: n})
			}
		default:
			*out = append(*out, idmlItem{kind: idmlObject, node: ch, parent: n})
		}
	}
}

// contentItems splits a Content element into text, forced line breaks and
// special characters.
func contentItems(src string, content, parent *xmlNode, out *[]idmlItem) {
	text := func(raw string) {
		for i, line := range strings.Split(xmlPlainText(raw), "\u2028") {
			if i > 0 {
				*out = append(*out, idmlItem{kind: idmlLine, node: content, parent: parent})
			}
			if line != "" {
				*out = append(*out, idmlItem{kind: idmlText, node: content, parent: parent, text: line})
			}
		}
	}
	pos := content.innerStart
	for _, s := range content.skips {
		text(src[pos:s.Start])
		if raw := src[s.Start:s.End]; strings.HasPrefix(raw, "<?") {
			*out = append(*out, idmlItem{kind: idmlSpecial, node: content, parent: parent, text: raw})
		}
		pos = s.End
	}
	text(src[pos:content.innerEnd])
}

// newIDMLParagraph builds the run paragraph of a paragraph's items; nil when
// it has no text to translate.
func newIDMLParagraph(src string, items []idmlItem, seg *segmentation.Segmenter) (*pptxParagraph, error) {
	var raw []pptxPiece
	for _, it := range items {
		piece := pptxPiece{node: it.node, rPr: it.parent}
		switch it.kind {
		case idmlText:
			piece.kind, piece.text, piece.style = pptxText, it.text, idmlStyle(src, it.parent)
		case idmlLine:
			piece.kind, piece.inRun, piece.style = pptxBreak, true, idmlStyle(src, it.parent)
		case idmlSpecial:
			piece.kind, piece.text = pptxField, it.text
		default:
			piece.kind = pptxOpaque
		}
		raw = append(raw, piece)
	}
	p := &pptxParagraph{src: src, basePiece: -1}
	p.ctype = func(piece pptxPiece) string { return idmlChipCtype(p, piece) }
	p.notBase = func(piece pptxPiece) bool { return idmlHas(idmlChain(piece.rPr), "CrossReferenceSource") }
	return p.build(raw, seg)
}

// idmlChain is the elements from the paragraph style range down to n, n
// included, outermost first.
func idmlChain(n *xmlNode) []*xmlNode {
	var chain []*xmlNode
	for ; n != nil && n.name != "ParagraphStyleRange"; n = n.parent {
		chain = append(chain, n)
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// idmlStyle is the comparable look of text inside n: per enclosing
// character style range its attributes without noise and its properties,
// and the identity of every link or XML element, so that two links stay two
// chips.
func idmlStyle(src string, n *xmlNode) string {
	var b strings.Builder
	for _, e := range idmlChain(n) {
		if e.name != "CharacterStyleRange" {
			fmt.Fprintf(&b, "%s@%d\x01", e.name, e.outerStart)
			continue
		}
		attrs := idmlStyleAttrs(e)
		names := make([]string, 0, len(attrs))
		for name := range attrs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			b.WriteString(name + "=" + attrs[name] + "\x00")
		}
		if props := xmlChild(e, "Properties"); props != nil {
			b.WriteString(src[props.outerStart:props.outerEnd])
		}
		b.WriteByte(1)
	}
	return b.String()
}

func idmlStyleAttrs(csr *xmlNode) map[string]string {
	attrs := map[string]string{}
	if csr == nil {
		return attrs
	}
	for _, a := range csr.attrs {
		if !idmlNoiseAttrs[a.Name.Local] {
			attrs[a.Name.Local] = a.Value
		}
	}
	return attrs
}

// idmlChipCtype names a chip for the editor: a link, bold, italic,
// underlined, superscript or subscript text, a generic span for any other
// look, and a special character or an object after its element.
func idmlChipCtype(p *pptxParagraph, piece pptxPiece) string {
	switch piece.kind {
	case pptxField:
		target, _, _ := strings.Cut(strings.TrimPrefix(piece.text, "<?"), " ")
		return "x-xml-" + strings.TrimSuffix(target, "?>")
	case pptxOpaque:
		return "x-xml-" + piece.node.name
	}
	chain, base := idmlChain(piece.rPr), idmlChain(p.pieces[p.basePiece].rPr)
	if idmlLink(chain) && !idmlLink(base) {
		return "x-html-a"
	}
	csr, baseCSR := idmlCSR(chain), idmlCSR(base)
	if idmlProps(p.src, csr) != idmlProps(p.src, baseCSR) {
		return "x-html-span"
	}
	chip, baseAttrs := idmlStyleAttrs(csr), idmlStyleAttrs(baseCSR)
	var diff []string
	for name, v := range chip {
		if baseAttrs[name] != v {
			diff = append(diff, name)
		}
	}
	for name := range baseAttrs {
		if _, ok := chip[name]; !ok {
			diff = append(diff, name)
		}
	}
	if len(diff) != 1 {
		return "x-html-span"
	}
	on, was := chip[diff[0]], baseAttrs[diff[0]]
	switch diff[0] {
	case "FontStyle":
		// A weight or slope is named by the font: Bold, Extrabold,
		// Semibold Italic, Light Oblique.
		bold, italic := idmlBold(on), idmlItalic(on)
		switch {
		case bold && !italic && !idmlBold(was):
			return "bold"
		case italic && !bold && !idmlItalic(was):
			return "italic"
		}
	case "Position":
		switch on {
		case "Superscript", "OTSuperscript":
			return "x-html-sup"
		case "Subscript", "OTSubscript":
			return "x-html-sub"
		}
	case "Underline":
		if on == "true" {
			return "underlined"
		}
	}
	return "x-html-span"
}

func idmlBold(fontStyle string) bool {
	return strings.Contains(strings.ToLower(fontStyle), "bold")
}

func idmlItalic(fontStyle string) bool {
	s := strings.ToLower(fontStyle)
	return strings.Contains(s, "italic") || strings.Contains(s, "oblique")
}

// idmlLink says whether a chain is inside a hyperlink or a cross-reference,
// whose text the translator sees as a link.
func idmlLink(chain []*xmlNode) bool {
	return idmlHas(chain, "HyperlinkTextSource") || idmlHas(chain, "CrossReferenceSource")
}

func idmlHas(chain []*xmlNode, name string) bool {
	for _, n := range chain {
		if n.name == name {
			return true
		}
	}
	return false
}

// idmlCSR is the innermost character style range of a chain.
func idmlCSR(chain []*xmlNode) *xmlNode {
	for i := len(chain) - 1; i >= 0; i-- {
		if chain[i].name == "CharacterStyleRange" {
			return chain[i]
		}
	}
	return nil
}

func idmlProps(src string, csr *xmlNode) string {
	if props := xmlChild(csr, "Properties"); props != nil {
		return src[props.outerStart:props.outerEnd]
	}
	return ""
}
