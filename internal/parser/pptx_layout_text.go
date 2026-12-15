package parser

import (
	"fmt"
	"strconv"
	"strings"
)

// A placeholder takes what it does not set itself from the placeholder it
// matches on the layout, and that one from the master: place and size,
// fill, text body properties and list styles.

// pptxElem is a shape, or a placeholder it inherits from, with its part.
type pptxElem struct {
	node *xmlNode
	pd   pptxPartDoc
}

// pptxChain is a shape and the placeholders it inherits from, most specific
// first.
type pptxChain []pptxElem

// find returns the first non-nil result of f along the chain, and the part
// it came from.
func (c pptxChain) find(f func(pptxElem) *xmlNode) (*xmlNode, pptxPartDoc) {
	for _, e := range c {
		if e.node == nil {
			continue
		}
		if n := f(e); n != nil {
			return n, e.pd
		}
	}
	return nil, pptxPartDoc{}
}

// inheritance is n's chain: n, then for a placeholder the layout's and the
// master's matching placeholders.
func (sc *pptxSlideCtx) inheritance(pd pptxPartDoc, n, ph *xmlNode) pptxChain {
	chain := pptxChain{{node: n, pd: pd}}
	if ph == nil {
		return chain
	}
	typ, idx := orDefault(ph.attr("type"), "obj"), ph.attr("idx")
	if sc.layout.doc != nil && pd.part != sc.layout.part && pd.part != sc.master.part {
		if m := sc.r.placeholder(sc.layout, typ, idx); m != nil {
			chain = append(chain, pptxElem{node: m, pd: sc.layout})
			if p := pptxPlaceholder(m); p != nil {
				typ = orDefault(p.attr("type"), "obj")
			}
		}
	}
	if sc.master.doc != nil && pd.part != sc.master.part {
		if m := sc.r.placeholder(sc.master, masterPlaceholderType(typ), ""); m != nil {
			chain = append(chain, pptxElem{node: m, pd: sc.master})
		}
	}
	return chain
}

// pptxPlaceholderIndex is a layout's or master's placeholders: the first
// of each index and of each type.
type pptxPlaceholderIndex struct {
	byIdx, byType map[string]*xmlNode
}

// placeholder finds the placeholder of a layout or master that a
// placeholder of type typ and index idx takes its properties from: the same
// index, else the same type. Each part is indexed once, so a lookup does not
// walk the template again.
func (r *pptxLayoutReader) placeholder(pd pptxPartDoc, typ, idx string) *xmlNode {
	ix := r.placeholders[pd.part]
	if ix == nil {
		ix = &pptxPlaceholderIndex{byIdx: map[string]*xmlNode{}, byType: map[string]*xmlNode{}}
		for _, n := range xmlPath(pd.doc.root, "cSld", "spTree").childrenOrNone() {
			ph := pptxPlaceholder(n)
			if ph == nil {
				continue
			}
			if i := ph.attr("idx"); i != "" && ix.byIdx[i] == nil {
				ix.byIdx[i] = n
			}
			if t := orDefault(ph.attr("type"), "obj"); ix.byType[t] == nil {
				ix.byType[t] = n
			}
		}
		r.placeholders[pd.part] = ix
	}
	if n := ix.byIdx[idx]; idx != "" && n != nil {
		return n
	}
	return ix.byType[typ]
}

// masterPlaceholderType is the master placeholder a layout placeholder type
// inherits from: a master has title, body, date, footer and number only.
func masterPlaceholderType(typ string) string {
	switch typ {
	case "title", "ctrTitle":
		return "title"
	case "dt", "ftr", "sldNum", "hdr":
		return typ
	}
	return "body"
}

// txStyleFor is the master text style a placeholder type starts from.
func txStyleFor(typ string) string {
	switch typ {
	case "title", "ctrTitle":
		return "titleStyle"
	case "body", "subTitle", "obj", "":
		return "bodyStyle"
	}
	return "otherStyle"
}

// pptxDefaultSize is the font size, in points, text has when nothing sets it.
const pptxDefaultSize = 18

// text reads a text body: chain gives the placeholders it inherits body
// properties and list styles from, ph the placeholder type, fontRef the
// shape style's text colour.
func (sc *pptxSlideCtx) text(pd pptxPartDoc, body *xmlNode, chain pptxChain, ph, fontRef *xmlNode) *PPTXText {
	// A text body costs its size each time it is read: its paragraphs, runs
	// and text are built again for every copy drawn.
	if body == nil || !sc.r.charge(body.outerEnd-body.outerStart+pptxItemCost) {
		return nil
	}
	bodies := []*xmlNode{body}
	for _, e := range chain[1:] {
		bodies = append(bodies, xmlChild(e.node, "txBody"))
	}
	bodyPr := func(attr string) string {
		for _, b := range bodies {
			if v := xmlChild(b, "bodyPr").attr(attr); v != "" {
				return v
			}
		}
		return ""
	}
	t := &PPTXText{Anchor: orDefault(bodyPr("anchor"), "t"), NoWrap: bodyPr("wrap") == "none"}
	for i, name := range []string{"lIns", "tIns", "rIns", "bIns"} {
		def := int64(91440)
		if i%2 == 1 {
			def = 45720
		}
		if v, err := strconv.ParseInt(bodyPr(name), 10, 64); err == nil {
			t.Insets[i] = v
		} else {
			t.Insets[i] = def
		}
	}
	scale := 1.0
	if fit := xmlPath(body, "bodyPr", "normAutofit"); fit != nil {
		if v, err := strconv.ParseFloat(fit.attr("fontScale"), 64); err == nil && v > 0 {
			scale = v / 100000
		}
	}
	// The list styles a paragraph of each level inherits, most specific
	// first, then the defaults behind the shape style's colour.
	var specific, defaults []*xmlNode
	for _, b := range bodies {
		specific = append(specific, xmlChild(b, "lstStyle"))
	}
	if ph != nil {
		if sc.master.doc != nil {
			defaults = append(defaults, xmlPath(sc.master.doc.root, "txStyles", txStyleFor(ph.attr("type"))))
		}
	} else {
		defaults = append(defaults, sc.r.defaultText)
		if sc.master.doc != nil {
			defaults = append(defaults, xmlPath(sc.master.doc.root, "txStyles", "otherStyle"))
		}
	}
	numbers := map[int]int{}
	for _, p := range body.childrenNamed("p") {
		if !sc.r.charge(pptxItemCost) {
			break
		}
		pPr := xmlChild(p, "pPr")
		level := intAttr(pPr, "lvl", 0)
		lvl := fmt.Sprintf("lvl%dpPr", level+1)
		style := pptxParaStyle{own: pPr, fontRef: fontRef}
		for _, ls := range specific {
			style.specific = append(style.specific, xmlChild(ls, lvl))
		}
		for _, ls := range defaults {
			style.defaults = append(style.defaults, xmlChild(ls, lvl))
		}
		para := sc.paragraph(pd, p, style, scale)
		para.Bullet = sc.bullet(style, numbers, level, len(para.Runs) > 0)
		t.Paragraphs = append(t.Paragraphs, para)
	}
	return t
}

// pptxParaStyle is a paragraph's own properties and the list style levels
// it inherits; fontRef colours its text between the two kinds.
type pptxParaStyle struct {
	own                *xmlNode
	specific, defaults []*xmlNode
	fontRef            *xmlNode
}

// levels is every paragraph property element, most specific first.
func (s pptxParaStyle) levels() []*xmlNode {
	out := append([]*xmlNode{s.own}, s.specific...)
	return append(out, s.defaults...)
}

// attr is the first value of a paragraph attribute along the levels.
func (s pptxParaStyle) attr(name string) string {
	for _, n := range s.levels() {
		if v := n.attr(name); v != "" {
			return v
		}
	}
	return ""
}

// child is the first child element of that name along the levels.
func (s pptxParaStyle) child(names ...string) *xmlNode {
	for _, n := range s.levels() {
		for _, name := range names {
			if c := xmlChild(n, name); c != nil {
				return c
			}
		}
	}
	return nil
}

// paragraph reads a paragraph's properties and runs.
func (sc *pptxSlideCtx) paragraph(pd pptxPartDoc, p *xmlNode, style pptxParaStyle, scale float64) PPTXParagraph {
	out := PPTXParagraph{
		Align:      orDefault(style.attr("algn"), "l"),
		MarginLeft: parseEMU(style.attr("marL")),
		Indent:     parseEMU(style.attr("indent")),
	}
	out.SpaceBefore = spacingPoints(style.child("spcBef"))
	out.SpaceAfter = spacingPoints(style.child("spcAft"))
	if pct := xmlPath(style.child("lnSpc"), "spcPct"); pct != nil {
		out.LineSpacing = float64(emuAttr(pct, "val", 100000)) / 1000
	}
	end := sc.runStyle(pd, xmlChild(p, "endParaRPr"), style, scale)
	out.Size = end.Size
	for _, c := range p.children {
		if (c.name == "r" || c.name == "fld" || c.name == "br") && !sc.r.charge(pptxItemCost) {
			break
		}
		switch c.name {
		case "r", "fld":
			run := sc.runStyle(pd, xmlChild(c, "rPr"), style, scale)
			if t := xmlChild(c, "t"); t != nil {
				run.Text = xmlPlainText(pd.doc.src[t.innerStart:t.innerEnd])
			}
			out.Runs = append(out.Runs, run)
			out.Size = max(out.Size, run.Size)
		case "br":
			out.Runs = append(out.Runs, PPTXRun{Break: true, Size: end.Size})
		}
	}
	return out
}

// runStyle resolves a run's format: its own properties, then the default
// run properties of the paragraph's levels.
func (sc *pptxSlideCtx) runStyle(pd pptxPartDoc, rPr *xmlNode, style pptxParaStyle, scale float64) PPTXRun {
	specific := []*xmlNode{rPr}
	for _, n := range append([]*xmlNode{style.own}, style.specific...) {
		specific = append(specific, xmlChild(n, "defRPr"))
	}
	var defaults []*xmlNode
	for _, n := range style.defaults {
		defaults = append(defaults, xmlChild(n, "defRPr"))
	}
	all := append(append([]*xmlNode{}, specific...), defaults...)
	attr := func(name string) string {
		for _, n := range all {
			if v := n.attr(name); v != "" {
				return v
			}
		}
		return ""
	}
	child := func(list []*xmlNode, name string) *xmlNode {
		for _, n := range list {
			if c := xmlChild(n, name); c != nil {
				return c
			}
		}
		return nil
	}
	run := PPTXRun{Size: pptxDefaultSize}
	if v, err := strconv.ParseFloat(attr("sz"), 64); err == nil && v > 0 {
		run.Size = v / 100
	}
	run.Size *= scale
	run.Bold, run.Italic = attr("b") == "1", attr("i") == "1"
	run.Underline = attr("u") != "" && attr("u") != "none"
	run.Strike = attr("strike") != "" && attr("strike") != "noStrike"
	run.Baseline = int(parseEMU(attr("baseline")) / 1000)
	if fill := child(specific, "solidFill"); fill != nil {
		run.Color = sc.color(fill)
	} else if style.fontRef != nil {
		run.Color = sc.color(style.fontRef)
	} else if fill := child(defaults, "solidFill"); fill != nil {
		run.Color = sc.color(fill)
	}
	if latin := child(all, "latin"); latin != nil {
		run.Font = sc.font(latin.attr("typeface"))
	} else if sc.theme != nil {
		run.Font = sc.theme.minorFont
	}
	return run
}

// bullet is a paragraph's bullet text: a character, or the next number of
// an auto-numbered list. An empty paragraph shows none and does not count.
func (sc *pptxSlideCtx) bullet(style pptxParaStyle, numbers map[int]int, level int, hasText bool) string {
	b := style.child("buNone", "buChar", "buAutoNum")
	if b == nil || b.name == "buNone" || !hasText {
		if b == nil || b.name != "buAutoNum" {
			delete(numbers, level)
		}
		return ""
	}
	if b.name == "buChar" {
		return b.attr("char")
	}
	if _, ok := numbers[level]; !ok {
		numbers[level] = intAttr(b, "startAt", 1) - 1
	}
	numbers[level]++
	return autoNumber(b.attr("type"), numbers[level])
}

// autoNumber formats n for a bullet numbering scheme.
func autoNumber(scheme string, n int) string {
	var num string
	switch {
	case strings.HasPrefix(scheme, "alphaLc"):
		num = alphaNumber(n, 'a')
	case strings.HasPrefix(scheme, "alphaUc"):
		num = alphaNumber(n, 'A')
	case strings.HasPrefix(scheme, "romanLc"):
		num = strings.ToLower(romanNumber(n))
	case strings.HasPrefix(scheme, "romanUc"):
		num = romanNumber(n)
	default:
		num = strconv.Itoa(n)
	}
	switch {
	case strings.HasSuffix(scheme, "ParenBoth"):
		return "(" + num + ")"
	case strings.HasSuffix(scheme, "ParenR"):
		return num + ")"
	case strings.HasSuffix(scheme, "Plain"):
		return num
	}
	return num + "."
}

func alphaNumber(n int, base rune) string {
	if n < 1 {
		return strconv.Itoa(n)
	}
	var out []rune
	for ; n > 0; n = (n - 1) / 26 {
		out = append([]rune{base + rune((n-1)%26)}, out...)
	}
	return string(out)
}

func romanNumber(n int) string {
	if n < 1 || n > 3999 {
		return strconv.Itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for ; n >= v; n -= v {
			b.WriteString(syms[i])
		}
	}
	return b.String()
}

// spacingPoints reads paragraph spacing in points; a percentage of the line
// counts as that share of a default line.
func spacingPoints(spc *xmlNode) float64 {
	if pts := xmlChild(spc, "spcPts"); pts != nil {
		return float64(emuAttr(pts, "val", 0)) / 100
	}
	if pct := xmlChild(spc, "spcPct"); pct != nil {
		return float64(emuAttr(pct, "val", 0)) / 100000 * pptxDefaultSize
	}
	return 0
}

func parseEMU(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}
