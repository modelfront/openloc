package parser

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// idmlShapes are the page items with an outline the preview draws.
var idmlShapes = map[string]bool{
	"TextFrame": true, "Rectangle": true, "Oval": true, "Polygon": true, "GraphicLine": true,
}

// items appends the drawable items inside n, in document order: shapes,
// text frames, and the items of groups. A hidden item, an item on a hidden
// layer and an item entirely off the pages are not drawn.
func (r *idmlLayoutReader) items(src string, n *xmlNode, sp *IDMLSpread, pages []idmlRect) error {
	for _, c := range n.children {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		switch {
		case c.name == "Group":
			if !r.pkg.itemHidden(c) {
				if err := r.items(src, c, sp, pages); err != nil {
					return err
				}
			}
		case idmlShapes[c.name]:
			if r.pkg.itemHidden(c) || idmlOffPages(src, c, pages) {
				continue
			}
			it, placed := r.item(c)
			if err := r.content(src, c, &it, sp); err != nil {
				return err
			}
			switch {
			case placed:
				if err := r.draw(1); err != nil {
					return err
				}
				sp.Items = append(sp.Items, it)
			case it.Text != nil:
				// An item whose outline cannot be read still shows its
				// text, under the spread, so every segment can be found.
				sp.Loose = append(sp.Loose, it.Text.Paragraphs...)
			}
		}
	}
	return nil
}

// item reads a shape's place, outline, fill and stroke.
func (r *idmlLayoutReader) item(n *xmlNode) (IDMLItem, bool) {
	m, ok := idmlSpreadMatrix(n)
	if !ok {
		return IDMLItem{}, false
	}
	it := IDMLItem{Matrix: m}
	box, path, ok := idmlOutline(xmlPath(n, "Properties", "PathGeometry"))
	if !ok {
		return IDMLItem{}, false
	}
	it.Box, it.Path = box, path
	style := r.styles.object(n.attr("AppliedObjectStyle"))
	it.Fill = r.color(idmlAttrOr(n, style, "FillColor"), idmlAttrOr(n, style, "FillTint"))
	it.Stroke = r.color(idmlAttrOr(n, style, "StrokeColor"), idmlAttrOr(n, style, "StrokeTint"))
	if w, err := strconv.ParseFloat(idmlAttrOr(n, style, "StrokeWeight"), 64); err == nil && w > 0 && it.Stroke != "" {
		it.StrokeWidth = w
	} else {
		it.Stroke = ""
	}
	idmlTransparency(n, &it)
	return it, true
}

// idmlTransparency reads an item's own transparency: its opacity in
// percent and a gradient feather, such as a dark overlay that fades out
// over a photo. Other effects (shadows, glows) are not drawn.
func idmlTransparency(n *xmlNode, it *IDMLItem) {
	ts := xmlChild(n, "TransparencySetting")
	if ts == nil {
		return
	}
	if bs := xmlChild(ts, "BlendingSetting"); bs != nil {
		if o, err := strconv.ParseFloat(bs.attr("Opacity"), 64); err == nil && o >= 0 && o < 100 {
			it.Transparency = (100 - o) / 100
		}
	}
	if gf := xmlChild(ts, "GradientFeatherSetting"); gf != nil && gf.attr("Applied") == "true" {
		it.Fade = true
		it.FadeRadial = gf.attr("Type") == "Radial"
		it.FadeAngle, _ = strconv.ParseFloat(gf.attr("Angle"), 64)
	}
}

// idmlAttrOr is n's attribute, else the nearest group's around it (a
// compound path drawn in a group takes the group's colours), else its
// object style's.
func idmlAttrOr(n *xmlNode, style map[string]string, name string) string {
	for e := n; e != nil && (e == n || e.name == "Group"); e = e.parent {
		if v := e.attr(name); v != "" {
			return v
		}
	}
	return style[name]
}

// idmlOutline reads a path geometry: its bounding box and the outline as an
// SVG path, curves included. A rectangle whose four corners are straight
// gives "", which draws as the box itself.
func idmlOutline(geo *xmlNode) (IDMLBox, string, bool) {
	if geo == nil {
		return IDMLBox{}, "", false
	}
	var b strings.Builder
	first := true
	var x1, y1, x2, y2 float64
	points, curved := 0, false
	for _, gp := range geo.childrenNamed("GeometryPathType") {
		type pt struct{ a, l, rd [2]float64 }
		var pts []pt
		for _, pp := range xmlChild(gp, "PathPointArray").childrenNamed("PathPointType") {
			a, ok1 := idmlParseFloats(pp.attr("Anchor"))
			l, ok2 := idmlParseFloats(pp.attr("LeftDirection"))
			rd, ok3 := idmlParseFloats(pp.attr("RightDirection"))
			if !ok1 || len(a) != 2 {
				continue
			}
			if !ok2 || len(l) != 2 {
				l = a
			}
			if !ok3 || len(rd) != 2 {
				rd = a
			}
			p := pt{[2]float64{a[0], a[1]}, [2]float64{l[0], l[1]}, [2]float64{rd[0], rd[1]}}
			curved = curved || p.l != p.a || p.rd != p.a
			pts = append(pts, p)
			if first {
				x1, y1, x2, y2 = a[0], a[1], a[0], a[1]
				first = false
			}
			x1, y1, x2, y2 = min(x1, a[0]), min(y1, a[1]), max(x2, a[0]), max(y2, a[1])
		}
		if len(pts) == 0 {
			continue
		}
		points += len(pts)
		fmt.Fprintf(&b, "M%s %s", idmlNum(pts[0].a[0]), idmlNum(pts[0].a[1]))
		closed := gp.attr("PathOpen") != "true"
		n := len(pts)
		segs := n - 1
		if closed {
			segs = n
		}
		for i := 0; i < segs; i++ {
			p, q := pts[i], pts[(i+1)%n]
			fmt.Fprintf(&b, "C%s %s %s %s %s %s", idmlNum(p.rd[0]), idmlNum(p.rd[1]), idmlNum(q.l[0]), idmlNum(q.l[1]), idmlNum(q.a[0]), idmlNum(q.a[1]))
		}
		if closed {
			b.WriteString("Z")
		}
	}
	if first {
		return IDMLBox{}, "", false
	}
	box := IDMLBox{x1, y1, x2 - x1, y2 - y1}
	if points == 4 && !curved && len(geo.childrenNamed("GeometryPathType")) == 1 && idmlRectangular(geo, box) {
		return box, "", true
	}
	return box, b.String(), true
}

// idmlRectangular reports whether a single four-point path is its own
// bounding box.
func idmlRectangular(geo *xmlNode, box IDMLBox) bool {
	for _, pp := range xmlPath(geo, "GeometryPathType", "PathPointArray").childrenNamed("PathPointType") {
		a, _ := idmlParseFloats(pp.attr("Anchor"))
		onX := a[0] == box.X || a[0] == box.X+box.W
		onY := a[1] == box.Y || a[1] == box.Y+box.H
		if !onX || !onY {
			return false
		}
	}
	return true
}

func idmlNum(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// content reads what a shape holds: a picture, its own text, or text set on
// its path.
func (r *idmlLayoutReader) content(src string, n *xmlNode, it *IDMLItem, sp *IDMLSpread) error {
	if n.name == "TextFrame" {
		return r.frameText(src, n, it, sp)
	}
	for _, c := range n.children {
		switch c.name {
		case "Image", "PDF", "EPS", "ImportedPage", "PICT", "WMF":
			it.Image = r.image(src, c)
		case "TextPath":
			text, err := r.story(c.attr("ParentStory"), sp)
			if err != nil {
				return err
			}
			if text != nil {
				it.Text = &IDMLText{VAlign: "top", Paragraphs: text}
			}
		}
	}
	return nil
}

// frameText reads a text frame's preferences and, in the first frame of a
// thread the preview draws, its story.
func (r *idmlLayoutReader) frameText(src string, n *xmlNode, it *IDMLItem, sp *IDMLSpread) error {
	t := &IDMLText{Columns: 1, VAlign: "top"}
	if pref := xmlChild(n, "TextFramePreference"); pref != nil {
		if c, err := strconv.Atoi(pref.attr("TextColumnCount")); err == nil && c > 1 {
			t.Columns = c
		}
		if g, err := strconv.ParseFloat(pref.attr("TextColumnGutter"), 64); err == nil {
			t.ColumnGap = g
		}
		switch pref.attr("VerticalJustification") {
		case "CenterAlign":
			t.VAlign = "center"
		case "BottomAlign":
			t.VAlign = "bottom"
		case "JustifyAlign":
			t.VAlign = "justify"
		}
		t.Insets = idmlInsets(src, pref)
	}
	paras, err := r.story(n.attr("ParentStory"), sp)
	if err != nil {
		return err
	}
	t.Paragraphs = paras
	// InDesign names the frames before and after one in a thread, "n" for none.
	linked := func(a string) bool { v := n.attr(a); return v != "" && v != "n" }
	t.Threaded = linked("PreviousTextFrame") || linked("NextTextFrame")
	it.Text = t
	return nil
}

// idmlInsets reads a text frame's inset spacing: one number for all four
// sides, or a list of top, left, bottom, right.
func idmlInsets(src string, pref *xmlNode) [4]float64 {
	var out [4]float64
	if v, ok := idmlParseFloats(pref.attr("InsetSpacing")); ok && len(v) == 1 {
		return [4]float64{v[0], v[0], v[0], v[0]}
	}
	list := xmlPath(pref, "Properties", "InsetSpacing")
	if list == nil {
		return out
	}
	for i, li := range list.childrenNamed("ListItem") {
		if i >= 4 {
			break
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(xmlPlainText(src[li.innerStart:li.innerEnd])), 64); err == nil {
			out[i] = v
		}
	}
	return out
}

// idmlPictureTypes are the picture formats a browser draws, by their first
// bytes.
var idmlPictureTypes = []struct {
	magic []byte
	typ   string
}{
	{[]byte("\x89PNG"), "image/png"},
	{[]byte("\xff\xd8\xff"), "image/jpeg"},
	{[]byte("GIF8"), "image/gif"},
}

// image reads a placed graphic: the picture the package embeds, while the
// media budget lasts, else the name of the file it links to.
func (r *idmlLayoutReader) image(src string, n *xmlNode) *IDMLImage {
	img := &IDMLImage{}
	if link := xmlChild(n, "Link"); link != nil {
		uri := link.attr("LinkResourceURI")
		if u, err := url.PathUnescape(uri); err == nil {
			uri = u
		}
		img.Link = path.Base(strings.ReplaceAll(uri, `\`, "/"))
	}
	if m, ok := idmlTransform(n); ok {
		if gb := xmlPath(n, "Properties", "GraphicBounds"); gb != nil {
			l, _ := strconv.ParseFloat(gb.attr("Left"), 64)
			t, _ := strconv.ParseFloat(gb.attr("Top"), 64)
			rt, _ := strconv.ParseFloat(gb.attr("Right"), 64)
			b, _ := strconv.ParseFloat(gb.attr("Bottom"), 64)
			rect := idmlItemBox(IDMLItem{Matrix: m, Box: IDMLBox{l, t, rt - l, b - t}})
			img.Box = IDMLBox{rect.x1, rect.y1, rect.x2 - rect.x1, rect.y2 - rect.y1}
		}
	}
	contents := xmlPath(n, "Properties", "Contents")
	if contents == nil {
		return img
	}
	raw := strings.TrimSpace(xmlPlainText(src[contents.innerStart:contents.innerEnd]))
	if raw == "" || len(raw)*3/4 > r.mediaLeft {
		return img
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return img
	}
	for _, t := range idmlPictureTypes {
		if bytes.HasPrefix(data, t.magic) {
			r.mediaLeft -= len(data)
			img.Data, img.ContentType = data, t.typ
			break
		}
	}
	return img
}
