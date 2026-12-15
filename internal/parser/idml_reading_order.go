package parser

import (
	"cmp"
	"slices"
)

// A spread's text reads in the order it sits on the page, not the order the
// file stores the frames in (their stacking order). Each frame sits in the
// smallest page, shape or group that holds it whole, so the frames of a box
// a designer drew around them read together; an item no page holds whole (a
// bleed, a headline across the fold) sits on the page it overlaps most.
// Inside a holder, a frame right above another of about its width reads with
// it (a figure over its label); the rest reads top to bottom by rows, and
// left to right along a row, items stacked in a row's column top to bottom.

// idmlReadingItem is a text frame or an item that may hold frames.
type idmlReadingItem struct {
	box idmlRect
	// story is the frame's story part; "" for a holder.
	story string
	// order is the item's place in the file, which settles ties.
	order    int
	children []*idmlReadingItem
	// stack marks frames joined by idmlStacks; they read top to bottom.
	stack bool
	// page marks a page of the spread.
	page bool
}

func (it *idmlReadingItem) area() float64 {
	return (it.box.x2 - it.box.x1) * (it.box.y2 - it.box.y1)
}

// holds reports whether h may hold it: h covers it whole, a point of slack
// for rounding, and is larger, or as large and earlier in the file (a group
// before the shape it wraps). A page is never held: a shape bigger than the
// page sits on it, which keeps every item reachable from the spread.
func (h *idmlReadingItem) holds(it *idmlReadingItem) bool {
	const slack = 1.0
	if h == it || h.story != "" || it.page {
		return false
	}
	if h.box.x1 > it.box.x1+slack || h.box.y1 > it.box.y1+slack || h.box.x2 < it.box.x2-slack || h.box.y2 < it.box.y2-slack {
		return false
	}
	ha, ia := h.area(), it.area()
	return ha > ia || (ha == ia && h.order < it.order)
}

// maxIDMLReadingItems bounds the work of placing items in their holders,
// which compares every pair; a spread with more keeps the file's order.
const maxIDMLReadingItems = 2000

// idmlReadingOrder returns the story parts of frames in reading order, each
// frame's story once per frame. holders are the pages, shapes and groups.
func idmlReadingOrder(frames, holders []*idmlReadingItem) []string {
	all := append(slices.Clip(holders), frames...)
	if len(all) > maxIDMLReadingItems {
		out := make([]string, len(frames))
		for i, f := range frames {
			out[i] = f.story
		}
		return out
	}
	var root idmlReadingItem
	for _, it := range all {
		var best *idmlReadingItem
		for _, h := range holders {
			if h.holds(it) && (best == nil || best.holds(h)) {
				best = h
			}
		}
		if best == nil && !it.page {
			best = idmlMostOverlapped(holders, it)
		}
		if best == nil {
			best = &root
		}
		best.children = append(best.children, it)
	}
	var out []string
	var walk func(it *idmlReadingItem)
	walk = func(it *idmlReadingItem) {
		if it.story != "" {
			out = append(out, it.story)
		}
		children := it.children
		if !it.stack {
			children = idmlStacks(children)
		}
		for _, c := range idmlRows(children) {
			walk(c)
		}
	}
	walk(&root)
	return out
}

// idmlRows orders items top to bottom by rows, and left to right along a
// row.
func idmlRows(items []*idmlReadingItem) []*idmlReadingItem {
	out := make([]*idmlReadingItem, 0, len(items))
	for _, row := range idmlRowGroups(items) {
		out = append(out, row...)
	}
	return out
}

// idmlRowGroups splits items into rows, top to bottom, each by columns. Taken
// from the top, an item joins the row when at least half of the shorter
// one's height lies beside an item already in it, so the text under a
// heading joins the row of a tall frame beside the heading.
func idmlRowGroups(items []*idmlReadingItem) [][]*idmlReadingItem {
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b *idmlReadingItem) int {
		return cmp.Or(cmp.Compare(a.box.y1, b.box.y1), cmp.Compare(a.box.x1, b.box.x1), cmp.Compare(a.order, b.order))
	})
	var rows [][]*idmlReadingItem
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && slices.ContainsFunc(items[i:j], func(m *idmlReadingItem) bool { return idmlSameRow(m, items[j]) }) {
			j++
		}
		rows = append(rows, idmlColumns(items[i:j]))
		i = j
	}
	return rows
}

// idmlColumns orders a row left to right by columns: items whose widths
// overlap share a column and read top to bottom, as a heading over its
// text beside a tall picture does.
func idmlColumns(row []*idmlReadingItem) []*idmlReadingItem {
	type column struct {
		x1, x2 float64
		items  []*idmlReadingItem
	}
	var cols []*column
	for _, it := range row {
		joined := &column{x1: it.box.x1, x2: it.box.x2, items: []*idmlReadingItem{it}}
		kept := cols[:0]
		// An item overlapping several columns joins them into one.
		for _, c := range cols {
			if it.box.x1 < c.x2 && c.x1 < it.box.x2 {
				joined.x1, joined.x2 = min(joined.x1, c.x1), max(joined.x2, c.x2)
				joined.items = append(joined.items, c.items...)
				continue
			}
			kept = append(kept, c)
		}
		cols = append(kept, joined)
	}
	slices.SortStableFunc(cols, func(a, b *column) int { return cmp.Compare(a.x1, b.x1) })
	out := make([]*idmlReadingItem, 0, len(row))
	for _, c := range cols {
		slices.SortStableFunc(c.items, func(a, b *idmlReadingItem) int {
			return cmp.Or(cmp.Compare(a.box.y1, b.box.y1), cmp.Compare(a.box.x1, b.box.x1), cmp.Compare(a.order, b.order))
		})
		out = append(out, c.items...)
	}
	return out
}

// idmlMostOverlapped returns the page that overlaps it most, or nil when
// none does.
func idmlMostOverlapped(holders []*idmlReadingItem, it *idmlReadingItem) *idmlReadingItem {
	var best *idmlReadingItem
	bestArea := 0.0
	for _, h := range holders {
		if !h.page {
			continue
		}
		w := min(h.box.x2, it.box.x2) - max(h.box.x1, it.box.x1)
		ht := min(h.box.y2, it.box.y2) - max(h.box.y1, it.box.y1)
		if w > 0 && ht > 0 && w*ht > bestArea {
			best, bestArea = h, w*ht
		}
	}
	return best
}

func idmlSameRow(a, b *idmlReadingItem) bool {
	overlap := min(a.box.y2, b.box.y2) - max(a.box.y1, b.box.y1)
	return overlap > 0 && overlap >= 0.5*min(a.box.y2-a.box.y1, b.box.y2-b.box.y1)
}

// idmlStacks joins an item with text (a frame, or a shape holding one) to the
// nearest such item below it when the two share at least half of the wider
// one's width and the gap is at most twice the shorter one's height. In a
// row of several items, pictures included, they join only when each item of
// the row has its own partner below. A stack reads top to bottom.
func idmlStacks(items []*idmlReadingItem) []*idmlReadingItem {
	var frames []*idmlReadingItem
	for _, it := range items {
		if it.hasText() {
			frames = append(frames, it)
		}
	}
	if len(frames) < 2 {
		return items
	}
	below := make(map[*idmlReadingItem]*idmlReadingItem, len(frames))
	for _, a := range frames {
		var b *idmlReadingItem
		for _, c := range frames {
			if c != a && idmlLinedUp(a, c) && c.box.y1 >= (a.box.y1+a.box.y2)/2 &&
				(b == nil || c.box.y1 < b.box.y1) {
				b = c
			}
		}
		if b != nil && b.box.y1-a.box.y2 <= 2*min(a.box.y2-a.box.y1, b.box.y2-b.box.y1) {
			below[a] = b
		}
	}
	for _, row := range idmlRowGroups(items) {
		if len(row) < 2 {
			continue
		}
		targets := map[*idmlReadingItem]bool{}
		for _, a := range row {
			if b := below[a]; b != nil {
				targets[b] = true
			}
		}
		// As many distinct items below as in the row: each has its own.
		if len(targets) != len(row) {
			for _, a := range row {
				delete(below, a)
			}
		}
	}
	// up links a frame to the one above it; the top frame heads the stack.
	up := make(map[*idmlReadingItem]*idmlReadingItem, len(below))
	head := func(f *idmlReadingItem) *idmlReadingItem {
		for up[f] != nil {
			f = up[f]
		}
		return f
	}
	for _, a := range frames {
		if b := below[a]; b != nil {
			if ha, hb := head(a), head(b); ha != hb {
				up[hb] = ha
			}
		}
	}
	groups := map[*idmlReadingItem]*idmlReadingItem{}
	var out []*idmlReadingItem
	for _, it := range items {
		if !it.hasText() {
			out = append(out, it)
			continue
		}
		h := head(it)
		g := groups[h]
		if g == nil {
			g = &idmlReadingItem{box: it.box, order: it.order, stack: true}
			groups[h] = g
			out = append(out, g)
		}
		g.box = idmlRect{min(g.box.x1, it.box.x1), min(g.box.y1, it.box.y1), max(g.box.x2, it.box.x2), max(g.box.y2, it.box.y2)}
		g.order = min(g.order, it.order)
		g.children = append(g.children, it)
	}
	// A frame on its own stays as it is.
	for i, it := range out {
		if it.stack && len(it.children) == 1 {
			out[i] = it.children[0]
		}
	}
	return out
}

// hasText reports whether the item is a frame or holds one.
func (it *idmlReadingItem) hasText() bool {
	return it.story != "" || slices.ContainsFunc(it.children, (*idmlReadingItem).hasText)
}

// idmlLinedUp reports whether a and b share at least half of the wider
// one's width.
func idmlLinedUp(a, b *idmlReadingItem) bool {
	overlap := min(a.box.x2, b.box.x2) - max(a.box.x1, b.box.x1)
	return overlap > 0 && overlap >= 0.5*max(a.box.x2-a.box.x1, b.box.x2-b.box.x1)
}
