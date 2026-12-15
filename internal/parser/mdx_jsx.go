package parser

import "strings"

// mdxTextAttrs are the JSX attributes whose string values are text a reader
// sees. Others (href, src, id, className …) are code and stay as they are.
var mdxTextAttrs = map[string]bool{
	"title": true, "description": true, "subtitle": true, "alt": true, "aria-label": true,
	"placeholder": true, "label": true, "caption": true,
	"successMessage": true, "messagePlaceholder": true,
}

// mdxInlineTags are the HTML elements that sit inside a run of text: the
// text around them is one unit, with the tags in it.
var mdxInlineTags = map[string]bool{
	"a": true, "abbr": true, "b": true, "br": true, "code": true, "em": true, "i": true,
	"kbd": true, "mark": true, "q": true, "s": true, "small": true, "span": true,
	"strong": true, "sub": true, "sup": true, "u": true,
}

// jsx reads the JSX that starts at offset p: its tags, with their text
// attributes, and the text between them. It reads to the end of the line
// it is on when outside a tag, expression or <style>/<script> element, and
// returns that offset.
func (s *mdxScan) jsx(p int) int {
	src := s.src
	run := -1 // where the open text run starts
	// pending are the text attributes of the run's inline tags. A run with
	// words carries its tags whole, so they are dropped; a run of tags alone
	// is no unit, so they are kept.
	var pending []mdxUnit
	endRun := func(at int) {
		if run >= 0 {
			if start, end := trimRange(src, run, at); hasWordChar(src[start:end]) {
				s.add(start, end, mdxText)
			} else {
				s.units = append(s.units, pending...)
			}
			run, pending = -1, nil
		}
	}
	for p < len(src) {
		switch c := src[p]; {
		case c == '\n':
			endRun(p)
			return p
		case c == '{':
			// An expression is part of the text around it, like an inline tag.
			if run < 0 {
				run = p
			}
			p = skipExpr(src, p)
		case isJSXStart(src, p):
			name, closing := tagName(src, p)
			n := len(s.units)
			end := s.tag(p, true)
			if mdxInlineTags[name] {
				// An inline tag travels inside its text run.
				pending = append(pending, s.units[n:]...)
				s.units = s.units[:n]
				if run < 0 {
					run = p
				}
				p = end
				continue
			}
			endRun(p)
			p = end
			if !closing && (name == "style" || name == "script") && !strings.HasSuffix(src[:end], "/>") {
				p = skipRawElement(src, p, name)
			}
		default:
			if run < 0 && c != ' ' && c != '\t' && c != '\r' {
				run = p
			}
			p++
		}
	}
	endRun(p)
	return p
}

// tagName returns the name of the tag at p and whether it is a closing tag.
func tagName(src string, p int) (string, bool) {
	p++
	closing := p < len(src) && src[p] == '/'
	if closing {
		p++
	}
	start := p
	for p < len(src) && (isASCIILetter(src[p]) || src[p] >= '0' && src[p] <= '9' || src[p] == '.' || src[p] == '-' || src[p] == '_' || src[p] == ':') {
		p++
	}
	return src[start:p], closing
}

// tag reads the tag at p, adding its text attributes when attrs is set, and
// returns the offset after its ">". A tag the text ends inside sets s.cut.
func (s *mdxScan) tag(p int, attrs bool) int {
	end, cut := walkTag(s.src, p, func(a jsxAttr) {
		if attrs && a.quote != 0 && mdxTextAttrs[a.name] {
			kind := mdxAttrDouble
			if a.quote == '\'' {
				kind = mdxAttrSingle
			}
			s.addExact(a.start, a.end, kind)
		}
	})
	if cut {
		s.cut = true
	}
	return end
}

// jsxAttr is one attribute of a JSX tag. A string value is src[start:end],
// inside its quote; an expression value has quote 0 and expr set; a bare
// attribute has neither.
type jsxAttr struct {
	name       string
	start, end int
	quote      byte
	expr       bool
}

// walkTag reads the tag at p, calling attr for each attribute, and returns
// the offset after its ">", and cut when the text ends inside the tag.
func walkTag(src string, p int, attr func(jsxAttr)) (int, bool) {
	p++
	for p < len(src) && src[p] != '>' && !isSpace(src[p]) && src[p] != '/' {
		p++
	}
	for p < len(src) {
		switch c := src[p]; {
		case c == '>':
			return p + 1, false
		case c == '{':
			p = skipExpr(src, p)
		case isSpace(c) || c == '/':
			p++
		default:
			start := p
			for p < len(src) && !isSpace(src[p]) && src[p] != '=' && src[p] != '>' && src[p] != '/' && src[p] != '{' {
				p++
			}
			a := jsxAttr{name: src[start:p]}
			if p < len(src) && src[p] == '=' {
				p++
				if p < len(src) && (src[p] == '"' || src[p] == '\'') {
					q := src[p]
					end := strings.IndexByte(src[p+1:], q)
					if end < 0 {
						return len(src), true
					}
					a.start, a.end, a.quote = p+1, p+1+end, q
					p += end + 2
				} else if p < len(src) && src[p] == '{' {
					a.expr = true
					p = skipExpr(src, p)
				}
			}
			attr(a)
		}
	}
	return p, true
}

// addExact adds the unit in [start, end) without trimming it: an attribute
// value is replaced whole.
func (s *mdxScan) addExact(start, end int, kind mdxKind) {
	if !hasWordChar(s.src[start:end]) || strings.Contains(s.src[start:end], "\n") {
		return
	}
	s.units = append(s.units, mdxUnit{rng: TextRange{Start: start, End: end}, text: s.src[start:end], kind: kind})
}

// skipExpr returns the offset after the { } expression at p, skipping the
// strings, template literals and comments in it.
func skipExpr(src string, p int) int {
	depth := 0
	for p < len(src) {
		switch c := src[p]; c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return p + 1
			}
		case '"', '`':
			p = skipString(src, p)
			continue
		case '\'':
			// An apostrophe after a letter is in a word ("Don't" in JSX text),
			// not the start of a string.
			if p == 0 || !isASCIILetter(src[p-1]) {
				p = skipString(src, p)
				continue
			}
		case '/':
			if strings.HasPrefix(src[p:], "/*") {
				if end := strings.Index(src[p+2:], "*/"); end >= 0 {
					p += end + 4
					continue
				}
				return len(src)
			}
			if strings.HasPrefix(src[p:], "//") {
				if end := strings.IndexByte(src[p:], '\n'); end >= 0 {
					p += end
					continue
				}
				return len(src)
			}
		}
		p++
	}
	return p
}

// skipString returns the offset after the JavaScript string at p.
func skipString(src string, p int) int {
	q := src[p]
	for p++; p < len(src); p++ {
		switch src[p] {
		case '\\':
			p++
		case q:
			return p + 1
		case '\n':
			if q != '`' {
				return p
			}
		}
	}
	return p
}

// skipRawElement returns the offset after </name>, the end of a <style> or
// <script> element whose content is code.
func skipRawElement(src string, p int, name string) int {
	end := strings.Index(src[p:], "</"+name)
	if end < 0 {
		return len(src)
	}
	p += end
	if gt := strings.IndexByte(src[p:], '>'); gt >= 0 {
		return p + gt + 1
	}
	return len(src)
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// esmEnd returns the end of the import/export block that starts at p: the
// first blank line outside its brackets, strings and comments, or the end of
// the file.
func esmEnd(src string, p int) int {
	depth := 0
	for p < len(src) {
		switch c := src[p]; c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '"', '\'', '`':
			p = skipString(src, p)
			continue
		case '/':
			if strings.HasPrefix(src[p:], "/*") {
				end := strings.Index(src[p+2:], "*/")
				if end < 0 {
					return len(src)
				}
				p += end + 4
				continue
			}
			if strings.HasPrefix(src[p:], "//") {
				end := strings.IndexByte(src[p:], '\n')
				if end < 0 {
					return len(src)
				}
				p += end
				continue
			}
		case '\n':
			if depth == 0 && strings.TrimSpace(firstLine(src[p+1:])) == "" {
				return p + 1
			}
		}
		p++
	}
	return p
}

func firstLine(s string) string {
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		return s[:nl]
	}
	return s
}
