package parser

import (
	"context"
	"fmt"
	"strings"
)

// The document preview draws an IDML package as InDesign lays it out: each
// spread cropped to its pages, the page items at their place, with their
// outlines, colours, pictures and text. ReadIDMLLayout reads that layout;
// internal/preview draws it.

// IDMLLayout is a document's layout for the preview.
type IDMLLayout struct {
	Spreads []IDMLSpread
}

// IDMLSpread is a spread, or a parent (master) spread no page uses.
type IDMLSpread struct {
	// Caption names it for the reader: "Spread 2", "Parent page A-Master".
	Caption string
	// Box is the pages' outline in spread coordinates: what is drawn.
	Box   IDMLBox
	Pages []IDMLBox
	// Items are drawn in order, the first at the back: the parent page items
	// under each page, then the spread's own.
	Items []IDMLItem
	// Loose is text the spread holds with no place to draw it, such as a
	// story in a frame anchored in another story's text.
	Loose []IDMLParagraph
}

// IDMLBox is a rectangle: X and Y are its top left corner.
type IDMLBox struct{ X, Y, W, H float64 }

// IDMLItem is a page item. Its outline and its contents are in its own
// coordinates; Matrix carries them onto the spread.
type IDMLItem struct {
	Matrix IDMLMatrix
	// Box is the outline's bounding box; Path the outline as an SVG path
	// in the same coordinates ("" for a straight rectangle).
	Box  IDMLBox
	Path string
	// Fill and Stroke are CSS colours, "" for none.
	Fill        string
	Stroke      string
	StrokeWidth float64
	// Transparency is 0 for an opaque item, up to 1 for a clear one.
	Transparency float64
	// Fade is a gradient feather: the item fades from opaque to clear
	// toward FadeAngle, in degrees counterclockwise from the right, or from
	// its middle out to its edges when FadeRadial.
	Fade       bool
	FadeAngle  float64
	FadeRadial bool
	Image      *IDMLImage
	Text       *IDMLText
}

// IDMLImage is a placed picture: its data when the package embeds it in a
// format a browser draws, else the name of the file it links to.
type IDMLImage struct {
	ContentType string
	Data        []byte
	Link        string
	// Box is where the picture sits, in its frame's coordinates; empty
	// when unknown, and it then fills the frame.
	Box IDMLBox
}

// IDMLText is a frame's text.
type IDMLText struct {
	// Insets are top, left, bottom, right, in points.
	Insets    [4]float64
	Columns   int
	ColumnGap float64
	// VAlign is "top", "center", "bottom" or "justify".
	VAlign     string
	Paragraphs []IDMLParagraph
	// Threaded is set on every frame of a story threaded through several
	// frames: the preview draws all of it in the first one it meets.
	Threaded bool
}

// IDMLParagraph is a paragraph, or a table in the text flow.
type IDMLParagraph struct {
	// Align is a CSS text-align value.
	Align                                string
	SpaceBefore, SpaceAfter              float64
	LeftIndent, RightIndent, FirstIndent float64
	// Leading is the line height in points, 0 for automatic.
	Leading float64
	Runs    []IDMLRun
	Table   *IDMLTable
	// Inline holds the paragraphs of frames anchored in this one, drawn
	// after it.
	Inline []IDMLParagraph
}

// IDMLRun is text in one look, or a line break.
type IDMLRun struct {
	Text  string
	Break bool
	Font  string
	Size  float64
	// Weight is a CSS font weight, 400 for regular.
	Weight int
	// Tracking is the letter spacing in thousandths of an em.
	Tracking float64
	// Leading is the line height in points, 0 for automatic.
	Leading   float64
	Italic    bool
	Underline bool
	Strike    bool
	Caps      bool
	Color     string
	// Baseline is 1 for superscript, -1 for subscript.
	Baseline int
}

// IDMLTable is a table in the text flow.
type IDMLTable struct {
	Columns []float64
	Rows    [][]IDMLCell
}

// IDMLCell is a table cell.
type IDMLCell struct {
	Paragraphs       []IDMLParagraph
	Fill             string
	ColSpan, RowSpan int
}

// The layout reader reads the geometry, styles and swatches the translation
// parser skips, within the parser's element budget, whose heap
// TestIDMLLayout_HeapAtTheElementBudget bounds; each part is read once.
// maxIDMLLayoutItems caps the items drawn, parent page items copied onto
// every page that uses them included.
const maxIDMLLayoutElements = maxIDMLElements

var (
	maxIDMLLayoutUnzipped uint64 = maxIDMLUnzipped
	maxIDMLLayoutItems           = 200_000
)

// maxIDMLLayoutMedia caps the embedded pictures one preview draws; a picture
// past it shows as a placeholder.
var maxIDMLLayoutMedia = 16 << 20

// ReadIDMLLayout reads a document for the preview, with the same checks as
// Parse. Text keeps whatever it holds, preview marks included.
func ReadIDMLLayout(ctx context.Context, content []byte) (l IDMLLayout, err error) {
	defer recoverIDML(ctx, "idml layout", &err)
	lim := idmlLimits
	lim.skip = nil
	lim.unzipped = maxIDMLLayoutUnzipped
	lim.elements = maxIDMLLayoutElements
	pkg, err := openIDMLWith(content, lim)
	if err != nil {
		return IDMLLayout{}, err
	}
	r := &idmlLayoutReader{ctx: ctx, pkg: pkg, mediaLeft: maxIDMLLayoutMedia, itemsLeft: maxIDMLLayoutItems}
	if err := r.readResources(); err != nil {
		return IDMLLayout{}, err
	}
	return r.read()
}

type idmlLayoutReader struct {
	ctx       context.Context
	pkg       *idmlPackage
	mediaLeft int
	// itemsLeft is how many more items the preview may draw.
	itemsLeft int
	styles    *idmlStyles
	colors    map[string]string
	// drawn holds the stories already drawn in a frame, so a story threaded
	// through several frames is drawn in its first.
	drawn map[string]bool
}

// idmlMasterPage is a parent page and the items drawn on it.
type idmlMasterPage struct {
	box   IDMLBox
	items []IDMLItem
}

// errIDMLTooManyItems is a document that would draw more items than
// maxIDMLLayoutItems.
var errIDMLTooManyItems = fmt.Errorf("%w: more than %d items to draw", ErrIDMLTooLarge, maxIDMLLayoutItems)

// draw takes n items from the budget.
func (r *idmlLayoutReader) draw(n int) error {
	r.itemsLeft -= n
	if r.itemsLeft < 0 {
		return errIDMLTooManyItems
	}
	return r.ctx.Err()
}

func (r *idmlLayoutReader) read() (IDMLLayout, error) {
	r.drawn = map[string]bool{}
	// Which stories are placed, read first with the spreads kept, so the
	// drawing below reads no part a second time.
	placed, err := r.pkg.placedStoriesKeeping(true, true)
	if err != nil {
		return IDMLLayout{}, err
	}
	// Parent spreads first: their pages' items go under the pages that use
	// them. Self is the parent spread's id, as a page's AppliedMaster names it.
	masters := map[string][]idmlMasterPage{}
	type masterSpread struct {
		self    string
		caption string
		spread  IDMLSpread
	}
	var masterOrder []masterSpread
	for _, part := range r.pkg.masters {
		sp, root, err := r.spread(part, "")
		if err != nil {
			return IDMLLayout{}, err
		}
		if root == nil {
			continue
		}
		self := root.attr("Self")
		caption := "Parent page " + strings.TrimSpace(root.attr("NamePrefix")+"-"+root.attr("BaseName"))
		var pages []idmlMasterPage
		for _, pg := range sp.Pages {
			mp := idmlMasterPage{box: pg}
			for _, it := range sp.Items {
				if idmlItemBox(it).overlaps(idmlRect{pg.X, pg.Y, pg.X + pg.W, pg.Y + pg.H}) {
					mp.items = append(mp.items, it)
				}
			}
			// Each parent page keeps its own copy of the items on it.
			if err := r.draw(len(mp.items)); err != nil {
				return IDMLLayout{}, err
			}
			pages = append(pages, mp)
		}
		masters[self] = pages
		masterOrder = append(masterOrder, masterSpread{self: self, caption: caption, spread: sp})
	}
	var out IDMLLayout
	used := map[string]bool{}
	for i, part := range r.pkg.spreads {
		sp, root, err := r.spread(part, fmt.Sprintf("Spread %d", i+1))
		if err != nil {
			return IDMLLayout{}, err
		}
		if root == nil {
			continue
		}
		var under []IDMLItem
		for j, pg := range root.childrenNamed("Page") {
			mps, ok := masters[pg.attr("AppliedMaster")]
			if !ok || j >= len(sp.Pages) || len(mps) == 0 {
				continue
			}
			used[pg.attr("AppliedMaster")] = true
			to := sp.Pages[j]
			mp := idmlSameSide(mps, j, to)
			if err := r.draw(len(mp.items)); err != nil {
				return IDMLLayout{}, err
			}
			for _, it := range mp.items {
				it.Matrix = it.Matrix.then(IDMLMatrix{1, 0, 0, 1, to.X - mp.box.X, to.Y - mp.box.Y})
				under = append(under, it)
			}
		}
		sp.Items = append(under, sp.Items...)
		out.Spreads = append(out.Spreads, sp)
	}
	// A parent page no page uses shows on its own when it holds text, so
	// every segment can be found.
	for _, m := range masterOrder {
		if !used[m.self] && idmlHasText(m.spread) {
			m.spread.Caption = m.caption
			out.Spreads = append(out.Spreads, m.spread)
		}
	}
	// Text placed on no page is translated too, so it shows on its own.
	loose := IDMLSpread{Caption: "Text placed on no page"}
	for _, s := range placed {
		if s.context != "story" || r.drawn[s.part] {
			continue
		}
		paras, err := r.story(idmlStoryID(s.part), &loose)
		if err != nil {
			return IDMLLayout{}, err
		}
		loose.Loose = append(loose.Loose, paras...)
	}
	if len(loose.Loose) > 0 {
		out.Spreads = append(out.Spreads, loose)
	}
	return out, r.ctx.Err()
}

// idmlSameSide picks the parent page for page j at to: the parent page at
// the same place when it is on the same side of the spine, else the first
// on that side (a facing document's first spread is a lone right-hand
// page, which shows the right parent page), else the first.
func idmlSameSide(mps []idmlMasterPage, j int, to IDMLBox) idmlMasterPage {
	left := to.X+to.W/2 < 0
	side := func(mp idmlMasterPage) bool { return mp.box.X+mp.box.W/2 < 0 }
	if j < len(mps) && side(mps[j]) == left {
		return mps[j]
	}
	for _, mp := range mps {
		if side(mp) == left {
			return mp
		}
	}
	return mps[0]
}

func idmlHasText(sp IDMLSpread) bool {
	if len(sp.Loose) > 0 {
		return true
	}
	for _, it := range sp.Items {
		if it.Text != nil && len(it.Text.Paragraphs) > 0 {
			return true
		}
	}
	return false
}

// idmlItemBox is an item's bounding box on the spread.
func idmlItemBox(it IDMLItem) idmlRect {
	b := it.Box
	return idmlBounds(it.Matrix, [][2]float64{{b.X, b.Y}, {b.X + b.W, b.Y}, {b.X, b.Y + b.H}, {b.X + b.W, b.Y + b.H}})
}

// spread reads one spread part: its pages and its drawable items, in
// document order. root is the Spread element, nil for a part without one.
func (r *idmlLayoutReader) spread(part, caption string) (IDMLSpread, *xmlNode, error) {
	d, err := r.pkg.doc(part)
	if err != nil {
		return IDMLSpread{}, nil, err
	}
	root := idmlSpreadElement(d.root)
	if root == nil {
		return IDMLSpread{}, nil, nil
	}
	sp := IDMLSpread{Caption: caption}
	rects, ok := idmlPages(root)
	if !ok {
		return IDMLSpread{}, nil, nil
	}
	for i, pg := range rects {
		sp.Pages = append(sp.Pages, IDMLBox{pg.x1, pg.y1, pg.x2 - pg.x1, pg.y2 - pg.y1})
		if i == 0 {
			sp.Box = sp.Pages[0]
			continue
		}
		x1, y1 := min(sp.Box.X, pg.x1), min(sp.Box.Y, pg.y1)
		x2, y2 := max(sp.Box.X+sp.Box.W, pg.x2), max(sp.Box.Y+sp.Box.H, pg.y2)
		sp.Box = IDMLBox{x1, y1, x2 - x1, y2 - y1}
	}
	if err := r.items(d.src, root, &sp, rects); err != nil {
		return IDMLSpread{}, nil, err
	}
	r.pkg.drop(part)
	return sp, root, r.ctx.Err()
}
