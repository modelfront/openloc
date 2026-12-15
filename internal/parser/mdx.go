package parser

import (
	"fmt"
	"strings"
	"unicode"
)

// MDX parses MDX pages: Markdown with YAML front matter, ESM import/export
// lines and JSX elements. Its segments are the front matter's title and
// description, the Markdown blocks, the text inside JSX elements and the JSX
// text attributes (mdxTextAttrs). Imports, code, styles, comments,
// expressions in { } and every other attribute are kept as they are.
//
// Reconstruct writes each translation over its source text and leaves every
// other byte of the file untouched, so a JSX page keeps compiling.
type MDX struct{}

// mdxKind says how a unit's translation is written back.
type mdxKind int

const (
	mdxText       mdxKind = iota // Markdown or JSX text, written as is
	mdxLine                      // a heading: one line
	mdxCell                      // a table cell: one line, | escaped
	mdxAttrDouble                // a JSX attribute in "…"
	mdxAttrSingle                // a JSX attribute in '…'
	mdxYAMLPlain                 // a front matter value without quotes
	mdxYAMLDouble                // a front matter value in "…"
	mdxYAMLSingle                // a front matter value in '…'
)

// mdxUnit is one translatable text: its byte range in the file, its text and
// how a translation is written back.
type mdxUnit struct {
	rng  TextRange
	text string
	kind mdxKind
	// prefix starts each new line of a translated paragraph: the "> " of a
	// blockquote, or the indent that keeps a line in its list item.
	prefix string
}

func (MDX) Parse(content []byte) ([]Segment, error) {
	units := mdxUnits(string(content))
	segs := make([]Segment, 0, len(units))
	for i, u := range units {
		segs = append(segs, Segment{Key: fmt.Sprintf("block:%d", i+1), Text: u.text, Position: i})
	}
	return segs, nil
}

func (MDX) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	src := string(original)
	var edits []spliceEdit
	for i, u := range mdxUnits(src) {
		tr, ok := translations[fmt.Sprintf("block:%d", i+1)]
		if !ok || tr == u.text {
			continue
		}
		text := mdxEncode(u.kind, tr)
		if u.kind == mdxText || u.kind == mdxLine || u.kind == mdxCell {
			text = mdxEscapeText(text, u.text)
		}
		if u.prefix != "" {
			text = strings.ReplaceAll(text, "\n", "\n"+u.prefix)
		}
		edits = append(edits, spliceEdit{rng: u.rng, text: text})
	}
	return []byte(splice(src, edits)), nil
}

// mdxEncode writes a translation for its place in the file.
func mdxEncode(kind mdxKind, s string) string {
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	switch kind {
	case mdxLine:
		return oneLine(s)
	case mdxCell:
		return strings.ReplaceAll(oneLine(s), "|", `\|`)
	case mdxAttrDouble:
		return strings.ReplaceAll(oneLine(s), `"`, "&quot;")
	case mdxAttrSingle:
		return strings.ReplaceAll(oneLine(s), "'", "&apos;")
	case mdxYAMLPlain:
		s = oneLine(s)
		if yamlNeedsQuotes(s) {
			return yamlDoubleQuote(s)
		}
		return s
	case mdxYAMLDouble:
		q := yamlDoubleQuote(oneLine(s))
		return q[1 : len(q)-1]
	case mdxYAMLSingle:
		return strings.ReplaceAll(oneLine(s), "'", "''")
	}
	return s
}

// mdxLineInfo is one line of the file: [start, end) without its line break.
type mdxLineInfo struct{ start, end int }

func mdxLines(src string) []mdxLineInfo {
	var lines []mdxLineInfo
	for start := 0; start <= len(src); {
		nl := strings.IndexByte(src[start:], '\n')
		end := len(src)
		next := len(src) + 1
		if nl >= 0 {
			end, next = start+nl, start+nl+1
		}
		if end > start && src[end-1] == '\r' {
			end--
		}
		lines = append(lines, mdxLineInfo{start, end})
		start = next
	}
	return lines
}

// mdxUnits lists the translatable texts of src in file order.
func mdxUnits(src string) []mdxUnit {
	lines := mdxLines(src)
	s := &mdxScan{src: src}
	i := s.frontMatter(lines)
	for i < len(lines) {
		i = s.line(lines, i)
	}
	s.endPara()
	return s.units
}

// mdxScan walks the lines of a file and collects its units.
type mdxScan struct {
	src   string
	units []mdxUnit
	// para is the open paragraph: its range, and its lines' text.
	para      *TextRange
	paraLines []string
	// quote: the open paragraph is inside a blockquote.
	quote bool
	// prefix is the open paragraph's line prefix (mdxUnit.prefix).
	prefix string
	// inTable: the lines read are rows of a table.
	inTable bool
	// quoteFence is the fence of a code block open inside a blockquote.
	quoteFence string
	// quoteTag: a JSX tag inside a blockquote runs on past its line.
	quoteTag bool
	// cut: the text ended inside a tag (mdxScan.tag).
	cut bool
}

func (s *mdxScan) add(start, end int, kind mdxKind) {
	start, end = trimRange(s.src, start, end)
	s.addText(start, end, kind, s.src[start:end])
}

// addText adds the unit in [start, end) whose text is text.
func (s *mdxScan) addText(start, end int, kind mdxKind, text string) {
	if !hasWordChar(text) {
		return
	}
	s.units = append(s.units, mdxUnit{rng: TextRange{Start: start, End: end}, text: text, kind: kind})
}

func (s *mdxScan) endPara() {
	if s.para != nil && hasWordChar(strings.Join(s.paraLines, "")) {
		s.units = append(s.units, mdxUnit{rng: *s.para, text: strings.Join(s.paraLines, "\n"), kind: mdxText, prefix: s.prefix})
	}
	s.para, s.paraLines, s.quote, s.prefix = nil, nil, false, ""
}

// paraLine adds the text in [start, end) of the line that starts at
// lineStart to the open paragraph, or opens one. A line ending in a hard
// break ("  " or "\") closes the paragraph after it, so the break stays in
// the file.
func (s *mdxScan) paraLine(lineStart, start, end int, quote bool) {
	if s.para != nil && s.quote != quote {
		s.endPara()
	}
	hard := strings.HasSuffix(s.src[start:end], "  ") || strings.HasSuffix(s.src[start:end], `\`)
	if strings.HasSuffix(s.src[start:end], `\`) {
		end--
	}
	start, end = trimRange(s.src, start, end)
	if start == end {
		return
	}
	if s.para == nil {
		s.para = &TextRange{Start: start, End: end}
		s.prefix = strings.Map(func(r rune) rune {
			if r == '>' || r == '\t' {
				return r
			}
			return ' '
		}, s.src[lineStart:start])
	}
	s.para.End = end
	s.paraLines = append(s.paraLines, s.src[start:end])
	s.quote = quote
	if hard {
		s.endPara()
	}
}

// line reads the line at i and returns the index of the next line to read.
func (s *mdxScan) line(lines []mdxLineInfo, i int) int {
	l := lines[i]
	text := s.src[l.start:l.end]
	trimmed := strings.TrimSpace(text)
	indent := l.start + len(text) - len(strings.TrimLeft(text, " \t"))
	if trimmed == "" || trimmed[0] != '>' {
		s.quoteFence, s.quoteTag = "", false
	}
	if trimmed == "" || !strings.Contains(trimmed, "|") {
		s.inTable = false
	}
	switch {
	case trimmed == "":
		s.endPara()
		return i + 1
	case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
		s.endPara()
		return skipFence(s.src, lines, i, trimmed[:3])
	case s.para == nil && l.start == indent && (strings.HasPrefix(text, "import ") || strings.HasPrefix(text, "export ") || strings.HasPrefix(text, "//")):
		s.endPara()
		return lineAfter(lines, i, esmEnd(s.src, l.start))
	case trimmed[0] == '{':
		end := skipExpr(s.src, indent)
		if end <= l.end && (s.para != nil || strings.TrimSpace(s.src[end:l.end]) != "") {
			// An expression inside a line of text: the text is translated with
			// the expression in it.
			s.paraLine(l.start, indent, l.end, false)
			return i + 1
		}
		s.endPara()
		return lineAfter(lines, i, end)
	case isJSXStart(s.src, indent) && !s.inlineText(indent, l.end):
		s.endPara()
		end := s.jsx(indent)
		return lineAfter(lines, i, end)
	case isHorizontalRule(trimmed):
		s.endPara()
	case strings.HasPrefix(trimmed, ":::"):
		s.endPara()
		s.admonition(indent, l.end)
	case trimmed[0] == '#':
		s.endPara()
		s.heading(indent, l.end)
	case trimmed[0] == '|' || (strings.Contains(trimmed, "|") && (s.inTable || i+1 < len(lines) && isDelimiterRow(s.src[lines[i+1].start:lines[i+1].end]))):
		s.endPara()
		s.inTable = true
		s.tableRow(indent, l.end)
	case trimmed[0] == '>':
		s.blockquote(l.start, indent+1, l.end)
	case listMarkerLen(trimmed) > 0:
		s.endPara()
		s.paraLine(l.start, indent+listMarkerLen(trimmed), l.end, false)
	default:
		s.paraLine(l.start, indent, l.end, false)
	}
	return i + 1
}

// skipFence returns the line after the fence opened at line i closes.
func skipFence(src string, lines []mdxLineInfo, i int, fence string) int {
	for j := i + 1; j < len(lines); j++ {
		if strings.HasPrefix(strings.TrimSpace(src[lines[j].start:lines[j].end]), fence) {
			return j + 1
		}
	}
	return len(lines)
}

// lineAfter returns the index of the first line that starts at or after
// offset, past line i.
func lineAfter(lines []mdxLineInfo, i, offset int) int {
	j := i + 1
	for j < len(lines) && lines[j].start < offset {
		j++
	}
	return j
}

func trimRange(src string, start, end int) (int, int) {
	for start < end && (src[start] == ' ' || src[start] == '\t') {
		start++
	}
	for end > start && (src[end-1] == ' ' || src[end-1] == '\t' || src[end-1] == '\r' || src[end-1] == '\n') {
		end--
	}
	return start, end
}

// hasWordChar reports text with a letter or digit outside tags and { }
// expressions: a text of tags, expressions, punctuation or spaces alone is
// not translated.
func hasWordChar(text string) bool {
	inTag, depth := false, 0
	for _, r := range text {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case r == '{':
			depth++
		case r == '}' && depth > 0:
			depth--
		case !inTag && depth == 0 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			return true
		}
	}
	return false
}

// inlineText reports a line from p to end that starts with an inline tag
// (<strong>, <a> …) and is text: it has words outside its tags, or it goes on
// an open paragraph. Such a line is a paragraph line, not JSX.
func (s *mdxScan) inlineText(p, end int) bool {
	return mdxInlineTags[tagNameAt(s.src, p)] && (s.para != nil || hasWordChar(s.src[p:end]))
}

// isJSXStart reports a tag at p: "<" and a letter, "/" or ">".
func isJSXStart(src string, p int) bool {
	return p+1 < len(src) && src[p] == '<' && (isASCIILetter(src[p+1]) || src[p+1] == '/' || src[p+1] == '>')
}

// tagNameAt is the name of the tag at p.
func tagNameAt(src string, p int) string {
	name, _ := tagName(src, p)
	return name
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
