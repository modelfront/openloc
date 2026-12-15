package parser

import (
	"regexp"
	"strconv"
	"strings"
)

// Page items sit on a spread: on its pages, or around them on the
// pasteboard, which does not print. Designers park drafts and notes there,
// so a text frame entirely off every page is left out like a hidden one. A
// frame that reaches onto a page by any amount, a bleed included, counts.
//
// Every page item carries an ItemTransform, the matrix "a b c d tx ty" into
// its parent's coordinates; a frame's corners are the anchors of its path,
// in its own coordinates. A page's GeometricBounds are "top left bottom
// right" in the page's coordinates.

// idmlRect is a rectangle in spread coordinates.
type idmlRect struct{ x1, y1, x2, y2 float64 }

func (r idmlRect) overlaps(o idmlRect) bool {
	return r.x1 < o.x2 && o.x1 < r.x2 && r.y1 < o.y2 && o.y1 < r.y2
}

// IDMLMatrix is an item transform "a b c d tx ty"; the zero value is not
// valid, idmlIdentity is.
type IDMLMatrix [6]float64

var idmlIdentity = IDMLMatrix{1, 0, 0, 1, 0, 0}

func (m IDMLMatrix) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// then is m followed by n.
func (m IDMLMatrix) then(n IDMLMatrix) IDMLMatrix {
	return IDMLMatrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// idmlParseFloats reads a list of numbers; ok is false when one is not.
func idmlParseFloats(s string) ([]float64, bool) {
	f := strings.Fields(s)
	out := make([]float64, len(f))
	for i, v := range f {
		x, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, false
		}
		out[i] = x
	}
	return out, true
}

// idmlTransform reads n's ItemTransform; an element without one is not
// moved, and one that does not read as six numbers is not known.
func idmlTransform(n *xmlNode) (IDMLMatrix, bool) {
	v := n.attr("ItemTransform")
	if v == "" {
		return idmlIdentity, true
	}
	f, ok := idmlParseFloats(v)
	if !ok || len(f) != 6 {
		return IDMLMatrix{}, false
	}
	return IDMLMatrix(f), true
}

// idmlSpreadMatrix carries n's coordinates onto the spread: its transform,
// then each group's around it.
func idmlSpreadMatrix(n *xmlNode) (IDMLMatrix, bool) {
	out := idmlIdentity
	for e := n; e != nil && e.name != "Spread" && e.name != "MasterSpread"; e = e.parent {
		m, ok := idmlTransform(e)
		if !ok {
			return IDMLMatrix{}, false
		}
		out = out.then(m)
	}
	return out, true
}

// idmlBounds returns the box around the points, each moved by m.
func idmlBounds(m IDMLMatrix, pts [][2]float64) idmlRect {
	var r idmlRect
	for i, p := range pts {
		x, y := m.apply(p[0], p[1])
		if i == 0 {
			r = idmlRect{x, y, x, y}
			continue
		}
		r = idmlRect{min(r.x1, x), min(r.y1, y), max(r.x2, x), max(r.y2, y)}
	}
	return r
}

// idmlSpreadBox returns the box around the points, each moved by the
// transforms from n up to the spread, n's first.
func idmlSpreadBox(n *xmlNode, pts [][2]float64) (idmlRect, bool) {
	m, ok := idmlSpreadMatrix(n)
	if !ok || len(pts) == 0 {
		return idmlRect{}, false
	}
	return idmlBounds(m, pts), true
}

// maxIDMLSpreadPages is well past the 10 pages InDesign allows on a spread;
// each item is checked against every page, so a crafted spread with more
// counts as one whose pages cannot be read.
const maxIDMLSpreadPages = 100

// idmlPages returns the rectangles of the pages of a spread; ok is false
// when a page's bounds cannot be read, or the spread has more than
// maxIDMLSpreadPages, and nothing then counts as off the pages.
func idmlPages(spread *xmlNode) (pages []idmlRect, ok bool) {
	all := spread.childrenNamed("Page")
	if len(all) > maxIDMLSpreadPages {
		return nil, false
	}
	for _, pg := range all {
		b, ok := idmlParseFloats(pg.attr("GeometricBounds"))
		if !ok || len(b) != 4 {
			return nil, false
		}
		r, ok := idmlSpreadBox(pg, [][2]float64{{b[1], b[0]}, {b[3], b[2]}})
		if !ok {
			return nil, false
		}
		pages = append(pages, r)
	}
	return pages, len(pages) > 0
}

// idmlAnchor reads the corners of a path: every Anchor="x y" in a page
// item's Properties, whose content the DOM does not keep.
var idmlAnchor = regexp.MustCompile(`Anchor="(-?[0-9.eE+-]+) (-?[0-9.eE+-]+)"`)

// idmlOffPages reports whether frame n lies entirely off the pages. A frame
// whose shape cannot be read, or a spread whose pages cannot, is on them.
func idmlOffPages(src string, n *xmlNode, pages []idmlRect) bool {
	box, ok := idmlSpreadItemBox(src, n)
	return idmlBoxOffPages(box, ok, pages)
}

// idmlBoxOffPages reports whether a box lies entirely off the pages; a box
// that could not be read (ok false) is on them.
func idmlBoxOffPages(box idmlRect, ok bool, pages []idmlRect) bool {
	if !ok || len(pages) == 0 {
		return false
	}
	for _, pg := range pages {
		if box.overlaps(pg) {
			return false
		}
	}
	return true
}

// idmlSpreadItemBox returns the box on the spread around the corners of
// page item n's path; ok is false when it has none or they cannot be read.
func idmlSpreadItemBox(src string, n *xmlNode) (idmlRect, bool) {
	pts, ok := idmlPathPoints(src, n)
	if !ok {
		return idmlRect{}, false
	}
	return idmlSpreadBox(n, pts)
}

// idmlPathPoints reads the corners of n's path, in its own coordinates.
func idmlPathPoints(src string, n *xmlNode) ([][2]float64, bool) {
	props := xmlChild(n, "Properties")
	if props == nil {
		return nil, false
	}
	var pts [][2]float64
	for _, m := range idmlAnchor.FindAllStringSubmatch(src[props.outerStart:props.outerEnd], -1) {
		x, err1 := strconv.ParseFloat(m[1], 64)
		y, err2 := strconv.ParseFloat(m[2], 64)
		if err1 != nil || err2 != nil {
			return nil, false
		}
		pts = append(pts, [2]float64{x, y})
	}
	return pts, len(pts) > 0
}

// idmlBoxer measures the page items of one spread for the reading order,
// each item and each transform once: a crafted spread of deeply nested
// groups would otherwise measure the same items once per group around them.
type idmlBoxer struct {
	src   string
	mats  map[*xmlNode]idmlMatrixOK
	boxes map[*xmlNode]idmlRectOK
}

type idmlMatrixOK struct {
	m  IDMLMatrix
	ok bool
}

type idmlRectOK struct {
	r  idmlRect
	ok bool
}

func newIDMLBoxer(src string) *idmlBoxer {
	return &idmlBoxer{src: src, mats: map[*xmlNode]idmlMatrixOK{}, boxes: map[*xmlNode]idmlRectOK{}}
}

// matrix is idmlSpreadMatrix, remembered per element.
func (b *idmlBoxer) matrix(n *xmlNode) (IDMLMatrix, bool) {
	if n == nil || n.name == "Spread" || n.name == "MasterSpread" {
		return idmlIdentity, true
	}
	if v, ok := b.mats[n]; ok {
		return v.m, v.ok
	}
	m, ok := idmlTransform(n)
	if ok {
		var up IDMLMatrix
		up, ok = b.matrix(n.parent)
		m = m.then(up)
	}
	b.mats[n] = idmlMatrixOK{m, ok}
	return m, ok
}

// box returns the box on the spread around page item n: the corners of its
// path, or for a group the box around its items. ok is false when it
// cannot be read.
func (b *idmlBoxer) box(n *xmlNode) (idmlRect, bool) {
	if v, ok := b.boxes[n]; ok {
		return v.r, v.ok
	}
	var r idmlRect
	ok := false
	if n.name == "Group" {
		ok = true
		found := false
		for _, c := range n.children {
			if !idmlPageItems[c.name] {
				continue
			}
			cb, cok := b.box(c)
			if !cok {
				ok = false
				break
			}
			if !found {
				r, found = cb, true
				continue
			}
			r = idmlRect{min(r.x1, cb.x1), min(r.y1, cb.y1), max(r.x2, cb.x2), max(r.y2, cb.y2)}
		}
		ok = ok && found
	} else if pts, pok := idmlPathPoints(b.src, n); pok {
		if m, mok := b.matrix(n); mok {
			r, ok = idmlBounds(m, pts), true
		}
	}
	b.boxes[n] = idmlRectOK{r, ok}
	return r, ok
}

// idmlPageItems are the page items a group's box is made of.
var idmlPageItems = map[string]bool{
	"TextFrame": true, "Rectangle": true, "Oval": true, "Polygon": true,
	"GraphicLine": true, "Group": true, "Button": true,
}
