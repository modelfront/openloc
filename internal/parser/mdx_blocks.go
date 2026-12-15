package parser

import (
	"regexp"
	"strings"
)

func (s *mdxScan) heading(start, end int) {
	for start < end && s.src[start] == '#' {
		start++
	}
	t := strings.TrimRight(s.src[start:end], " \t")
	if closing := strings.TrimRight(t, "#"); len(closing) < len(t) && strings.HasSuffix(closing, " ") {
		end = start + len(closing)
	}
	s.add(start, end, mdxLine)
}

// admonition reads a ":::type Title" marker line (Docusaurus, Nextra): the
// marker stays, the title is translated. A closing ":::" has no title.
func (s *mdxScan) admonition(start, end int) {
	p := start + 3
	for p < end && (isASCIILetter(s.src[p]) || s.src[p] >= '0' && s.src[p] <= '9' || s.src[p] == '-' || s.src[p] == '_') {
		p++
	}
	title := strings.TrimSpace(s.src[p:end])
	if strings.HasPrefix(title, "[") && strings.HasSuffix(title, "]") {
		at := p + strings.Index(s.src[p:end], "[")
		s.add(at+1, at+len(title)-1, mdxLine)
		return
	}
	s.add(p, end, mdxLine)
}

// delimiterRow is a GFM table's delimiter row: "| --- | :---: |" or "--- | ---".
var delimiterRow = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

func isDelimiterRow(line string) bool {
	return strings.Contains(line, "-") && delimiterRow.MatchString(line)
}

// tableRow reads one table row, with or without outer pipes: each cell is a
// unit, its escaped pipes ("\|") shown as pipes.
func (s *mdxScan) tableRow(start, end int) {
	if isDelimiterRow(s.src[start:end]) {
		return
	}
	cell := start
	if s.src[start] == '|' {
		cell++
	}
	addCell := func(from, to int) {
		from, to = trimRange(s.src, from, to)
		s.addText(from, to, mdxCell, strings.ReplaceAll(s.src[from:to], `\|`, "|"))
	}
	for p := cell; p < end; p++ {
		switch s.src[p] {
		case '\\':
			p++
		case '|':
			addCell(cell, p)
			cell = p + 1
		}
	}
	if cell < end {
		addCell(cell, end)
	}
}

// blockquote reads a "> " line: its content is a heading, a list item, a
// fence, JSX or a paragraph line of the quote.
func (s *mdxScan) blockquote(lineStart, start, end int) {
	if start < end && s.src[start] == ' ' {
		start++
	}
	inner := strings.TrimSpace(s.src[start:end])
	at := start + len(s.src[start:end]) - len(strings.TrimLeft(s.src[start:end], " \t"))
	switch {
	case s.quoteFence != "":
		if strings.HasPrefix(inner, s.quoteFence) {
			s.quoteFence = ""
		}
	case s.quoteTag:
		// The rest of a JSX tag: code, up to the line that closes it.
		s.quoteTag = !strings.Contains(inner, ">")
	case inner == "":
		s.endPara()
	case strings.HasPrefix(inner, "```") || strings.HasPrefix(inner, "~~~"):
		s.endPara()
		s.quoteFence = inner[:3]
	case inner[0] == '#':
		s.endPara()
		s.heading(at, end)
	case isJSXStart(s.src, at) && !s.inlineText(at, end):
		s.endPara()
		// JSX read within this line alone: the next line starts with "> ".
		line := &mdxScan{src: s.src[:end]}
		line.jsx(at)
		s.units = append(s.units, line.units...)
		s.quoteTag = line.cut
	case listMarkerLen(inner) > 0:
		s.endPara()
		s.paraLine(lineStart, at+listMarkerLen(inner), end, true)
	default:
		s.paraLine(lineStart, start, end, true)
	}
}

// listMarkerLen is the length of a list marker and its space at the start
// of trimmed ("- ", "* ", "+ ", "12. ", "3) "), or 0.
func listMarkerLen(trimmed string) int {
	if len(trimmed) >= 2 && strings.ContainsRune("-*+", rune(trimmed[0])) && trimmed[1] == ' ' {
		return 2
	}
	n := 0
	for n < len(trimmed) && n < 9 && trimmed[n] >= '0' && trimmed[n] <= '9' {
		n++
	}
	if n > 0 && n+1 < len(trimmed) && (trimmed[n] == '.' || trimmed[n] == ')') && trimmed[n+1] == ' ' {
		return n + 2
	}
	return 0
}

// mdxEscapeText escapes what MDX would read as syntax in a translation of
// text: a "<" that starts no tag, and braces that are not one of the source
// text's own { } expressions. Tags, the source's expressions (nested braces
// included) and code spans are copied as they are.
func mdxEscapeText(tr, source string) string {
	keep := keptTags(tr, source)
	var b strings.Builder
	for i := 0; i < len(tr); {
		switch c := tr[i]; c {
		case '`':
			n := 0
			for i+n < len(tr) && tr[i+n] == '`' {
				n++
			}
			if end := codeSpanEnd(tr, i+n, n); end >= 0 {
				b.WriteString(tr[i:end])
				i = end
				continue
			}
			b.WriteString(tr[i : i+n])
			i += n
		case '<':
			if end, ok := keep[i]; ok {
				b.WriteString(tr[i:end])
				i = end
				continue
			}
			b.WriteString("&lt;")
			i++
		case '{':
			if end := skipExpr(tr, i); tr[end-1] == '}' && strings.Contains(source, tr[i:end]) {
				b.WriteString(tr[i:end])
				i = end
				continue
			}
			b.WriteString(`\{`)
			i++
		case '}':
			b.WriteString(`\}`)
			i++
		case '\\':
			// An escape the translation already has stays as it is.
			end := min(i+2, len(tr))
			b.WriteString(tr[i:end])
			i = end
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// mdxVoidTags never have a closing tag.
var mdxVoidTags = map[string]bool{"br": true, "hr": true, "img": true, "input": true, "wbr": true}

// mdxTag is one tag of a text: its range, name and kind.
type mdxTag struct {
	start, end int
	name       string
	closing    bool
	alone      bool // a void or self-closing tag, with no pair
	cut        bool // the text ends inside it
}

// mdxTags lists the tags of text, read the way mdxEscapeText writes it: code
// spans, { } expressions and backslash escapes are skipped.
func mdxTags(text string) []mdxTag {
	var tags []mdxTag
	for i := 0; i < len(text); {
		switch {
		case text[i] == '`':
			n := 0
			for i+n < len(text) && text[i+n] == '`' {
				n++
			}
			if end := codeSpanEnd(text, i+n, n); end >= 0 {
				i = end
			} else {
				i += n
			}
		case text[i] == '\\':
			i = min(i+2, len(text))
		case text[i] == '{':
			i = skipExpr(text, i)
		case isJSXStart(text, i):
			sc := &mdxScan{src: text}
			end := sc.tag(i, false)
			name, closing := tagName(text, i)
			tags = append(tags, mdxTag{start: i, end: end, name: name, closing: closing, cut: sc.cut,
				alone: !closing && (mdxVoidTags[name] || strings.HasSuffix(text[i:end], "/>"))})
			i = end
		default:
			i++
		}
	}
	return tags
}

// pairTags matches opening and closing tags by name, inner pairs first. It
// returns the pairs and the tags left without a pair (void and self-closing
// tags excepted).
func pairTags(tags []mdxTag) (pairs [][2]int, unpaired []int) {
	var open []int
	for k, t := range tags {
		switch {
		case t.alone:
		case !t.closing:
			open = append(open, k)
		default:
			m := len(open) - 1
			for m >= 0 && tags[open[m]].name != t.name {
				m--
			}
			if m < 0 {
				unpaired = append(unpaired, k)
				continue
			}
			unpaired = append(unpaired, open[m+1:]...)
			pairs = append(pairs, [2]int{open[m], k})
			open = open[:m]
		}
	}
	return pairs, append(unpaired, open...)
}

// keptTags returns the tags of a translation written as code, by start
// offset to end. Only tags the source text has, closed, can be code. When
// the translation has exactly the source's tags, leaves the same ones without
// a pair (their pair is in another segment) and none of those inside a pair,
// all its tags are kept. Otherwise only the tags the source leaves without a
// pair (the first ones, as many as the source has) and void tags are kept,
// and every other tag is written as text: writing a lone tag as text would
// break the other segment, and a pair the translation changed can be broken
// or cross it.
func keptTags(tr, source string) map[int]int {
	srcTags := mdxTags(source)
	srcCount := map[string]int{}
	for _, t := range srcTags {
		srcCount[source[t.start:t.end]]++
	}
	_, srcUnpaired := pairTags(srcTags)
	srcLone := map[string]int{}
	for _, k := range srcUnpaired {
		srcLone[source[srcTags[k].start:srcTags[k].end]]++
	}

	var tags []mdxTag
	count := map[string]int{}
	for _, t := range mdxTags(tr) {
		if text := tr[t.start:t.end]; !t.cut && srcCount[text] > 0 {
			tags = append(tags, t)
			count[text]++
		}
	}
	keep := map[int]int{}
	if sameStructure(tr, tags, count, srcCount, srcLone) {
		for _, t := range tags {
			keep[t.start] = t.end
		}
		return keep
	}
	for _, t := range tags {
		text := tr[t.start:t.end]
		switch {
		case t.alone:
			keep[t.start] = t.end
		case srcLone[text] > 0:
			// The first copies, as in a source whose lone tag shares its text
			// with a pair: an outer opener comes first, and so does a closer
			// whose opener is in an earlier segment.
			srcLone[text]--
			keep[t.start] = t.end
		}
	}
	return keep
}

// sameStructure reports a translation whose tags are exactly the source's,
// with the same ones left without a pair, none of those inside a pair.
func sameStructure(tr string, tags []mdxTag, count, srcCount, srcLone map[string]int) bool {
	if len(count) != len(srcCount) {
		return false
	}
	for text, n := range srcCount {
		if count[text] != n {
			return false
		}
	}
	pairs, unpaired := pairTags(tags)
	lone := map[string]int{}
	for _, k := range unpaired {
		lone[tr[tags[k].start:tags[k].end]]++
		for _, p := range pairs {
			if tags[p[0]].start < tags[k].start && tags[k].start < tags[p[1]].start {
				return false
			}
		}
	}
	if len(lone) != len(srcLone) {
		return false
	}
	for text, n := range srcLone {
		if lone[text] != n {
			return false
		}
	}
	return true
}

// codeSpanEnd returns the offset after the run of n backticks that closes a
// code span whose content starts at p, or -1: a closing run has exactly n.
func codeSpanEnd(s string, p, n int) int {
	for p < len(s) {
		if s[p] != '`' {
			p++
			continue
		}
		run := p
		for p < len(s) && s[p] == '`' {
			p++
		}
		if p-run == n {
			return p
		}
	}
	return -1
}
