package preview

import (
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"
)

// styleCache turns a cell's style id into inline CSS once per id. The
// workbook's default style (id 0) goes on every cell through the style
// sheet (base), so a cell's inline CSS holds only what differs from it.
type styleCache struct {
	f    *excelize.File
	byID map[int]string
	base []string
}

func newStyleCache(f *excelize.File) *styleCache {
	c := &styleCache{f: f, byID: map[int]string{}}
	if style, err := f.GetStyle(0); err == nil {
		c.base = styleParts(f, style)
	}
	return c
}

// baseCSS is the default style's CSS, for the style sheet's td rule.
func (c *styleCache) baseCSS() string { return strings.Join(c.base, ";") }

func (c *styleCache) css(sheet, cell string) (string, error) {
	id, err := c.f.GetCellStyle(sheet, cell)
	if err != nil {
		return "", fmt.Errorf("preview: cell style: %w", err)
	}
	if css, ok := c.byID[id]; ok {
		return css, nil
	}
	style, err := c.f.GetStyle(id)
	if err != nil {
		// A style id the workbook does not define shows the cell unstyled.
		c.byID[id] = ""
		return "", nil
	}
	var own []string
	for _, p := range styleParts(c.f, style) {
		if !slices.Contains(c.base, p) {
			own = append(own, p)
		}
	}
	css := strings.Join(own, ";")
	c.byID[id] = css
	return css, nil
}

// styleParts covers what changes how text fits a cell: font, weight, slant,
// alignment, wrapping, fill and borders.
func styleParts(f *excelize.File, s *excelize.Style) []string {
	var parts []string
	if font := s.Font; font != nil {
		if font.Bold {
			parts = append(parts, "font-weight:bold")
		}
		if font.Italic {
			parts = append(parts, "font-style:italic")
		}
		if font.Underline != "" || font.Strike {
			deco := []string{}
			if font.Underline != "" {
				deco = append(deco, "underline")
			}
			if font.Strike {
				deco = append(deco, "line-through")
			}
			parts = append(parts, "text-decoration:"+strings.Join(deco, " "))
		}
		if font.Size > 0 {
			parts = append(parts, fmt.Sprintf("font-size:%gpt", font.Size))
		}
		if font.Family != "" {
			parts = append(parts, "font-family:"+cssString(font.Family))
		}
		if hex := cssColor(f.GetBaseColor(font.Color, font.ColorIndexed, font.ColorTheme)); hex != "" {
			parts = append(parts, "color:"+hex)
		}
	}
	if s.Fill.Type == "pattern" && s.Fill.Pattern == 1 && len(s.Fill.Color) > 0 {
		if hex := cssColor(s.Fill.Color[0]); hex != "" {
			parts = append(parts, "background:"+hex)
		}
	}
	if a := s.Alignment; a != nil {
		switch a.Horizontal {
		case "center", "centerContinuous":
			parts = append(parts, "text-align:center")
		case "right":
			parts = append(parts, "text-align:right")
		case "justify", "distributed":
			parts = append(parts, "text-align:justify")
		}
		switch a.Vertical {
		case "top":
			parts = append(parts, "vertical-align:top")
		case "center":
			parts = append(parts, "vertical-align:middle")
		}
		if a.WrapText {
			parts = append(parts, "white-space:pre-wrap", "word-break:break-word")
		}
	}
	for _, b := range s.Border {
		side := map[string]string{"left": "left", "right": "right", "top": "top", "bottom": "bottom"}[b.Type]
		if side == "" || b.Style == 0 {
			continue
		}
		color := cssColor(b.Color)
		if color == "" {
			color = "#000"
		}
		width := "1px"
		if b.Style == 2 || b.Style == 5 || b.Style == 8 {
			width = "2px"
		}
		parts = append(parts, fmt.Sprintf("border-%s:%s solid %s", side, width, color))
	}
	return parts
}

// cssColor turns an Excel RGB or ARGB hex value into a CSS color; anything
// else is no color.
func cssColor(v string) string {
	v = strings.TrimPrefix(v, "#")
	if len(v) == 8 {
		v = v[2:]
	}
	if len(v) != 6 {
		return ""
	}
	for _, r := range v {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return ""
		}
	}
	return "#" + v
}

// cssString quotes a font family name for a style attribute.
func cssString(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r == ';' || r == '<' || r == '>' || r < ' ' {
			return -1
		}
		return r
	}, s)
	return `"` + s + `"`
}
