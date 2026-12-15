package preview

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"

	"openloc/internal/parser"
)

// deckStyle lays the slides out one under the other, each scaled to the
// pane. A slide is a size container, so every length inside it is in cqw:
// a share of the slide's width, which keeps the layout as the deck has it
// at any pane width.
const deckStyle = `body{margin:0;background:#e5e7eb;font-family:Calibri,Carlito,"Segoe UI",sans-serif}` +
	`.deck{padding:16px;display:flex;flex-direction:column;align-items:center;gap:20px}` +
	`.wrap{width:100%;max-width:1100px}` +
	`.cap{font:12px system-ui,sans-serif;color:#57606a;margin:0 0 4px}` +
	`.slide{position:relative;width:100%;container-type:inline-size;overflow:hidden;background:#fff;box-shadow:0 1px 3px rgba(0,0,0,.25)}` +
	`.sh{position:absolute;box-sizing:border-box}` +
	`.tx{position:absolute;inset:0;display:flex;flex-direction:column;box-sizing:border-box;white-space:pre-wrap;overflow-wrap:break-word;line-height:1.2}` +
	`.tx p{margin:0}.bu{display:inline-block;text-indent:0}` +
	`.sh table{width:100%;height:100%;border-collapse:collapse;table-layout:fixed}` +
	`.sh td{border:1px solid #9ca3af;padding:0}` +
	`.tc{box-sizing:border-box;white-space:pre-wrap;overflow-wrap:break-word;line-height:1.2}.tc p{margin:0}` +
	`.loose{margin-top:6px;background:#fff;border:1px dashed #d0d7de;padding:6px 10px}` +
	`.notes{margin-top:6px;background:#fff;border:1px solid #d0d7de;border-radius:4px;padding:6px 10px;font:12px/1.5 system-ui,sans-serif;white-space:pre-wrap}` +
	`.notes p{margin:0}`

// RenderPPTX draws a deck: each slide with its shapes, pictures and tables
// at their place, its text in its own fonts and colours, and its speaker
// notes under it. Charts and other embedded objects show as empty boxes.
func RenderPPTX(ctx context.Context, content []byte) (Document, error) {
	deck, ok, err := readLayout(ctx, parser.ErrPPTXTooLarge, func(ctx context.Context) (parser.PPTXDeck, error) {
		return parser.ReadPPTXLayout(ctx, content)
	})
	if err != nil {
		return Document{}, err
	}
	if !ok {
		return Document{Kind: KindUnavailable, Reason: TooLargeReason}, nil
	}
	if deck.Width <= 0 || deck.Height <= 0 {
		return Document{}, fmt.Errorf("preview: deck has no slide size")
	}
	d := deckWriter{width: float64(deck.Width)}
	d.b.WriteString(`<div class="deck">`)
	for i, s := range deck.Slides {
		d.slide(i+1, s, deck)
		if !d.room(0) {
			return Document{Kind: KindUnavailable, Reason: TooLargeReason}, nil
		}
	}
	d.b.WriteString(`</div>`)
	return Document{Kind: KindHTML, HTML: d.html(deckStyle)}, nil
}

type deckWriter struct {
	layoutPage
	width float64
}

// cqw is a length in EMU as a share of the slide's width.
func (d *deckWriter) cqw(emu float64) string {
	return strconv.FormatFloat(emu/d.width*100, 'f', 3, 64) + "cqw"
}

// pt is a length in points as a share of the slide's width.
func (d *deckWriter) pt(points float64) string { return d.cqw(points * 12700) }

func (d *deckWriter) slide(n int, s parser.PPTXSlide, deck parser.PPTXDeck) {
	caption := "Slide " + strconv.Itoa(n)
	if s.Hidden {
		caption += " (hidden)"
	}
	class, bg := d.fill(s.Background, "cover")
	fmt.Fprintf(&d.b, `<div class="wrap"><p class="cap">%s</p><div class="slide%s" style="aspect-ratio:%d/%d;%s">`,
		caption, class, deck.Width, deck.Height, bg)
	for _, sh := range s.Shapes {
		if !d.room(0) {
			break
		}
		d.shape(sh)
	}
	d.b.WriteString(`</div>`)
	// Text with no place on the slide still shows, so each segment can be
	// found and clicked.
	if len(s.Unplaced) > 0 {
		d.b.WriteString(`<div class="loose slide">`)
		for _, t := range s.Unplaced {
			if !d.room(0) {
				break
			}
			t.Anchor = "t"
			d.text(&t, "tc")
		}
		d.b.WriteString(`</div>`)
	}
	if len(s.Notes) > 0 {
		d.b.WriteString(`<div class="notes">`)
		for _, p := range s.Notes {
			d.b.WriteString(`<p>`)
			for _, r := range p.Runs {
				if !d.room(htmlGrowth * len(r.Text)) {
					break
				}
				if r.Break {
					d.b.WriteString(`<br>`)
				} else {
					d.b.WriteString(html.EscapeString(r.Text))
				}
			}
			d.b.WriteString(`</p>`)
		}
		d.b.WriteString(`</div>`)
	}
	d.b.WriteString(`</div>`)
}

func (d *deckWriter) shape(sh parser.PPTXShape) {
	css := []string{
		"left:" + d.cqw(float64(sh.X)), "top:" + d.cqw(float64(sh.Y)),
		"width:" + d.cqw(float64(sh.W)), "height:" + d.cqw(float64(sh.H)),
	}
	class, fill := d.fill(sh.Fill, "100% 100%")
	if fill != "" {
		css = append(css, fill)
	}
	if sh.LineColor != "" && sh.LineWidth > 0 {
		css = append(css, "border:"+d.cqw(float64(sh.LineWidth))+" solid "+sh.LineColor)
	}
	switch {
	case sh.Ellipse:
		css = append(css, "border-radius:50%")
	case sh.Rounded:
		css = append(css, "border-radius:"+d.cqw(float64(min(sh.W, sh.H))/6))
	}
	var transform []string
	if sh.Rotation != 0 {
		transform = append(transform, "rotate("+strconv.FormatFloat(sh.Rotation, 'f', 2, 64)+"deg)")
	}
	if sh.FlipH {
		transform = append(transform, "scaleX(-1)")
	}
	if sh.FlipV {
		transform = append(transform, "scaleY(-1)")
	}
	if len(transform) > 0 {
		css = append(css, "transform:"+strings.Join(transform, " "))
	}
	fmt.Fprintf(&d.b, `<div class="sh%s" style="%s">`, class, strings.Join(css, ";"))
	switch {
	case sh.Table != nil:
		d.table(sh.Table)
	case sh.Text != nil:
		d.text(sh.Text, "tx")
	}
	d.b.WriteString(`</div>`)
}

func (d *deckWriter) table(t *parser.PPTXTable) {
	d.b.WriteString(`<table><colgroup>`)
	for _, w := range t.Cols {
		if !d.room(0) {
			break
		}
		fmt.Fprintf(&d.b, `<col style="width:%s">`, d.cqw(float64(w)))
	}
	d.b.WriteString(`</colgroup>`)
	for _, row := range t.Rows {
		if !d.room(0) {
			break
		}
		fmt.Fprintf(&d.b, `<tr style="height:%s">`, d.cqw(float64(row.Height)))
		for _, c := range row.Cells {
			if c.Merged || !d.room(0) {
				continue
			}
			d.b.WriteString(`<td`)
			if c.ColSpan > 1 {
				fmt.Fprintf(&d.b, ` colspan="%d"`, c.ColSpan)
			}
			if c.RowSpan > 1 {
				fmt.Fprintf(&d.b, ` rowspan="%d"`, c.RowSpan)
			}
			css := []string{}
			if c.Fill != "" {
				css = append(css, "background:"+c.Fill)
			}
			if c.Text != nil {
				css = append(css, "vertical-align:"+orCSS(verticalCSS[c.Text.Anchor], "top"))
			}
			fmt.Fprintf(&d.b, ` style="%s">`, strings.Join(css, ";"))
			if c.Text != nil {
				d.text(c.Text, "tc")
			}
			d.b.WriteString(`</td>`)
		}
		d.b.WriteString(`</tr>`)
	}
	d.b.WriteString(`</table>`)
}

var anchorCSS = map[string]string{"t": "flex-start", "ctr": "center", "b": "flex-end"}

var verticalCSS = map[string]string{"t": "top", "ctr": "middle", "b": "bottom"}

var alignCSS = map[string]string{"l": "left", "ctr": "center", "r": "right", "just": "justify", "dist": "justify"}

func (d *deckWriter) text(t *parser.PPTXText, class string) {
	css := []string{
		"padding:" + d.cqw(float64(t.Insets[1])) + " " + d.cqw(float64(t.Insets[2])) + " " +
			d.cqw(float64(t.Insets[3])) + " " + d.cqw(float64(t.Insets[0])),
		"justify-content:" + orCSS(anchorCSS[t.Anchor], "flex-start"),
	}
	if t.NoWrap {
		css = append(css, "white-space:pre")
	}
	fmt.Fprintf(&d.b, `<div class="%s" style="%s">`, class, strings.Join(css, ";"))
	for _, p := range t.Paragraphs {
		if !d.room(htmlGrowth * len(p.Bullet)) {
			break
		}
		d.paragraph(p)
	}
	d.b.WriteString(`</div>`)
}

func (d *deckWriter) paragraph(p parser.PPTXParagraph) {
	css := []string{"text-align:" + orCSS(alignCSS[p.Align], "left"), "font-size:" + d.pt(p.Size)}
	if p.MarginLeft != 0 {
		css = append(css, "padding-left:"+d.cqw(float64(p.MarginLeft)))
	}
	if p.Indent != 0 {
		css = append(css, "text-indent:"+d.cqw(float64(p.Indent)))
	}
	if p.SpaceBefore > 0 {
		css = append(css, "margin-top:"+d.pt(p.SpaceBefore))
	}
	if p.SpaceAfter > 0 {
		css = append(css, "margin-bottom:"+d.pt(p.SpaceAfter))
	}
	if p.LineSpacing > 0 {
		css = append(css, "line-height:"+strconv.FormatFloat(p.LineSpacing/100*1.2, 'f', 3, 64))
	}
	fmt.Fprintf(&d.b, `<p style="%s">`, strings.Join(css, ";"))
	if p.Bullet != "" {
		width := ""
		if p.Indent < 0 {
			width = "width:" + d.cqw(float64(-p.Indent))
		}
		fmt.Fprintf(&d.b, `<span class="bu" style="%s">%s</span>`, width, html.EscapeString(p.Bullet))
	}
	if len(p.Runs) == 0 {
		d.b.WriteString(`<br>`)
	}
	for _, r := range p.Runs {
		if !d.room(htmlGrowth * (len(r.Text) + len(r.Font) + len(r.Color))) {
			break
		}
		if r.Break {
			d.b.WriteString(`<br>`)
			continue
		}
		fmt.Fprintf(&d.b, `<span style="%s">%s</span>`, d.runCSS(r), html.EscapeString(r.Text))
	}
	d.b.WriteString(`</p>`)
}

func (d *deckWriter) runCSS(r parser.PPTXRun) string {
	css := []string{"font-size:" + d.pt(r.Size)}
	if r.Bold {
		css = append(css, "font-weight:bold")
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
	if r.Color != "" {
		css = append(css, "color:"+r.Color)
	}
	if r.Font != "" {
		css = append(css, "font-family:"+cssString(r.Font)+",Calibri,Carlito,sans-serif")
	}
	switch {
	case r.Baseline > 0:
		css = append(css, "vertical-align:super")
	case r.Baseline < 0:
		css = append(css, "vertical-align:sub")
	}
	return html.EscapeString(strings.Join(css, ";"))
}

// fill is a fill as a class (" imgN" for a picture) and inline CSS; size is
// how a picture fills the box.
func (d *deckWriter) fill(f parser.PPTXFill, size string) (class, css string) {
	switch {
	case f.Image != nil:
		return " " + d.imageClass(f.Image, f.Image.ContentType, f.Image.Data), "background-position:center;background-repeat:no-repeat;background-size:" + size
	case f.Color != "":
		return "", "background:" + f.Color
	}
	return "", ""
}

func orCSS(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
