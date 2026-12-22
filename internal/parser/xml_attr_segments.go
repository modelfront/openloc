package parser

import "strings"

// Translatable attributes of the generic XML parser. Each attribute value
// the rules name is a segment of its own: plain text, never split into
// sentences, written back into the value's byte range so the rest of the
// start tag stays byte for byte.

// XMLAnyElement is the element name of the attributes translated on every
// element.
const XMLAnyElement = "*"

// xmlNeverTextAttrs are, by local name in lower case, never text for a
// reader in any vocabulary: namespace declarations, identifiers, links, the
// language and styles. A translator sets a translated attribute's value in
// the exported file, so these, and event handlers, stay out of reach whatever
// a configuration names.
var xmlNeverTextAttrs = map[string]bool{
	"xmlns": true, "id": true, "lang": true, "space": true, "base": true,
	"href": true, "src": true, "class": true, "style": true,
}

// XMLNeverTextAttribute reports whether an attribute with this local name
// can never be translated. The case of the name does not count: a browser
// that reads the exported file as HTML ignores it.
func XMLNeverTextAttribute(local string) bool {
	return xmlNeverTextAttrs[strings.ToLower(local)] || xmlEventHandlerName(local)
}

// xmlEventHandlerName reports whether local has the shape of an event
// handler, "on" and then letters only, in any case: a browser that opens the
// exported file as a page runs such an attribute's value as script. The shape
// is refused rather than a list of today's events, so "online" is refused too.
func xmlEventHandlerName(local string) bool {
	if len(local) < 3 || !strings.EqualFold(local[:2], "on") {
		return false
	}
	for _, r := range local[2:] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// xmlLocalName is an attribute's name without its namespace prefix.
func xmlLocalName(name string) string {
	return name[strings.LastIndexByte(name, ':')+1:]
}

// xmlAttrSpecs returns one segment per translated attribute of n, in the
// order its start tag writes them. A value that is empty or only spaces is
// none, and spaces at a value's edges stay outside the segment.
func xmlAttrSpecs(doc *xmlDoc, n *xmlNode) []xmlSegmentSpec {
	rules := doc.rules.orDefault()
	if len(n.attrs) == 0 || !rules.hasAttrs(n.name) {
		return nil
	}
	var specs []xmlSegmentSpec
	// A name repeated in one tag would give two segments one key.
	var seen map[string]bool
	for _, a := range scanRawAttrs(n.startTag(doc.src)) {
		local := xmlLocalName(a.name)
		// The attribute that holds the character limit is a number, never
		// text, even when the configuration names it.
		if a.name == "xmlns" || strings.HasPrefix(a.name, "xmlns:") || seen[a.name] ||
			local == rules.limitAttr || !rules.translatesAttr(n.name, local) {
			continue
		}
		rng := TextRange{Start: n.outerStart + a.value.Start, End: n.outerStart + a.value.End}
		rng.Start += leadingSpaceLen(doc.src, rng)
		rng.End -= trailingSpaceLen(doc.src, rng)
		if rng.Start >= rng.End {
			continue
		}
		plain := xmlUnescapeText(doc.src[rng.Start:rng.End])
		if rules.skipAttrValue != nil && rules.skipAttrValue(plain) {
			continue
		}
		if seen == nil {
			seen = map[string]bool{}
		}
		seen[a.name] = true
		context := xmlNodeContext(doc, n)
		if context == "" {
			context = n.name + ":" + a.name
		}
		content := xmlContent{plain: plain}
		if rules.textTokens != nil {
			content = tokenAttrContent(plain, rules.textTokens)
		}
		specs = append(specs, xmlSegmentSpec{
			key:     xmlNodePath(n) + "/@" + a.name,
			rng:     rng,
			content: content,
			node:    n,
			context: context,
			attr:    a.name,
		})
	}
	return specs
}

// xmlInlineAttrSpecs returns the attribute segments of the elements inside
// n, in document order. An element left out of translation, or a
// cross-reference, has none, and neither has anything inside it.
func xmlInlineAttrSpecs(doc *xmlDoc, n *xmlNode) []xmlSegmentSpec {
	var specs []xmlSegmentSpec
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		for _, c := range n.children {
			if !doc.rules.isTranslatable(c) || doc.rules.isReferencePlaceholder(c) {
				continue
			}
			specs = append(specs, xmlAttrSpecs(doc, c)...)
			walk(c)
		}
	}
	walk(n)
	return specs
}

// xmlStartTags are start tags rewritten with their translated attribute
// values, by element.
type xmlStartTags map[*xmlNode]string

// of returns n's start tag as an export writes it.
func (t xmlStartTags) of(n *xmlNode, src string) string {
	if tag, ok := t[n]; ok {
		return tag
	}
	return n.startTag(src)
}

// xmlTranslatedStartTags rewrites the start tag of every element that has a
// translated attribute segment or one of the extra edits, which are ranges
// of the element's start tag.
func xmlTranslatedStartTags(src string, specs []xmlSegmentSpec, translations map[string]string, extra map[*xmlNode][]spliceEdit) xmlStartTags {
	edits := extra
	for _, spec := range specs {
		if spec.attr == "" {
			continue
		}
		translated := translations[spec.key]
		if translated == "" {
			continue
		}
		if edits == nil {
			edits = map[*xmlNode][]spliceEdit{}
		}
		from := spec.node.outerStart
		edits[spec.node] = append(edits[spec.node], spliceEdit{
			rng:  TextRange{Start: spec.rng.Start - from, End: spec.rng.End - from},
			text: xmlEscapeAttrValue(xmlAttrValue(translated, spec.content.rich)),
		})
	}
	tags := make(xmlStartTags, len(edits))
	for n, e := range edits {
		tags[n] = splice(n.startTag(src), e)
	}
	return tags
}

// edits replaces each rewritten start tag in place. A tag inside a
// translated text is already written with that text (xmlChipsToMarkup): its
// edit here overlaps the text's, which starts first, so splice drops it.
func (t xmlStartTags) edits() []spliceEdit {
	edits := make([]spliceEdit, 0, len(t))
	for n, tag := range t {
		edits = append(edits, spliceEdit{rng: TextRange{Start: n.outerStart, End: n.innerStart}, text: tag})
	}
	return edits
}
