package parser

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"openloc/internal/wordseg"
)

// markSVGLines sets lineStart on every element that starts a new line of an
// SVG <text>, once per document, so every range of a text reads the same
// breaks.
//
// A new line steps down past the lowest line so far by more than half the
// font size, the larger of its own and the run's before it: Illustrator
// places each line at its own x, so a centered or right-aligned line may
// start further right, while a subscript (smaller, and moved down about a
// third of the size around it) moves less and a superscript moves up.
// Without a font size, a new line is a step down whose x goes back to, or
// left of, the last x set.
func markSVGLines(doc *xmlDoc) {
	sizes := cssFontSizes(doc)
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		if n.name == "text" {
			markTextLines(n, sizes)
			return
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(doc.root)
}

func markTextLines(text *xmlNode, sizes map[string]float64) {
	// An x or y the element does not set is 0, as in SVG.
	lastY, _ := firstNumber(text.attr("y"))
	lastX, _ := firstNumber(text.attr("x"))
	lowest := lastY
	prevSize := fontSize(text, sizes)
	var walk func(p *xmlNode)
	walk = func(p *xmlNode) {
		for _, c := range p.children {
			if y, ok := firstNumber(c.attr("y")); ok {
				x, hasX := firstNumber(c.attr("x"))
				own := fontSize(c, sizes)
				if size := max(own, prevSize); size > 0 {
					c.lineStart = y > lowest+size/2
				} else {
					c.lineStart = y > lastY && hasX && x <= lastX
				}
				lastY, lowest, prevSize = y, max(lowest, y), own
				if hasX {
					lastX = x
				}
			}
			walk(c)
		}
	}
	walk(text)
}

var (
	cssRuleRe  = regexp.MustCompile(`([^{}]+)\{([^}]*)\}`)
	cssNoiseRe = regexp.MustCompile(`<!\[CDATA\[|\]\]>|/\*[\s\S]*?\*/`)
	fontSizeRe = regexp.MustCompile(`font-size\s*:\s*([0-9.]+)\s*([a-zA-Z%]*)`)
	leadNumRe  = regexp.MustCompile(`^\s*([0-9.]+)\s*([a-zA-Z%]*)`)
)

// cssFontSizes reads the font size each class sets in the document's <style>
// elements (Illustrator writes `.st1{font-size:14px;}`, older versions
// inside CDATA), with CDATA markers and comments left out.
func cssFontSizes(doc *xmlDoc) map[string]float64 {
	sizes := map[string]float64{}
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		if n.name == "style" {
			css := cssNoiseRe.ReplaceAllString(doc.src[n.innerStart:n.innerEnd], " ")
			for _, m := range cssRuleRe.FindAllStringSubmatch(css, -1) {
				size, ok := cssNumber(fontSizeRe, m[2])
				if !ok {
					continue
				}
				for _, sel := range strings.Split(m[1], ",") {
					if name, ok := strings.CutPrefix(strings.TrimSpace(sel), "."); ok && name != "" {
						sizes[name] = size
					}
				}
			}
			return
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(doc.root)
	return sizes
}

// fontSize is the font size n is drawn at, in px: its own style or
// font-size attribute, a class's, or its parent's; 0 when nothing sets one,
// or when the nearest one is relative (em, %).
func fontSize(n *xmlNode, sizes map[string]float64) float64 {
	for m := n; m != nil; m = m.parent {
		if style := m.attr("style"); fontSizeRe.MatchString(style) {
			v, _ := cssNumber(fontSizeRe, style)
			return v
		}
		if attr := m.attr("font-size"); attr != "" {
			v, _ := cssNumber(leadNumRe, attr)
			return v
		}
		for _, class := range strings.Fields(m.attr("class")) {
			if v := sizes[class]; v > 0 {
				return v
			}
		}
	}
	return 0
}

// cssNumber reads a font size re matches in s, in px: unitless, px or pt.
// A relative size (em, %) is not read.
func cssNumber(re *regexp.Regexp, s string) (float64, bool) {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	switch strings.ToLower(m[2]) {
	case "", "px":
		return v, true
	case "pt":
		return v * 4 / 3, true
	}
	return 0, false
}

// firstNumber reads the first number of an SVG coordinate list ("0 8.6 17").
func firstNumber(v string) (float64, bool) {
	f := strings.Fields(strings.ReplaceAll(v, ",", " "))
	if len(f) == 0 {
		return 0, false
	}
	x, err := strconv.ParseFloat(f[0], 64)
	return x, err == nil
}

// lineNeedsSpace reports whether the line n starts needs a word break after
// the text before it: neither side has whitespace there, and neither is in
// a script written without spaces (Japanese, Chinese, Thai…) or is its
// punctuation.
func lineNeedsSpace(before, src string, n *xmlNode) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	if last == utf8.RuneError || unicode.IsSpace(last) || closesUp(last) {
		return false
	}
	first := firstTextRune(n, src)
	return first == utf8.RuneError || !unicode.IsSpace(first) && !closesUp(first)
}

// cjkPunct is CJK Symbols and Punctuation (。、「」) and the full-width forms
// (，！), which Unicode files under no script.
var cjkPunct = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x3000, Hi: 0x303F, Stride: 1},
	{Lo: 0x30FB, Hi: 0x30FB, Stride: 1}, // ・
	{Lo: 0xFF00, Hi: 0xFFEF, Stride: 1},
}}

func closesUp(r rune) bool { return wordseg.IsNoSpace(r) || unicode.Is(cjkPunct, r) }

// firstTextRune is the first character of n's text, nested tags skipped and
// character references decoded; utf8.RuneError when n has no text.
func firstTextRune(n *xmlNode, src string) rune {
	pos := n.innerStart
	for _, c := range n.children {
		if text := xmlUnescapeText(src[pos:c.outerStart]); text != "" {
			r, _ := utf8.DecodeRuneInString(text)
			return r
		}
		if r := firstTextRune(c, src); r != utf8.RuneError {
			return r
		}
		pos = c.outerEnd
	}
	r, _ := utf8.DecodeRuneInString(xmlUnescapeText(src[pos:n.innerEnd]))
	return r
}
