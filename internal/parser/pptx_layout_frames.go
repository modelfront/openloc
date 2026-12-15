package parser

import (
	"io"
	"path"
	"strings"
)

// The parts of a slide that are not plain shapes: tables, SmartArt drawings,
// placeholders for charts, pictures and the speaker notes.

// graphicFrame adds a table, a SmartArt diagram's drawn shapes, or an empty
// box for a chart or an embedded object.
func (sc *pptxSlideCtx) graphicFrame(pd pptxPartDoc, frame *xmlNode, tf affine, depth int, out []PPTXShape) []PPTXShape {
	x := xmlChild(frame, "xfrm")
	off, ext := xmlChild(x, "off"), xmlChild(x, "ext")
	if off == nil || ext == nil {
		return out
	}
	box := PPTXShape{}
	ox, oy := emuAttr(off, "x", 0), emuAttr(off, "y", 0)
	box.X, box.Y, box.W, box.H = tf.box(ox, oy, emuAttr(ext, "cx", 0), emuAttr(ext, "cy", 0))
	data := xmlPath(frame, "graphic", "graphicData")
	if tbl := xmlChild(data, "tbl"); tbl != nil {
		box.Table = sc.table(pd, tbl)
		return sc.add(out, box)
	}
	// SmartArt never nests inside a SmartArt drawing: a diagram frame found
	// in one is drawn as an empty box, so a chain of drawings that fan out
	// to each other cannot multiply the work.
	if ids := xmlChild(data, "relIds"); ids != nil && !sc.inDrawing {
		if drawing := sc.diagramDrawing(pd.part, relAttr(ids, "dm")); drawing.doc != nil {
			inner := affine{sx: tf.sx, sy: tf.sy, tx: tf.sx*float64(ox) + tf.tx, ty: tf.sy*float64(oy) + tf.ty}
			sc.inDrawing = true
			out = sc.tree(drawing, xmlPath(drawing.doc.root, "spTree"), inner, false, depth+1, out)
			sc.inDrawing = false
			return out
		}
	}
	box.Fill.Color = "#f3f4f6"
	return sc.add(out, box)
}

// diagramDrawing returns the drawn shapes of a SmartArt diagram, named by
// its data part; nothing when the deck has no drawing for it.
func (sc *pptxSlideCtx) diagramDrawing(slidePart, dataRelID string) pptxPartDoc {
	dataPart, err := sc.r.pkg.related(slidePart, dataRelID, pptxRelDiagramData)
	if err != nil {
		return pptxPartDoc{}
	}
	relID, ok := sc.r.drawingRelID(dataPart)
	if !ok {
		return pptxPartDoc{}
	}
	part, err := sc.r.pkg.related(slidePart, relID, pptxRelDiagramDrawing)
	if err != nil {
		return pptxPartDoc{}
	}
	doc, err := sc.r.pkg.doc(part)
	if err != nil {
		return pptxPartDoc{}
	}
	return pptxPartDoc{part, doc}
}

// drawingRelID is the relationship id a SmartArt data part gives its
// drawing, false when it names none. Each data part is searched once,
// however many frames, under whatever ids, show it.
func (r *pptxLayoutReader) drawingRelID(dataPart string) (string, bool) {
	if id, ok := r.drawingRels[dataPart]; ok {
		return id, id != ""
	}
	id := ""
	if data, err := r.pkg.doc(dataPart); err == nil {
		for _, e := range xmlChild(data.root, "extLst").childrenNamed("ext") {
			if dm := xmlChild(e, "dataModelExt"); dm != nil {
				id = dm.attr("relId")
				break
			}
		}
	}
	r.drawingRels[dataPart] = id
	return id, id != ""
}

// table reads a table's grid and cells.
func (sc *pptxSlideCtx) table(pd pptxPartDoc, tbl *xmlNode) *PPTXTable {
	t := &PPTXTable{}
	for _, c := range xmlChild(tbl, "tblGrid").childrenNamed("gridCol") {
		t.Cols = append(t.Cols, emuAttr(c, "w", 0))
	}
	plain := pptxChain{{pd: pd}}
	for _, tr := range tbl.childrenNamed("tr") {
		if !sc.r.charge(pptxItemCost) {
			break
		}
		row := PPTXTableRow{Height: emuAttr(tr, "h", 0)}
		for _, tc := range tr.childrenNamed("tc") {
			if !sc.r.charge(pptxItemCost) {
				break
			}
			cell := PPTXTableCell{ColSpan: intAttr(tc, "gridSpan", 1), RowSpan: intAttr(tc, "rowSpan", 1)}
			cell.Merged = tc.attr("hMerge") == "1" || tc.attr("vMerge") == "1"
			if body := xmlChild(tc, "txBody"); body != nil {
				cell.Text = sc.text(pd, body, plain, nil, nil)
			}
			tcPr := xmlChild(tc, "tcPr")
			cell.Fill = sc.color(xmlChild(tcPr, "solidFill"))
			if cell.Text != nil && tcPr != nil {
				cell.Text.Anchor = orDefault(tcPr.attr("anchor"), "t")
				cell.Text.Insets = [4]int64{emuAttr(tcPr, "marL", 91440), emuAttr(tcPr, "marT", 45720), emuAttr(tcPr, "marR", 91440), emuAttr(tcPr, "marB", 45720)}
			}
			row.Cells = append(row.Cells, cell)
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// notes reads the text of a notes page's body placeholder.
func (sc *pptxSlideCtx) notes(part string) ([]PPTXParagraph, error) {
	doc, err := sc.r.pkg.doc(part)
	if err != nil {
		return nil, err
	}
	pd := pptxPartDoc{part, doc}
	for _, sp := range xmlPath(doc.root, "cSld", "spTree").childrenNamed("sp") {
		// Charged like a slide's shapes: slides may share one notes page.
		if !sc.r.charge(sp.size) {
			return nil, nil
		}
		if ph := pptxPlaceholder(sp); ph != nil && ph.attr("type") == "body" {
			if t := sc.text(pd, xmlChild(sp, "txBody"), pptxChain{{node: sp, pd: pd}}, nil, nil); t != nil {
				return t.Paragraphs, nil
			}
		}
	}
	return nil, nil
}

// image is the picture a blip embeds, read once per part: every shape that
// shows the same part gets the same *PPTXImage.
func (sc *pptxSlideCtx) image(part string, blip *xmlNode) *PPTXImage {
	if blip == nil {
		return nil
	}
	target, err := sc.r.pkg.related(part, relAttr(blip, "embed"), "/image")
	if err != nil {
		return nil
	}
	if img, seen := sc.r.images[target]; seen {
		return img
	}
	img := sc.readImage(target)
	sc.r.images[target] = img
	return img
}

// readImage reads a picture part, when its format is one browsers draw and
// it fits what is left of the media budget.
func (sc *pptxSlideCtx) readImage(target string) *PPTXImage {
	typ, ok := pptxImageTypes[strings.ToLower(path.Ext(target))]
	f, found := sc.r.pkg.entry(target)
	if !ok || !found || int64(f.UncompressedSize64) > sc.r.mediaLeft {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, sc.r.mediaLeft+1))
	if err != nil || int64(len(data)) > sc.r.mediaLeft {
		return nil
	}
	sc.r.mediaLeft -= int64(len(data))
	return &PPTXImage{ContentType: typ, Data: data}
}
