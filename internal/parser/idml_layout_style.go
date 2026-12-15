package parser

import (
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
)

// Resources/Graphic.xml holds the swatches page items and text name, and
// Resources/Styles.xml the paragraph, character and object styles. A style
// names the style it is based on; what it sets wins over that style.

// idmlStyles indexes a document's styles by Self.
type idmlStyles struct {
	src    string
	byName map[string]*xmlNode
	cache  map[string]map[string]string
}

// idmlStyleProps are the Properties children a style or a range sets as
// text, not as attributes.
var idmlStyleProps = map[string]bool{"AppliedFont": true, "Leading": true, "BasedOn": true}

// readResources reads the swatches and the styles. A package without them
// draws in InDesign's defaults.
func (r *idmlLayoutReader) readResources() error {
	r.colors = map[string]string{"Swatch/None": "", "Color/Paper": "#ffffff", "Swatch/Paper": "#ffffff", "Color/Black": "#000000"}
	r.styles = &idmlStyles{byName: map[string]*xmlNode{}, cache: map[string]map[string]string{}}
	if f, ok := r.pkg.entry("Resources/Graphic.xml"); ok {
		d, err := r.pkg.doc(f.Name)
		if err != nil {
			return err
		}
		r.readColors(d.root)
	}
	if f, ok := r.pkg.entry("Resources/Styles.xml"); ok {
		d, err := r.pkg.doc(f.Name)
		if err != nil {
			return err
		}
		r.styles.src = d.src
		var visit func(n *xmlNode)
		visit = func(n *xmlNode) {
			switch n.name {
			case "ParagraphStyle", "CharacterStyle", "ObjectStyle":
				r.styles.byName[n.attr("Self")] = n
			}
			for _, c := range n.children {
				visit(c)
			}
		}
		visit(d.root)
	}
	return nil
}

// readColors reads each colour, tint and gradient into a CSS colour. A
// gradient draws as its first stop.
func (r *idmlLayoutReader) readColors(root *xmlNode) {
	tints := map[string][2]string{}
	gradients := map[string]string{}
	for _, n := range root.children {
		switch n.name {
		case "Color":
			if css, ok := idmlColorCSS(n.attr("Space"), n.attr("ColorValue")); ok {
				r.colors[n.attr("Self")] = css
			}
		case "Tint":
			tints[n.attr("Self")] = [2]string{n.attr("BaseColor"), n.attr("TintValue")}
		case "Gradient":
			if stop := xmlChild(n, "GradientStop"); stop != nil {
				gradients[n.attr("Self")] = stop.attr("StopColor")
			}
		}
	}
	for self, t := range tints {
		r.colors[self] = idmlTint(r.colors[t[0]], t[1])
	}
	for self, stop := range gradients {
		r.colors[self] = r.colors[stop]
	}
}

// color is the CSS colour of a swatch, lightened by a tint in percent
// ("-1" or "" for none); "" for no colour.
func (r *idmlLayoutReader) color(swatch, tint string) string {
	return idmlTint(r.colors[swatch], tint)
}

func idmlTint(css, tint string) string {
	t, err := strconv.ParseFloat(tint, 64)
	if css == "" || err != nil || t < 0 || t >= 100 {
		return css
	}
	var rgb [3]int
	if _, err := fmt.Sscanf(css, "#%02x%02x%02x", &rgb[0], &rgb[1], &rgb[2]); err != nil {
		return css
	}
	for i := range rgb {
		rgb[i] = int(math.Round(255 - (255-float64(rgb[i]))*t/100))
	}
	return fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
}

// idmlColorCSS converts a colour value in its space to a CSS colour: RGB in
// 0-255, CMYK in percent, Lab as L, a, b.
func idmlColorCSS(space, value string) (string, bool) {
	v, ok := idmlParseFloats(value)
	if !ok {
		return "", false
	}
	var r, g, b float64
	switch {
	case space == "RGB" && len(v) == 3:
		r, g, b = v[0], v[1], v[2]
	case space == "CMYK" && len(v) == 4:
		k := 1 - v[3]/100
		r, g, b = 255*(1-v[0]/100)*k, 255*(1-v[1]/100)*k, 255*(1-v[2]/100)*k
	case space == "LAB" && len(v) == 3:
		r, g, b = idmlLabToRGB(v[0], v[1], v[2])
	default:
		return "", false
	}
	c := func(x float64) int { return int(math.Round(math.Max(0, math.Min(255, x)))) }
	return fmt.Sprintf("#%02x%02x%02x", c(r), c(g), c(b)), true
}

// idmlLabToRGB converts CIE Lab (D50, as InDesign keeps it) to sRGB.
func idmlLabToRGB(l, a, bb float64) (float64, float64, float64) {
	fy := (l + 16) / 116
	fx, fz := fy+a/500, fy-bb/200
	inv := func(t float64) float64 {
		if t*t*t > 0.008856 {
			return t * t * t
		}
		return (t - 16.0/116) / 7.787
	}
	x, y, z := 0.9642*inv(fx), inv(fy), 0.8251*inv(fz)
	// D50 to linear sRGB (Bradford adapted).
	lr := 3.1338561*x - 1.6168667*y - 0.4906146*z
	lg := -0.9787684*x + 1.9161415*y + 0.0334540*z
	lb := 0.0719453*x - 0.2289914*y + 1.4052427*z
	gamma := func(c float64) float64 {
		if c <= 0.0031308 {
			return 255 * 12.92 * c
		}
		return 255 * (1.055*math.Pow(c, 1/2.4) - 0.055)
	}
	return gamma(lr), gamma(lg), gamma(lb)
}

// resolved returns a style's settings, the styles it is based on first.
func (s *idmlStyles) resolved(name string, depth int) map[string]string {
	if out, ok := s.cache[name]; ok {
		return out
	}
	out := map[string]string{}
	n := s.byName[name]
	if n == nil || depth > 32 {
		return out
	}
	own := idmlSettings(s.src, n)
	if base := own["BasedOn"]; base != "" && base != name {
		maps.Copy(out, s.resolved(idmlStyleRef(name, base), depth+1))
	}
	maps.Copy(out, own)
	s.cache[name] = out
	return out
}

// idmlStyleRef completes a BasedOn reference: Styles.xml writes
// "$ID/NormalParagraphStyle" for "ParagraphStyle/$ID/NormalParagraphStyle".
func idmlStyleRef(self, base string) string {
	if strings.Contains(base, "Style/") {
		return base
	}
	kind, _, _ := strings.Cut(self, "/")
	return kind + "/" + base
}

// idmlSettings reads the attributes and the text Properties a style or a
// range sets.
func idmlSettings(src string, n *xmlNode) map[string]string {
	out := map[string]string{}
	for _, a := range n.attrs {
		out[a.Name.Local] = a.Value
	}
	if props := xmlChild(n, "Properties"); props != nil && src != "" {
		for _, c := range props.children {
			if idmlStyleProps[c.name] {
				out[c.name] = strings.TrimSpace(xmlPlainText(src[c.innerStart:c.innerEnd]))
			}
		}
	}
	return out
}

// idmlMerge returns the settings of all, a later map's winning.
func idmlMerge(all ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range all {
		maps.Copy(out, m)
	}
	return out
}

// object returns an object style's settings, nil for none.
func (s *idmlStyles) object(name string) map[string]string {
	if name == "" {
		return nil
	}
	return s.resolved(name, 0)
}

// text returns the settings of a paragraph or character style, with
// InDesign's root paragraph style under a paragraph style.
func (s *idmlStyles) text(name string) map[string]string {
	if name == "" {
		return nil
	}
	if strings.HasPrefix(name, "ParagraphStyle/") {
		root := s.resolved("ParagraphStyle/$ID/[No paragraph style]", 0)
		own := s.resolved(name, 0)
		if len(root) == 0 {
			return own
		}
		return idmlMerge(root, own)
	}
	return s.resolved(name, 0)
}
