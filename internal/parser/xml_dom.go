package parser

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Byte-offset DOM for the generic XML parser.
//
// Every node records the byte ranges of its start tag, inner content and end
// tag within the ORIGINAL document. That's what lets Reconstruct splice
// translations into the original bytes instead of re-serializing the tree —
// the ST4 files we target carry xml:space="preserve", a DOCTYPE, a file-hash
// attribute and a 25-line settings comment, none of which survive a
// token-and-rewrite round trip.

// xmlNode is one element in the byte-offset DOM.
//
// Offsets carve the element into three slices of the source document:
//
//	src[outerStart:innerStart]  the start tag, e.g. `<p class="x">`
//	src[innerStart:innerEnd]    the inner content
//	src[innerEnd:outerEnd]      the end tag, e.g. `</p>`
//
// A self-closing element (`<br />`) has innerStart == innerEnd == outerEnd, so
// its start tag slice is the whole element and its end tag slice is empty.
type xmlNode struct {
	name     string
	attrs    []xml.Attr
	parent   *xmlNode
	children []*xmlNode

	// skips are byte ranges of non-text markup directly inside this element —
	// comments, processing instructions, directives. They sit in the gaps
	// between child elements but are NOT text: the ST4 root carries a 25-line
	// <!--TMS Settings--> comment, and counting it as content would make the
	// whole document look like one mixed-content segment.
	skips []TextRange

	outerStart int
	innerStart int
	innerEnd   int
	outerEnd   int

	// size is the number of elements in the subtree, the node included.
	size int

	// lineStart: the element starts a new line of its text (markSVGLines).
	lineStart bool

	// token: the node is code in its parent's text, not an element: its start
	// tag is the code and it has no content (markTextTokens).
	token bool

	lookup *xmlLookup
	keys   xmlKeyCache
}

// xmlKeyCache memoizes what a node's segment key and context derive from: its
// place among its siblings and the titles above it. Filled lazily once the
// tree is complete, so each parent's children are scanned once, not once per
// segment.
type xmlKeyCache struct {
	path string

	// Set on a node once its children's sibIdx/sibNeeded are filled.
	siblingsIndexed bool
	sibIdx          int
	sibNeeded       bool

	// The node's first two element children named title with non-empty
	// text, and the context inherited from the node and its ancestors.
	titlesFound    bool
	titles         [2]*xmlNode
	titleTexts     [2]string
	inheritedFound bool
	inherited      string
}

// xmlDoc is a parsed document plus its source bytes.
type xmlDoc struct {
	src  string
	root *xmlNode
	// rules say which elements are inline, skipped or cross-references;
	// nil is the defaults.
	rules *xmlRules
	// nodes is how many nodes the document built, and attrs how many
	// attributes they keep.
	nodes int
	attrs int
}

// startTag returns the element's start tag exactly as written in the source,
// attributes and quoting intact. Used to restore inline elements on export —
// a <meta-ref> must come back with its linkid.
func (n *xmlNode) startTag(src string) string { return src[n.outerStart:n.innerStart] }

// endTag returns the element's end tag as written, or "" when self-closing.
func (n *xmlNode) endTag(src string) string { return src[n.innerEnd:n.outerEnd] }

// isEmpty reports whether the element has no inner content at all.
func (n *xmlNode) isEmpty() bool { return n.innerStart == n.innerEnd }

// parseXMLDoc builds the byte-offset DOM.
//
// Offset mechanics: XML tokens are contiguous, so the decoder's InputOffset()
// after token N is exactly where token N+1 starts. Recording the offset before
// and after each token therefore brackets it precisely. Go emits a synthetic
// EndElement for self-closing tags without advancing the offset, which is what
// collapses innerStart/innerEnd/outerEnd onto the same position.
func parseXMLDoc(content []byte) (*xmlDoc, error) {
	return parseXMLDocWith(content, xmlParseOptions{maxNodes: maxXMLNodes, maxAttrs: maxXMLAttrs})
}

// maxXMLNodes and maxXMLAttrs cap the DOM parseXMLDoc builds. A node costs
// about 240 bytes of heap and an attribute about 110, so the caps hold one
// parse under about 1 GB, while a 50 MB upload of real markup builds well
// under a million nodes.
const (
	maxXMLNodes = 2_000_000
	maxXMLAttrs = 4_000_000
)

// xmlParseOptions limit what parseXMLDocWith builds.
type xmlParseOptions struct {
	// skip names elements whose content the caller never reads: such an
	// element gets a node, its descendants do not.
	skip map[string]bool
	// maxNodes, when positive, is how many nodes the document may build;
	// one more is errTooManyElements.
	maxNodes int
	// maxAttrs, when positive, is how many attributes the built nodes may
	// keep in total; one more is errTooManyElements.
	maxAttrs int
	// dtdEntities reads the entities the DOCTYPE declares (dtdEntityMap).
	dtdEntities bool
}

// errTooManyElements is a document with more elements than maxNodes, or
// more attributes on them than maxAttrs.
var errTooManyElements = errors.New("xml: too many elements")

// maxXMLDepth is how deeply a document's elements may nest, for every
// caller. Real documents nest tens of levels deep. The walks over the DOM
// recurse once per level, and a stack overflow kills the whole process, so
// the limit is low enough to keep every walk far from Go's stack limit.
const maxXMLDepth = 1000

// ErrXMLTooDeep is a document whose elements nest more than maxXMLDepth
// levels deep.
var ErrXMLTooDeep = fmt.Errorf("xml: elements nested more than %d levels deep", maxXMLDepth)

// startTagsWithin reports whether every start tag in src is at most max
// bytes long. The XML decoder builds all of a tag's attributes before the
// caller sees the tag, so one tag with millions of attributes costs memory
// that no node count can catch; this scan refuses it first. Comments, CDATA
// and processing instructions are skipped; '>' inside a quoted attribute
// value does not end a tag. Malformed input is left to the decoder.
func startTagsWithin(src []byte, max int) bool {
	skipTo := func(rest []byte, end string) int {
		k := bytes.Index(rest, []byte(end))
		if k < 0 {
			return len(rest)
		}
		return k + len(end)
	}
	for i := 0; i < len(src); {
		j := bytes.IndexByte(src[i:], '<')
		if j < 0 {
			return true
		}
		i += j
		rest := src[i:]
		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			i += skipTo(rest, "-->")
			continue
		case bytes.HasPrefix(rest, []byte("<![CDATA[")):
			i += skipTo(rest, "]]>")
			continue
		case bytes.HasPrefix(rest, []byte("<?")):
			i += skipTo(rest, "?>")
			continue
		}
		var quote byte
		k := 1
		for ; k < len(rest) && k <= max; k++ {
			c := rest[k]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				continue
			}
			if c == '>' {
				break
			}
		}
		if k > max {
			return false
		}
		i += k + 1
	}
	return true
}

func parseXMLDocWith(content []byte, opts xmlParseOptions) (*xmlDoc, error) {
	src := string(content)
	dec := xml.NewDecoder(strings.NewReader(src))
	// HTML-ish vocabularies (and ST4 content) use named entities beyond the
	// five XML predefines. Without this, &nbsp; is a hard parse error.
	dec.Entity = xml.HTMLEntity

	doc := &xmlDoc{src: src}
	var stack []*xmlNode
	// skipDepth counts the open elements inside a skipped element, the
	// skipped element itself included.
	skipDepth := 0

	for {
		before := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xml: decode at byte %d: %w", before, err)
		}
		after := dec.InputOffset()

		switch t := tok.(type) {
		case xml.StartElement:
			// The open elements are the stack, plus those inside a skipped
			// element, which skipDepth counts along with the skipped one.
			if depth := len(stack) + max(skipDepth-1, 0); depth >= maxXMLDepth {
				return nil, ErrXMLTooDeep
			}
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			if opts.skip[t.Name.Local] {
				skipDepth = 1
			}
			doc.nodes++
			doc.attrs += len(t.Attr)
			if (opts.maxNodes > 0 && doc.nodes > opts.maxNodes) || (opts.maxAttrs > 0 && doc.attrs > opts.maxAttrs) {
				return nil, errTooManyElements
			}
			node := &xmlNode{
				name:       t.Name.Local,
				attrs:      append([]xml.Attr(nil), t.Attr...),
				outerStart: int(before),
				innerStart: int(after),
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				node.parent = parent
				parent.children = append(parent.children, node)
			} else if doc.root == nil {
				doc.root = node
			}
			stack = append(stack, node)

		case xml.EndElement:
			if skipDepth > 1 {
				skipDepth--
				continue
			}
			skipDepth = 0
			if len(stack) == 0 {
				return nil, fmt.Errorf("xml: unbalanced end element </%s>", t.Name.Local)
			}
			node := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			node.innerEnd = int(before)
			node.outerEnd = int(after)
			node.size++
			if len(stack) > 0 {
				stack[len(stack)-1].size += node.size
			}

		case xml.Comment, xml.ProcInst, xml.Directive:
			if d, ok := t.(xml.Directive); ok && opts.dtdEntities && doc.root == nil {
				if dec.Entity, err = dtdEntityMap(d, src); err != nil {
					return nil, err
				}
			}
			if len(stack) > 0 && skipDepth == 0 {
				top := stack[len(stack)-1]
				top.skips = append(top.skips, TextRange{Start: int(before), End: int(after)})
			}
		}
	}

	if doc.root == nil {
		return nil, fmt.Errorf("xml: no root element")
	}
	if len(stack) != 0 {
		return nil, fmt.Errorf("xml: unclosed element <%s>", stack[len(stack)-1].name)
	}
	return doc, nil
}

// --- structural predicates ---

// blockedRanges returns the byte ranges inside n that are not text: child
// elements and skipped markup, in source order.
func (n *xmlNode) blockedRanges() []TextRange {
	blocked := make([]TextRange, 0, len(n.children)+len(n.skips))
	for _, c := range n.children {
		blocked = append(blocked, TextRange{Start: c.outerStart, End: c.outerEnd})
	}
	blocked = append(blocked, n.skips...)
	sort.Slice(blocked, func(i, j int) bool { return blocked[i].Start < blocked[j].Start })
	return blocked
}

// textGaps returns the byte ranges of n's direct text content — everything
// between its children and skipped markup, plus the head and tail.
func (n *xmlNode) textGaps() []TextRange {
	var gaps []TextRange
	p := n.innerStart
	for _, b := range n.blockedRanges() {
		if b.Start > p {
			gaps = append(gaps, TextRange{Start: p, End: b.Start})
		}
		if b.End > p {
			p = b.End
		}
	}
	if n.innerEnd > p {
		gaps = append(gaps, TextRange{Start: p, End: n.innerEnd})
	}
	return gaps
}

// gapsWithin returns n's direct-text ranges clipped to [from, to).
func (n *xmlNode) gapsWithin(from, to int) []TextRange {
	var out []TextRange
	for _, g := range n.textGaps() {
		if g.End <= from || g.Start >= to {
			continue
		}
		out = append(out, TextRange{Start: max(g.Start, from), End: min(g.End, to)})
	}
	return out
}

// hasDirectText reports whether n has non-whitespace text of its own (not
// counting text inside child elements).
func (n *xmlNode) hasDirectText(src string) bool {
	for _, g := range n.textGaps() {
		if strings.TrimSpace(src[g.Start:g.End]) != "" {
			return true
		}
	}
	return false
}

// hasText reports whether n's subtree contains any non-whitespace text.
func (n *xmlNode) hasText(src string) bool {
	if n.hasDirectText(src) {
		return true
	}
	for _, c := range n.children {
		if c.hasText(src) {
			return true
		}
	}
	return false
}

// childrenAreInline reports whether every element child of n counts as inline
// markup, which is what makes n a candidate segment container.
//
// Two signals, either sufficient per child:
//   - the child's name is one of the rules' inline elements
//   - n has mixed content (its own text alongside elements), which means the
//     elements are embedded in a sentence — this is what catches <meta-ref>
//     and any other unknown vocabulary without hardcoding names
func (n *xmlNode) childrenAreInline(src string, rules *xmlRules) bool {
	if len(n.children) == 0 {
		return true
	}
	mixed := n.hasDirectText(src)
	for _, c := range n.children {
		if !mixed && !rules.isInline(c) {
			return false
		}
	}
	return true
}

// --- cross-reference resolution ---

// referenceIndex maps a defining node's identity to the segment key that will
// carry its text, so a cross-reference can be resolved to the segment whose
// translation it renders.
//
// The key is "<tmsnode id>\x00<meta name>": an ST4 reference names both, via
// the tail of its linkid (`datanode_1001_200000000001` → `200000000001`) and
// its `name` attribute, which matches the defining `<meta>`'s.
type referenceIndex map[string]string

func refIndexKey(nodeID, metaName string) string { return nodeID + "\x00" + metaName }

// buildReferenceIndex walks the document once and records where every named
// `<meta>` lives. Segment keys come from xmlNodePath, which depends only on a
// node's position, so this can run before segments are collected.
func buildReferenceIndex(doc *xmlDoc) referenceIndex {
	idx := referenceIndex{}
	if doc == nil || doc.root == nil {
		return idx
	}

	var walk func(n *xmlNode, containerID string)
	walk = func(n *xmlNode, containerID string) {
		if id := n.attr("id"); id != "" {
			containerID = id
		}
		if n.name == "meta" && containerID != "" {
			if name := n.attr("name"); name != "" {
				idx[refIndexKey(containerID, name)] = xmlNodePath(n)
			}
		}
		for _, c := range n.children {
			walk(c, containerID)
		}
	}
	walk(doc.root, "")
	return idx
}

// referenceKey returns the segment key whose translation n renders, or "" when
// n isn't a resolvable cross-reference — a linkid pointing outside this
// document, most commonly. Callers fall back to the reference's own content.
func (idx referenceIndex) referenceKey(n *xmlNode) string {
	linkid := n.attr("linkid")
	if linkid == "" {
		return ""
	}
	// The node id is the last underscore-separated component.
	nodeID := linkid[strings.LastIndex(linkid, "_")+1:]
	if nodeID == "" {
		return ""
	}
	return idx[refIndexKey(nodeID, n.attr("name"))]
}
