package parser

import (
	"regexp"
	"sort"
	"strings"
)

// Tokens are code inside a text that a format reads as a protected tag
// whatever its configuration, such as MadCap Flare's [%=System.Title%].

// xmlTokenName is the name of a token node; no XML element has it.
const xmlTokenName = "#token"

// markTextTokens makes each token in an element's own text an empty child of
// its own, so the text around it reads, splits into sentences and exports as
// it does around an empty inline element. Text inside a CDATA section, and in
// an element left out of translation, stays as it is.
func markTextTokens(doc *xmlDoc, re *regexp.Regexp) {
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		if !doc.rules.isTranslatable(n) {
			return
		}
		for _, c := range n.children {
			walk(c)
		}
		var tokens []*xmlNode
		for _, g := range n.textGaps() {
			for _, part := range outsideCDATA(doc.src, g.Start, g.End) {
				for _, loc := range re.FindAllStringIndex(doc.src[part[0]:part[1]], -1) {
					start, end := part[0]+loc[0], part[0]+loc[1]
					tokens = append(tokens, &xmlNode{
						name: xmlTokenName, token: true, parent: n, size: 1,
						outerStart: start, innerStart: end, innerEnd: end, outerEnd: end,
					})
				}
			}
		}
		if len(tokens) == 0 {
			return
		}
		n.children = append(n.children, tokens...)
		sort.SliceStable(n.children, func(i, j int) bool { return n.children[i].outerStart < n.children[j].outerStart })
	}
	walk(doc.root)
}

// outsideCDATA is the parts of src[start:end] outside its CDATA sections, as
// [start, end) offsets.
func outsideCDATA(src string, start, end int) [][2]int {
	var parts [][2]int
	for start < end {
		open := strings.Index(src[start:end], "<![CDATA[")
		if open < 0 {
			break
		}
		parts = append(parts, [2]int{start, start + open})
		closing := strings.Index(src[start+open:end], "]]>")
		if closing < 0 {
			return parts
		}
		start += open + closing + len("]]>")
	}
	return append(parts, [2]int{start, end})
}

// tokenChip is the ctype and markup of a token's chip: a pattern chip, which
// the editor labels with its code.
func tokenChip(n *xmlNode, src string) (ctype, origin string) {
	return patternCtype, ` original_markup="` + xmlEscapeAttr(n.startTag(src)) + `"`
}

// tokenAttrContent is a translated attribute's value with each token as a
// pattern chip: the plain text leaves the tokens out.
func tokenAttrContent(value string, re *regexp.Regexp) xmlContent {
	text, rich := patternTagger{m: &TagMatcher{res: []*regexp.Regexp{re}}}.tag(value, "", sequentialIDs(0))
	return xmlContent{plain: text, rich: rich}
}

// xmlAttrValue is the value an export writes for a translated attribute
// whose source is sourceRich: each pattern chip as the source's code, any
// other tag left out.
func xmlAttrValue(translated, sourceRich string) string {
	if sourceRich == "" {
		return translated
	}
	return patternTagger{plain: true}.restoreOne(translated, sourceRich)
}
