package parser

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// pptxTheme is what the preview reads from a master's theme: its colour
// scheme (dk1, lt1, accent1… to "rrggbb") and its heading and body fonts.
type pptxTheme struct {
	colors               map[string]string
	majorFont, minorFont string
}

// defaultClrMap is the usual mapping of a master's text and background
// colours onto the theme scheme.
var defaultClrMap = map[string]string{"bg1": "lt1", "tx1": "dk1", "bg2": "lt2", "tx2": "dk2"}

// clrMapOf reads a master's colour map.
func clrMapOf(n *xmlNode) map[string]string {
	if n == nil {
		return defaultClrMap
	}
	out := map[string]string{}
	for _, a := range n.attrs {
		out[a.Name.Local] = a.Value
	}
	return out
}

// clrMap reads a master's colour map once.
func (r *pptxLayoutReader) clrMap(master pptxPartDoc) map[string]string {
	if m, ok := r.clrMaps[master.part]; ok {
		return m
	}
	m := clrMapOf(xmlChild(master.doc.root, "clrMap"))
	r.clrMaps[master.part] = m
	return m
}

// theme reads the theme of a master once.
func (r *pptxLayoutReader) theme(masterPart string) (*pptxTheme, error) {
	if t, ok := r.themes[masterPart]; ok {
		return t, nil
	}
	t := &pptxTheme{colors: map[string]string{}}
	r.themes[masterPart] = t
	parts, err := r.pkg.relatedByType(masterPart, "/theme")
	if err != nil || len(parts) == 0 {
		return t, err
	}
	doc, err := r.pkg.doc(parts[0])
	if err != nil {
		return nil, err
	}
	elements := xmlChild(doc.root, "themeElements")
	for _, c := range xmlChild(elements, "clrScheme").childrenOrNone() {
		if v := xmlChild(c, "srgbClr").attr("val"); v != "" {
			t.colors[c.name] = v
		} else if v := xmlChild(c, "sysClr").attr("lastClr"); v != "" {
			t.colors[c.name] = v
		}
	}
	fonts := xmlChild(elements, "fontScheme")
	t.majorFont = xmlPath(fonts, "majorFont", "latin").attr("typeface")
	t.minorFont = xmlPath(fonts, "minorFont", "latin").attr("typeface")
	return t, nil
}

// font resolves a typeface, the theme's heading and body fonts included.
func (sc *pptxSlideCtx) font(face string) string {
	if sc.theme == nil {
		return face
	}
	switch {
	case strings.HasPrefix(face, "+mj"):
		return sc.theme.majorFont
	case strings.HasPrefix(face, "+mn"):
		return sc.theme.minorFont
	}
	return face
}

// pptxPresetColors are the preset colour names decks use most.
var pptxPresetColors = map[string]string{
	"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "008000", "blue": "0000FF",
	"yellow": "FFFF00", "gray": "808080", "grey": "808080", "darkGray": "A9A9A9", "lightGray": "D3D3D3",
	"orange": "FFA500", "purple": "800080", "navy": "000080",
}

// color resolves the colour element inside n (a fill, a style reference or
// a gradient stop) to a CSS colour, "" when it holds none.
func (sc *pptxSlideCtx) color(n *xmlNode) string {
	if n == nil {
		return ""
	}
	c := firstChildOf(n, "srgbClr", "sysClr", "prstClr", "schemeClr")
	if c == nil {
		return ""
	}
	var hex string
	switch c.name {
	case "srgbClr":
		hex = c.attr("val")
	case "sysClr":
		hex = c.attr("lastClr")
	case "prstClr":
		hex = pptxPresetColors[c.attr("val")]
	case "schemeClr":
		name := c.attr("val")
		if mapped, ok := sc.clrMap[name]; ok {
			name = mapped
		}
		if sc.theme != nil {
			hex = sc.theme.colors[name]
		}
	}
	return cssColor(hex, c)
}

// maxPPTXColorMods caps the modifiers a colour applies. Real colours carry
// up to four; a colour is resolved again for every run that uses it.
const maxPPTXColorMods = 16

// cssColor applies a colour's luminance, tint, shade and alpha modifiers.
func cssColor(hex string, mods *xmlNode) string {
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return ""
	}
	r, g, b := float64(v>>16&0xff)/255, float64(v>>8&0xff)/255, float64(v&0xff)/255
	alpha := 1.0
	for _, m := range mods.children[:min(len(mods.children), maxPPTXColorMods)] {
		f := float64(emuAttr(m, "val", 100000)) / 100000
		switch m.name {
		case "lumMod", "lumOff":
			h, s, l := rgbToHSL(r, g, b)
			if m.name == "lumMod" {
				l *= f
			} else {
				l += f
			}
			r, g, b = hslToRGB(h, s, math.Min(1, math.Max(0, l)))
		case "tint":
			r, g, b = r+(1-r)*(1-f), g+(1-g)*(1-f), b+(1-b)*(1-f)
		case "shade":
			r, g, b = r*f, g*f, b*f
		case "alpha":
			alpha = f
		}
	}
	to := func(x float64) int { return int(math.Round(math.Min(1, math.Max(0, x)) * 255)) }
	if alpha < 1 {
		return fmt.Sprintf("rgba(%d,%d,%d,%.2f)", to(r), to(g), to(b), alpha)
	}
	return fmt.Sprintf("#%02x%02x%02x", to(r), to(g), to(b))
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func hslToRGB(h, s, l float64) (r, g, b float64) {
	if s == 0 {
		return l, l, l
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return hue(h + 1.0/3), hue(h), hue(h - 1.0/3)
}
