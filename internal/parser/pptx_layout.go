package parser

import (
	"context"
	"fmt"
	"strconv"
)

// PPTXDeck is a deck as the document preview draws it: every slide's shapes
// at their place and size, with their text, fills and pictures. Lengths are
// EMU (914400 to the inch, 12700 to the point).
type PPTXDeck struct {
	Width, Height int64
	Slides        []PPTXSlide
}

// PPTXSlide is one slide: its background, its shapes back to front (the
// master's and the layout's own drawings first), and its speaker notes.
type PPTXSlide struct {
	Hidden     bool
	Background PPTXFill
	Shapes     []PPTXShape
	// Unplaced is the text of shapes with no place on the slide.
	Unplaced []PPTXText
	Notes    []PPTXParagraph
}

// PPTXFill is a solid colour or a picture. Color is a CSS colour
// ("#rrggbb", or "rgba(…)" with transparency); empty is no fill.
type PPTXFill struct {
	Color string
	Image *PPTXImage
}

// PPTXImage is a picture the deck carries, in a format browsers show.
type PPTXImage struct {
	ContentType string
	Data        []byte
}

// PPTXShape is a box on a slide: a shape, a picture (Fill.Image), a table or
// a placeholder for something the preview does not draw (a chart).
type PPTXShape struct {
	X, Y, W, H   int64
	Rotation     float64 // degrees, clockwise
	FlipH, FlipV bool
	Ellipse      bool
	Rounded      bool
	Fill         PPTXFill
	LineColor    string
	LineWidth    int64
	Text         *PPTXText
	Table        *PPTXTable
}

// PPTXText is a shape's text body.
type PPTXText struct {
	// Anchor is "t", "ctr" or "b".
	Anchor     string
	Insets     [4]int64 // left, top, right, bottom
	NoWrap     bool
	Paragraphs []PPTXParagraph
}

// PPTXParagraph is a paragraph with its own and inherited properties.
type PPTXParagraph struct {
	// Align is "l", "ctr", "r" or "just".
	Align                   string
	MarginLeft, Indent      int64
	Bullet                  string
	SpaceBefore, SpaceAfter float64 // points
	LineSpacing             float64 // percent of single; 0 is single
	// Size is the paragraph's font size in points, for an empty paragraph's
	// height.
	Size float64
	Runs []PPTXRun
}

// PPTXRun is a run of text in one format, or a line break.
type PPTXRun struct {
	Text      string
	Break     bool
	Size      float64 // points
	Bold      bool
	Italic    bool
	Underline bool
	Strike    bool
	Color     string
	Font      string
	Baseline  int // percent: positive is superscript
}

// PPTXTable is a table: column widths, and rows of cells.
type PPTXTable struct {
	Cols []int64
	Rows []PPTXTableRow
}

// PPTXTableRow is a table row.
type PPTXTableRow struct {
	Height int64
	Cells  []PPTXTableCell
}

// PPTXTableCell is a cell. A cell another one spans over is Merged and is
// not drawn.
type PPTXTableCell struct {
	Text             *PPTXText
	Fill             string
	ColSpan, RowSpan int
	Merged           bool
}

// The layout reader parses shape properties the translation parser skips,
// so it may build more DOM nodes; vector outlines stay skipped.
const maxPPTXLayoutElements = 2 * maxPPTXElements

var pptxLayoutSkip = map[string]bool{"custGeom": true}

// maxPPTXMediaBytes caps the pictures one preview embeds; a picture past it
// shows as an empty box.
var maxPPTXMediaBytes int64 = 16 << 20

// pptxImageTypes are the picture formats a browser draws, by extension.
var pptxImageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".bmp": "image/bmp", ".webp": "image/webp",
}

// ReadPPTXLayout reads a deck for the document preview, with the same checks
// as Parse. Text keeps whatever it holds, preview marks included.
func ReadPPTXLayout(ctx context.Context, content []byte) (deck PPTXDeck, err error) {
	defer recoverPPTX(ctx, "pptx layout", &err)
	pkg, err := openPPTX(content)
	if err != nil {
		return PPTXDeck{}, err
	}
	pkg.limits.skip = pptxLayoutSkip
	pkg.nodesLeft = maxPPTXLayoutElements
	r := &pptxLayoutReader{
		ctx: ctx, pkg: pkg, mediaLeft: maxPPTXMediaBytes, readLeft: maxPPTXLayoutRead, shapesLeft: maxPPTXLayoutShapes,
		images: map[string]*PPTXImage{}, themes: map[string]*pptxTheme{}, clrMaps: map[string]map[string]string{},
		placeholders: map[string]*pptxPlaceholderIndex{}, drawingRels: map[string]string{},
	}
	return r.read(ctx)
}

type pptxLayoutReader struct {
	ctx       context.Context
	pkg       *pptxPackage
	mediaLeft int64
	// readLeft and shapesLeft are what the preview may still read and
	// draw. halt is why reading stopped: a budget ran out, or the request
	// ended; sinceCheck counts the units spent since the request was last
	// looked at.
	readLeft   int
	shapesLeft int
	halt       error
	sinceCheck int
	// images holds each picture part read so far (nil: not drawable), so a
	// picture on every slide is read and charged to mediaLeft once.
	images map[string]*PPTXImage
	// defaultText is the presentation's default text style.
	defaultText  *xmlNode
	themes       map[string]*pptxTheme
	clrMaps      map[string]map[string]string
	placeholders map[string]*pptxPlaceholderIndex
	// drawingRels holds the drawing relationship id each SmartArt data
	// part names, "" for none.
	drawingRels map[string]string
}

// pptxPartDoc is a parsed part with its name.
type pptxPartDoc struct {
	part string
	doc  *xmlDoc
}

// pptxSlideCtx is what drawing one slide needs: its layout and master, the
// master's theme and colour map.
type pptxSlideCtx struct {
	r              *pptxLayoutReader
	slide          pptxPartDoc
	layout, master pptxPartDoc
	theme          *pptxTheme
	clrMap         map[string]string
	// unplaced collects the text of the slide's shapes that have no place.
	unplaced []PPTXText
	// inDrawing is set while a SmartArt drawing is drawn: a diagram frame
	// inside one is not followed.
	inDrawing bool
}

func (r *pptxLayoutReader) read(ctx context.Context) (PPTXDeck, error) {
	docs, err := r.pkg.relatedByType("", pptxRelOfficeDocument)
	if err != nil {
		return PPTXDeck{}, err
	}
	if len(docs) == 0 {
		return PPTXDeck{}, fmt.Errorf("%w: no presentation part", ErrPPTXMalformed)
	}
	pres, err := r.pkg.doc(docs[0])
	if err != nil {
		return PPTXDeck{}, err
	}
	deck := PPTXDeck{Width: 12192000, Height: 6858000}
	if sz := xmlChild(pres.root, "sldSz"); sz != nil {
		deck.Width = emuAttr(sz, "cx", deck.Width)
		deck.Height = emuAttr(sz, "cy", deck.Height)
	}
	r.defaultText = xmlChild(pres.root, "defaultTextStyle")
	slides, err := r.pkg.slideParts()
	if err != nil {
		return PPTXDeck{}, err
	}
	for _, part := range slides {
		if err := ctx.Err(); err != nil {
			return PPTXDeck{}, err
		}
		if !r.charge(pptxItemCost) {
			return PPTXDeck{}, r.halt
		}
		s, err := r.slide(part)
		if err != nil {
			return PPTXDeck{}, err
		}
		if r.halt != nil {
			return PPTXDeck{}, r.halt
		}
		deck.Slides = append(deck.Slides, s)
	}
	return deck, nil
}

// slide draws one slide over its master's and layout's own shapes.
func (r *pptxLayoutReader) slide(part string) (PPTXSlide, error) {
	doc, err := r.pkg.doc(part)
	if err != nil {
		return PPTXSlide{}, err
	}
	sc := &pptxSlideCtx{r: r, slide: pptxPartDoc{part, doc}}
	if err := sc.loadTemplates(); err != nil {
		return PPTXSlide{}, err
	}
	out := PPTXSlide{Hidden: doc.root.attr("show") == "0"}
	out.Background = sc.background()
	// "Hide background graphics" on the slide hides the master's and the
	// layout's own shapes; on the layout, the master's only.
	var shapes []PPTXShape
	showTemplates := doc.root.attr("showMasterSp") != "0"
	if showTemplates && sc.master.doc != nil && (sc.layout.doc == nil || sc.layout.doc.root.attr("showMasterSp") != "0") {
		shapes = sc.tree(sc.master, xmlPath(sc.master.doc.root, "cSld", "spTree"), noTransform, false, 0, shapes)
	}
	if showTemplates && sc.layout.doc != nil {
		shapes = sc.tree(sc.layout, xmlPath(sc.layout.doc.root, "cSld", "spTree"), noTransform, false, 0, shapes)
	}
	out.Shapes = sc.tree(sc.slide, xmlPath(doc.root, "cSld", "spTree"), noTransform, true, 0, shapes)
	out.Unplaced = sc.unplaced
	notes, err := r.pkg.relatedByType(part, pptxRelNotesSlide)
	if err != nil {
		return PPTXSlide{}, err
	}
	if len(notes) > 0 {
		if out.Notes, err = sc.notes(notes[0]); err != nil {
			return PPTXSlide{}, err
		}
	}
	return out, nil
}

// loadTemplates finds the slide's layout, the layout's master and the
// master's theme. A slide without them is drawn from its own properties.
func (sc *pptxSlideCtx) loadTemplates() error {
	sc.clrMap = defaultClrMap
	layouts, err := sc.r.pkg.relatedByType(sc.slide.part, "/slideLayout")
	if err != nil || len(layouts) == 0 {
		return err
	}
	if sc.layout.doc, err = sc.r.pkg.doc(layouts[0]); err != nil {
		return err
	}
	sc.layout.part = layouts[0]
	masters, err := sc.r.pkg.relatedByType(sc.layout.part, "/slideMaster")
	if err != nil || len(masters) == 0 {
		return err
	}
	if sc.master.doc, err = sc.r.pkg.doc(masters[0]); err != nil {
		return err
	}
	sc.master.part = masters[0]
	sc.clrMap = sc.r.clrMap(sc.master)
	sc.theme, err = sc.r.theme(sc.master.part)
	return err
}

// affine maps a group's child coordinates onto the slide.
type affine struct{ sx, sy, tx, ty float64 }

var noTransform = affine{sx: 1, sy: 1}

func (a affine) box(x, y, w, h int64) (int64, int64, int64, int64) {
	return int64(a.sx*float64(x) + a.tx), int64(a.sy*float64(y) + a.ty), int64(a.sx * float64(w)), int64(a.sy * float64(h))
}

// tree adds the shapes of a shape tree or group. Placeholders of a master or
// layout are templates for the slide's own and are not drawn.
func (sc *pptxSlideCtx) tree(pd pptxPartDoc, tree *xmlNode, tf affine, isSlide bool, depth int, out []PPTXShape) []PPTXShape {
	if tree == nil || depth > maxPPTXShapeDepth {
		return out
	}
	for _, n := range tree.children {
		// Every element visited is charged its subtree, drawn or not; a
		// group's children are charged as they are walked.
		cost := n.size
		if n.name == "grpSp" || n.name == "AlternateContent" {
			cost = 1
		}
		if !sc.r.charge(max(cost, 1)) {
			return out
		}
		switch n.name {
		case "sp", "cxnSp", "pic":
			ph := pptxPlaceholder(n)
			if ph != nil && !isSlide {
				continue
			}
			if s, ok := sc.shape(pd, n, ph, tf); ok {
				out = sc.add(out, s)
			}
		case "grpSp":
			out = sc.tree(pd, n, groupTransform(n, tf), isSlide, depth+1, out)
		case "graphicFrame":
			out = sc.graphicFrame(pd, n, tf, depth, out)
		case "AlternateContent":
			if choice := xmlChild(n, "Choice"); choice != nil {
				out = sc.tree(pd, choice, tf, isSlide, depth+1, out)
			}
		}
	}
	return out
}

// groupTransform composes a group's child coordinate space onto tf.
func groupTransform(grp *xmlNode, tf affine) affine {
	x := xmlPath(grp, "grpSpPr", "xfrm")
	off, ext, chOff, chExt := xmlChild(x, "off"), xmlChild(x, "ext"), xmlChild(x, "chOff"), xmlChild(x, "chExt")
	if off == nil || ext == nil || chOff == nil || chExt == nil {
		return tf
	}
	g := affine{sx: 1, sy: 1}
	if cw := emuAttr(chExt, "cx", 0); cw > 0 {
		g.sx = float64(emuAttr(ext, "cx", 0)) / float64(cw)
	}
	if ch := emuAttr(chExt, "cy", 0); ch > 0 {
		g.sy = float64(emuAttr(ext, "cy", 0)) / float64(ch)
	}
	g.tx = float64(emuAttr(off, "x", 0)) - g.sx*float64(emuAttr(chOff, "x", 0))
	g.ty = float64(emuAttr(off, "y", 0)) - g.sy*float64(emuAttr(chOff, "y", 0))
	return affine{sx: tf.sx * g.sx, sy: tf.sy * g.sy, tx: tf.sx*g.tx + tf.tx, ty: tf.sy*g.ty + tf.ty}
}

// shape reads a shape, connector or picture, with what a placeholder takes
// from the layout and master. A shape with no place is left out.
func (sc *pptxSlideCtx) shape(pd pptxPartDoc, n, ph *xmlNode, tf affine) (PPTXShape, bool) {
	chain := sc.inheritance(pd, n, ph)
	var out PPTXShape
	xfrm, _ := chain.find(func(e pptxElem) *xmlNode { return xmlPath(e.node, "spPr", "xfrm") })
	off, ext := xmlChild(xfrm, "off"), xmlChild(xfrm, "ext")
	if off == nil || ext == nil {
		if body := xmlChild(n, "txBody"); body != nil && pd.part == sc.slide.part {
			if t := sc.text(pd, body, chain, ph, nil); t != nil {
				sc.unplaced = append(sc.unplaced, *t)
			}
		}
		return out, false
	}
	out.X, out.Y, out.W, out.H = tf.box(emuAttr(off, "x", 0), emuAttr(off, "y", 0), emuAttr(ext, "cx", 0), emuAttr(ext, "cy", 0))
	out.Rotation = float64(emuAttr(xfrm, "rot", 0)) / 60000
	out.FlipH, out.FlipV = xfrm.attr("flipH") == "1", xfrm.attr("flipV") == "1"
	switch xmlPath(n, "spPr", "prstGeom").attr("prst") {
	case "ellipse":
		out.Ellipse = true
	case "roundRect":
		out.Rounded = true
	}
	style := xmlChild(n, "style")
	spPr, spPD := chain.find(func(e pptxElem) *xmlNode {
		if sp := xmlChild(e.node, "spPr"); fillOf(sp) != nil {
			return sp
		}
		return nil
	})
	out.Fill = sc.fill(spPD, spPr)
	if spPr == nil {
		if ref := xmlChild(style, "fillRef"); ref != nil && ref.attr("idx") != "0" {
			out.Fill.Color = sc.color(ref)
		}
	}
	if n.name == "pic" {
		out.Fill = PPTXFill{Image: sc.image(pd.part, xmlPath(n, "blipFill", "blip"))}
		if out.Fill.Image == nil {
			out.Fill.Color = "#e5e7eb"
		}
	}
	if ln, _ := chain.find(func(e pptxElem) *xmlNode { return xmlPath(e.node, "spPr", "ln") }); ln != nil {
		if xmlChild(ln, "noFill") == nil {
			out.LineColor = sc.color(xmlChild(ln, "solidFill"))
			out.LineWidth = emuAttr(ln, "w", 12700)
		}
	} else if ref := xmlChild(style, "lnRef"); ref != nil && ref.attr("idx") != "0" {
		out.LineColor, out.LineWidth = sc.color(ref), 12700
	}
	if body := xmlChild(n, "txBody"); body != nil {
		out.Text = sc.text(pd, body, chain, ph, xmlChild(style, "fontRef"))
	}
	return out, true
}

// background is the slide's, else its layout's, else its master's.
func (sc *pptxSlideCtx) background() PPTXFill {
	for _, pd := range []pptxPartDoc{sc.slide, sc.layout, sc.master} {
		if pd.doc == nil {
			continue
		}
		bg := xmlPath(pd.doc.root, "cSld", "bg")
		if bg == nil {
			continue
		}
		if pr := xmlChild(bg, "bgPr"); pr != nil {
			return sc.fill(pd, pr)
		}
		if ref := xmlChild(bg, "bgRef"); ref != nil {
			return PPTXFill{Color: sc.color(ref)}
		}
	}
	return PPTXFill{Color: "#ffffff"}
}

// fill reads the fill of a properties element: a colour, a gradient's first
// colour, or a picture.
func (sc *pptxSlideCtx) fill(pd pptxPartDoc, props *xmlNode) PPTXFill {
	f := fillOf(props)
	if f == nil {
		return PPTXFill{}
	}
	switch f.name {
	case "solidFill":
		return PPTXFill{Color: sc.color(f)}
	case "gradFill":
		return PPTXFill{Color: sc.color(xmlPath(f, "gsLst", "gs"))}
	case "blipFill":
		return PPTXFill{Image: sc.image(pd.part, xmlChild(f, "blip"))}
	}
	return PPTXFill{}
}

// fillOf is a properties element's fill child, noFill included.
func fillOf(props *xmlNode) *xmlNode {
	return firstChildOf(props, "solidFill", "gradFill", "blipFill", "noFill", "pattFill")
}

// pptxPlaceholder is a shape's placeholder element, nil when it is not one.
func pptxPlaceholder(n *xmlNode) *xmlNode {
	for _, nv := range []string{"nvSpPr", "nvPicPr", "nvCxnSpPr"} {
		if ph := xmlPath(n, nv, "nvPr", "ph"); ph != nil {
			return ph
		}
	}
	return nil
}

func emuAttr(n *xmlNode, name string, def int64) int64 {
	if n == nil {
		return def
	}
	v, err := strconv.ParseInt(n.attr(name), 10, 64)
	if err != nil {
		return def
	}
	return v
}

func intAttr(n *xmlNode, name string, def int) int {
	return int(emuAttr(n, name, int64(def)))
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
