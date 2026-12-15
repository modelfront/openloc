package parser

import (
	"fmt"
	"strings"

	"openloc/internal/segmentation"
)

// maxPPTXShapeDepth caps how deep groups and alternate content may nest. The
// walk recurses per level, and a crafted deck could otherwise nest deep
// enough to exhaust the stack, which no recover can catch.
const maxPPTXShapeDepth = 64

// Graphic frame content types, matched by suffix so the transitional and the
// Strict OOXML namespaces both work.
const (
	pptxURITable   = "/table"
	pptxURIDiagram = "/diagram"
)

// pptxUnit is one translatable place in a deck: a paragraph or an alt text.
// It becomes one segment per sentence.
type pptxUnit struct {
	part    string
	key     string
	context string
	para    *pptxParagraph
	alt     *pptxAlt
	// shapeID is the cNvPr id of the shape, table or diagram frame the unit
	// belongs to; slide comments anchor to it.
	shapeID string
	// notes are the slide comments about the unit (Parse only).
	notes []string
	// mirrors are the SmartArt drawing paragraphs that show this paragraph;
	// export writes the same translation into them.
	mirrors []pptxMirror
	// unmirrored counts drawing paragraphs that show this paragraph but
	// could not be matched to it, and keep their source text.
	unmirrored int
}

type pptxMirror struct {
	part string
	para *pptxParagraph
}

// sentences returns the unit's plain and rich text per segment.
func (u *pptxUnit) sentences() []pptxSentence {
	if u.para != nil {
		return u.para.sentences
	}
	return u.alt.sentences
}

// sentenceKey is the segment key of sentence i: the unit key, plus #N when
// the unit has more than one sentence.
func (u *pptxUnit) sentenceKey(i int) string {
	if len(u.sentences()) == 1 {
		return u.key
	}
	return fmt.Sprintf("%s#%d", u.key, i+1)
}

// pptxCollector walks a deck in the order a reader meets the text: slides as
// PowerPoint shows them; on each slide the title, then the other shapes in
// tree order, a shape's alt text right after its text; then the slide's
// notes.
type pptxCollector struct {
	pkg     *pptxPackage
	units   []*pptxUnit
	visited map[string]bool
	slide   int
	// titles are the current slide's title shapes, already collected.
	titles map[*xmlNode]bool
	seg    *segmentation.Segmenter
	// shapeID is the id of the shape whose text is being collected.
	shapeID string
	// comments says to read slide comments into the units' notes; only
	// Parse needs them.
	comments bool
	// authors are the comment author names, read on first use.
	authors *pptxAuthors
	// err is the first segmentation error; the walk stops adding units.
	err error
}

// collectPPTX returns every translatable unit in reading order. Parse and
// Reconstruct both go through here, which keeps their keys in lockstep.
// withComments also reads each slide's comments into its units' notes.
func collectPPTX(pkg *pptxPackage, seg *segmentation.Segmenter, withComments bool) ([]*pptxUnit, error) {
	c := &pptxCollector{pkg: pkg, visited: map[string]bool{}, seg: seg, comments: withComments}
	slides, err := pkg.slideParts()
	if err != nil {
		return nil, err
	}
	for i, part := range slides {
		if c.visited[part] {
			continue
		}
		c.visited[part] = true
		c.slide = i + 1
		start := len(c.units)
		if err := c.slideOrNotes(part, false); err != nil {
			return nil, err
		}
		if c.comments {
			if err := c.slideComments(part, c.units[start:]); err != nil {
				return nil, err
			}
		}
		notes, err := pkg.relatedByType(part, pptxRelNotesSlide)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			if c.visited[n] {
				continue
			}
			c.visited[n] = true
			if err := c.slideOrNotes(n, true); err != nil {
				return nil, err
			}
		}
	}
	return c.units, c.err
}

func (c *pptxCollector) context(kind string) string {
	if kind == "" {
		return fmt.Sprintf("slide:%d", c.slide)
	}
	return fmt.Sprintf("slide:%d/%s", c.slide, kind)
}

// slideOrNotes walks the shape tree of a slide or notes part. A notes page
// translates only its body placeholder: the slide image, number, header,
// footer and date placeholders hold no notes text.
func (c *pptxCollector) slideOrNotes(part string, notes bool) error {
	doc, err := c.pkg.doc(part)
	if err != nil {
		return err
	}
	tree := xmlPath(doc.root, "cSld", "spTree")
	if tree == nil {
		return nil
	}
	if !notes {
		// The title comes first wherever the tree keeps it; the rest follow
		// in tree order.
		c.titles = map[*xmlNode]bool{}
		for _, sp := range tree.childrenNamed("sp") {
			if ph := xmlPath(sp, "nvSpPr", "nvPr", "ph"); ph != nil && (ph.attr("type") == "title" || ph.attr("type") == "ctrTitle") {
				c.titles[sp] = true
				c.shape(part, doc, sp)
			}
		}
		return c.walkTree(part, doc, tree, 0)
	}
	for _, sp := range tree.children {
		if sp.name != "sp" {
			continue
		}
		if ph := xmlPath(sp, "nvSpPr", "nvPr", "ph"); ph != nil && ph.attr("type") == "body" {
			c.textBody(part, doc, xmlChild(sp, "txBody"), c.context("notes"))
		}
	}
	return nil
}

// walkTree walks the children of a shape tree or group.
func (c *pptxCollector) walkTree(part string, doc *xmlDoc, tree *xmlNode, depth int) error {
	if depth > maxPPTXShapeDepth {
		return fmt.Errorf("%w: shapes nested more than %d levels in %s", ErrPPTXMalformed, maxPPTXShapeDepth, part)
	}
	for _, n := range tree.children {
		switch n.name {
		case "sp":
			if !c.titles[n] {
				c.shape(part, doc, n)
			}
		case "grpSp":
			if err := c.walkTree(part, doc, n, depth+1); err != nil {
				return err
			}
			c.altText(part, doc, xmlChild(n, "nvGrpSpPr"))
		case "graphicFrame":
			if err := c.graphicFrame(part, doc, n); err != nil {
				return err
			}
			c.altText(part, doc, xmlChild(n, "nvGraphicFramePr"))
		case "pic":
			c.altText(part, doc, xmlChild(n, "nvPicPr"))
		case "cxnSp":
			c.altText(part, doc, xmlChild(n, "nvCxnSpPr"))
		case "AlternateContent":
			// The first choice is what current PowerPoint shows; the fallback
			// is for readers that do not know the feature.
			if choice := xmlChild(n, "Choice"); choice != nil {
				if err := c.walkTree(part, doc, choice, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// shape adds a shape's text, then its alt text.
func (c *pptxCollector) shape(part string, doc *xmlDoc, sp *xmlNode) {
	c.shapeID = xmlPath(sp, "nvSpPr", "cNvPr").attr("id")
	c.textBody(part, doc, xmlChild(sp, "txBody"), c.context(""))
	c.altText(part, doc, xmlChild(sp, "nvSpPr"))
}

// graphicFrame collects a table's cells or a SmartArt diagram's text. Charts
// and embedded objects are not translated.
func (c *pptxCollector) graphicFrame(part string, doc *xmlDoc, frame *xmlNode) error {
	c.shapeID = xmlPath(frame, "nvGraphicFramePr", "cNvPr").attr("id")
	data := xmlPath(frame, "graphic", "graphicData")
	if data == nil {
		return nil
	}
	uri := data.attr("uri")
	switch {
	case strings.HasSuffix(uri, pptxURITable):
		for _, tr := range xmlChild(data, "tbl").childrenNamed("tr") {
			for _, tc := range tr.childrenNamed("tc") {
				c.textBody(part, doc, xmlChild(tc, "txBody"), c.context("table"))
			}
		}
	case strings.HasSuffix(uri, pptxURIDiagram):
		ids := xmlChild(data, "relIds")
		if ids == nil {
			return nil
		}
		dataPart, err := c.pkg.related(part, relAttr(ids, "dm"), pptxRelDiagramData)
		if err != nil {
			return err
		}
		return c.smartArt(part, dataPart)
	}
	return nil
}

// textBody adds a unit per paragraph with text.
func (c *pptxCollector) textBody(part string, doc *xmlDoc, body *xmlNode, context string) []*pptxUnit {
	var added []*pptxUnit
	for _, p := range body.childrenNamed("p") {
		para, err := newPPTXParagraph(doc.src, p, c.seg)
		if err != nil {
			c.err = err
			return added
		}
		if para == nil {
			continue
		}
		u := &pptxUnit{part: part, key: part + xmlNodePath(p), context: context, para: para, shapeID: c.shapeID}
		c.units = append(c.units, u)
		added = append(added, u)
	}
	return added
}
