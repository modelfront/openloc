package preview

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"openloc/internal/parser"
)

// layoutStyle lays the spreads out one under the other, each scaled to the
// pane. A spread is a size container, so every length inside it is in cqw: a
// share of the spread's width. A page item is placed by its own transform:
// an outer box at the spread's origin carries the item's matrix, and the
// item's outline sits inside it in its own coordinates.
const layoutStyle = `body{margin:0;background:#e5e7eb;font-family:"Minion Pro",Georgia,serif}` +
	`.doc{padding:16px;display:flex;flex-direction:column;align-items:center;gap:20px}` +
	`.wrap{width:100%;max-width:1100px}` +
	`.cap{font:12px system-ui,sans-serif;color:#57606a;margin:0 0 4px}` +
	`.spread{position:relative;width:100%;container-type:inline-size;overflow:hidden;background:#d1d5db}` +
	`.page{position:absolute;background:#fff;box-shadow:0 1px 3px rgba(0,0,0,.25)}` +
	`.it{position:absolute;left:0;top:0;width:0;height:0;transform-origin:0 0}` +
	`.bx{position:absolute;box-sizing:border-box}` +
	`.bx svg{position:absolute;inset:0;width:100%;height:100%;overflow:visible}` +
	`.pic{position:absolute;background-repeat:no-repeat;background-size:100% 100%}` +
	`.ph{position:absolute;inset:0;display:flex;align-items:center;justify-content:center;background:#f3f4f6;border:1px dashed #9ca3af;font:11px system-ui,sans-serif;color:#57606a;overflow:hidden;text-align:center}` +
	`.tx{position:absolute;inset:0;display:flex;flex-direction:column;box-sizing:border-box;line-height:1.2}` +
	`.tx p,.tc p,.loose p{margin:0}` +
	`.tx table,.loose table{border-collapse:collapse;width:100%}.tx td,.loose td{border:1px solid #9ca3af;vertical-align:top}` +
	`.loose{margin-top:6px;background:#fff;border:1px dashed #d0d7de;padding:6px 10px;container-type:inline-size}`

// RenderIDML draws an InDesign document: each spread cropped to its pages,
// the parent page items under each page, then the page items with their
// outlines, colours, embedded pictures and text. A linked picture shows as a
// box with its file name; text placed on no page shows under the spreads.
func RenderIDML(ctx context.Context, content []byte) (Document, error) {
	l, ok, err := readLayout(ctx, parser.ErrIDMLTooLarge, func(ctx context.Context) (parser.IDMLLayout, error) {
		return parser.ReadIDMLLayout(ctx, content)
	})
	if err != nil {
		return Document{}, err
	}
	if !ok {
		return Document{Kind: KindUnavailable, Reason: TooLargeReason}, nil
	}
	var w layoutWriter
	w.b.WriteString(`<div class="doc">`)
	for _, sp := range l.Spreads {
		w.spread(sp)
		if !w.room(0) {
			return Document{Kind: KindUnavailable, Reason: TooLargeReason}, nil
		}
	}
	w.b.WriteString(`</div>`)
	return Document{Kind: KindHTML, HTML: w.html(layoutStyle)}, nil
}

type layoutWriter struct {
	layoutPage
	// width is the spread's width in points: 100cqw.
	width float64
}

// cqw is a length in points as a share of the spread's width.
func (w *layoutWriter) cqw(pt float64) string {
	return strconv.FormatFloat(pt/w.width*100, 'f', 3, 64) + "cqw"
}

func (w *layoutWriter) spread(sp parser.IDMLSpread) {
	fmt.Fprintf(&w.b, `<div class="wrap"><p class="cap">%s</p>`, html.EscapeString(sp.Caption))
	if sp.Box.W > 0 && sp.Box.H > 0 {
		w.width = sp.Box.W
		fmt.Fprintf(&w.b, `<div class="spread" style="aspect-ratio:%s/%s">`, num(sp.Box.W), num(sp.Box.H))
		for _, pg := range sp.Pages {
			fmt.Fprintf(&w.b, `<div class="page" style="left:%s;top:%s;width:%s;height:%s"></div>`,
				w.cqw(pg.X-sp.Box.X), w.cqw(pg.Y-sp.Box.Y), w.cqw(pg.W), w.cqw(pg.H))
		}
		for _, it := range sp.Items {
			if !w.room(0) {
				break
			}
			w.item(it, sp.Box)
		}
		w.b.WriteString(`</div>`)
	}
	if len(sp.Loose) > 0 {
		if w.width <= 0 {
			w.width = 612
		}
		w.b.WriteString(`<div class="loose">`)
		w.paragraphs(sp.Loose)
		w.b.WriteString(`</div>`)
	}
	w.b.WriteString(`</div>`)
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func (w *layoutWriter) item(it parser.IDMLItem, origin parser.IDMLBox) {
	m := it.Matrix
	fmt.Fprintf(&w.b, `<div class="it" style="transform:translate(%s,%s) matrix(%s,%s,%s,%s,0,0)">`,
		w.cqw(m[4]-origin.X), w.cqw(m[5]-origin.Y), num4(m[0]), num4(m[1]), num4(m[2]), num4(m[3]))
	b := it.Box
	css := []string{"left:" + w.cqw(b.X), "top:" + w.cqw(b.Y), "width:" + w.cqw(b.W), "height:" + w.cqw(b.H)}
	if it.Path == "" {
		if it.Fill != "" {
			css = append(css, "background:"+it.Fill)
		}
		if it.Stroke != "" {
			css = append(css, "border:"+w.cqw(it.StrokeWidth)+" solid "+it.Stroke)
		}
	}
	if it.Transparency > 0 {
		css = append(css, "opacity:"+strconv.FormatFloat(1-it.Transparency, 'f', 2, 64))
	}
	switch {
	case it.Fade && it.FadeRadial:
		css = append(css, "mask-image:radial-gradient(closest-side,#000,transparent)")
	case it.Fade:
		// InDesign measures the angle counterclockwise from the right; CSS
		// clockwise from the top.
		css = append(css, "mask-image:linear-gradient("+strconv.FormatFloat(90-it.FadeAngle, 'f', 1, 64)+"deg,#000,transparent)")
	}
	fmt.Fprintf(&w.b, `<div class="bx" style="%s">`, strings.Join(css, ";"))
	if it.Path != "" && (it.Fill != "" || it.Stroke != "") {
		fill, stroke := orCSS(it.Fill, "none"), orCSS(it.Stroke, "none")
		fmt.Fprintf(&w.b, `<svg viewBox="%s %s %s %s" preserveAspectRatio="none"><path d="%s" fill="%s" stroke="%s" stroke-width="%s"/></svg>`,
			num(b.X), num(b.Y), num(max(b.W, 1)), num(max(b.H, 1)), it.Path, fill, stroke, num(it.StrokeWidth))
	}
	if it.Image != nil {
		w.image(it.Image, b)
	}
	if it.Text != nil {
		w.text(it.Text)
	}
	w.b.WriteString(`</div></div>`)
}

func num4(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

// image draws an embedded picture where it sits in its frame, clipped by
// the frame, or a box naming a linked one.
func (w *layoutWriter) image(img *parser.IDMLImage, frame parser.IDMLBox) {
	if img.Data == nil {
		name := img.Link
		if name == "" {
			name = "Picture"
		}
		fmt.Fprintf(&w.b, `<div class="ph">%s</div>`, html.EscapeString(name))
		return
	}
	class := w.imageClass(img, img.ContentType, img.Data)
	box := img.Box
	if box.W <= 0 || box.H <= 0 {
		box = frame
	}
	fmt.Fprintf(&w.b, `<div style="position:absolute;inset:0;overflow:hidden"><div class="pic %s" style="left:%s;top:%s;width:%s;height:%s"></div></div>`,
		class, w.cqw(box.X-frame.X), w.cqw(box.Y-frame.Y), w.cqw(box.W), w.cqw(box.H))
}

var valignCSS = map[string]string{"top": "flex-start", "center": "center", "bottom": "flex-end", "justify": "space-between"}

func (w *layoutWriter) text(t *parser.IDMLText) {
	in := t.Insets
	css := []string{
		"padding:" + w.cqw(in[0]) + " " + w.cqw(in[3]) + " " + w.cqw(in[2]) + " " + w.cqw(in[1]),
		"justify-content:" + orCSS(valignCSS[t.VAlign], "flex-start"),
	}
	// The editor marks a frame whose text does not fit, as InDesign does, but
	// not a frame of a thread (the whole story is drawn in one of them) or one
	// set in columns (balanced here, filled one by one in InDesign).
	off := ""
	if t.Threaded || t.Columns > 1 {
		off = ` data-overset="off"`
	}
	fmt.Fprintf(&w.b, `<div class="tx"%s style="%s">`, off, strings.Join(css, ";"))
	if t.Columns > 1 {
		fmt.Fprintf(&w.b, `<div style="column-count:%d;column-gap:%s">`, t.Columns, w.cqw(t.ColumnGap))
	}
	w.paragraphs(t.Paragraphs)
	if t.Columns > 1 {
		w.b.WriteString(`</div>`)
	}
	w.b.WriteString(`</div>`)
}

func (w *layoutWriter) paragraphs(ps []parser.IDMLParagraph) {
	for _, p := range ps {
		if !w.room(0) {
			return
		}
		w.paragraph(p)
	}
}

func (w *layoutWriter) paragraph(p parser.IDMLParagraph) {
	if p.Table != nil {
		w.table(p.Table)
		return
	}
	css := []string{"text-align:" + orCSS(p.Align, "left")}
	if p.SpaceBefore > 0 {
		css = append(css, "margin-top:"+w.cqw(p.SpaceBefore))
	}
	if p.SpaceAfter > 0 {
		css = append(css, "margin-bottom:"+w.cqw(p.SpaceAfter))
	}
	if p.LeftIndent != 0 {
		css = append(css, "padding-left:"+w.cqw(p.LeftIndent))
	}
	if p.RightIndent != 0 {
		css = append(css, "padding-right:"+w.cqw(p.RightIndent))
	}
	if p.FirstIndent != 0 {
		css = append(css, "text-indent:"+w.cqw(p.FirstIndent))
	}
	// A line is as tall as the largest leading on it, as in InDesign: each
	// run carries its own, and the paragraph adds none of its own.
	if len(p.Runs) > 0 {
		css = append(css, "line-height:0")
	} else if p.Leading > 0 {
		css = append(css, "line-height:"+w.cqw(p.Leading))
	}
	fmt.Fprintf(&w.b, `<p style="%s">`, strings.Join(css, ";"))
	if len(p.Runs) == 0 {
		w.b.WriteString(`<br>`)
	}
	for _, r := range p.Runs {
		if !w.room(htmlGrowth * (len(r.Text) + len(r.Font))) {
			break
		}
		if r.Break {
			// The break's leading counts for the line it ends.
			fmt.Fprintf(&w.b, `<span style="line-height:%s"><br></span>`, w.lineHeight(r))
			continue
		}
		fmt.Fprintf(&w.b, `<span style="%s">%s</span>`, w.runCSS(r), html.EscapeString(r.Text))
	}
	w.b.WriteString(`</p>`)
	w.paragraphs(p.Inline)
}

// lineHeight is a run's leading, or InDesign's automatic leading: 120% of
// its size.
func (w *layoutWriter) lineHeight(r parser.IDMLRun) string {
	if r.Leading > 0 {
		return w.cqw(r.Leading)
	}
	return w.cqw(r.Size * 1.2)
}

func (w *layoutWriter) runCSS(r parser.IDMLRun) string {
	size := r.Size
	css := []string{}
	if r.Baseline != 0 {
		size *= 0.6
		css = append(css, map[int]string{1: "vertical-align:super", -1: "vertical-align:sub"}[r.Baseline])
	}
	css = append(css, "font-size:"+w.cqw(size))
	if r.Baseline == 0 {
		// A raised or lowered run never makes its line taller.
		css = append(css, "line-height:"+w.lineHeight(r))
	}
	if r.Weight != 0 && r.Weight != 400 {
		css = append(css, "font-weight:"+strconv.Itoa(r.Weight))
	}
	if r.Tracking != 0 {
		css = append(css, "letter-spacing:"+strconv.FormatFloat(r.Tracking/1000, 'f', 3, 64)+"em")
	}
	if r.Italic {
		css = append(css, "font-style:italic")
	}
	var deco []string
	if r.Underline {
		deco = append(deco, "underline")
	}
	if r.Strike {
		deco = append(deco, "line-through")
	}
	if len(deco) > 0 {
		css = append(css, "text-decoration:"+strings.Join(deco, " "))
	}
	if r.Caps {
		css = append(css, "text-transform:uppercase")
	}
	if r.Color != "" {
		css = append(css, "color:"+r.Color)
	}
	if r.Font != "" {
		css = append(css, "font-family:"+cssString(r.Font)+","+fallbackFont(r.Font))
	}
	return html.EscapeString(strings.Join(css, ";"))
}

// serifFont matches the names of common serif typefaces; any other font
// falls back to a sans serif, as most layouts set their text in one.
var serifFont = regexp.MustCompile(`(?i)minion|times|garamond|georgia|caslon|baskerville|bodoni|palatino|cambria|didot|playfair|merriweather|lora|serif`)

// fallbackFont is the generic family a browser uses when it lacks the
// document's font.
func fallbackFont(font string) string {
	if serifFont.MatchString(font) && !strings.Contains(strings.ToLower(font), "sans") {
		return "Georgia,serif"
	}
	return `"Helvetica Neue",Arial,sans-serif`
}

func (w *layoutWriter) table(t *parser.IDMLTable) {
	w.b.WriteString(`<table>`)
	if len(t.Columns) > 0 {
		w.b.WriteString(`<colgroup>`)
		for _, c := range t.Columns {
			fmt.Fprintf(&w.b, `<col style="width:%s">`, w.cqw(c))
		}
		w.b.WriteString(`</colgroup>`)
	}
	for _, row := range t.Rows {
		if !w.room(0) {
			break
		}
		w.b.WriteString(`<tr>`)
		for _, c := range row {
			w.b.WriteString(`<td`)
			if c.ColSpan > 1 {
				fmt.Fprintf(&w.b, ` colspan="%d"`, c.ColSpan)
			}
			if c.RowSpan > 1 {
				fmt.Fprintf(&w.b, ` rowspan="%d"`, c.RowSpan)
			}
			if c.Fill != "" {
				fmt.Fprintf(&w.b, ` style="background:%s"`, c.Fill)
			}
			w.b.WriteString(`>`)
			w.paragraphs(c.Paragraphs)
			w.b.WriteString(`</td>`)
		}
		w.b.WriteString(`</tr>`)
	}
	w.b.WriteString(`</table>`)
}
