package parser

import (
	"fmt"
	"strings"
)

// A generated SDLXLIFF keeps no native markup in its body. Every inline tag
// of the stored rich text becomes an SDL tag that names a tag-def in the
// header: a paired tag (<g>, <hi>, <mrk>, <sub>) a <g id>, any other tag
// (<x/>, <bx/>, <ex/>, and the whole of a bpt/ept/ph/it element) an <x id/>.
// The tag-def holds what Trados shows as the tag: the native markup of a
// bpt/ept/ph/it, else the stored tag. Tag-def ids are unique in the file; a
// target tag with the same markup as one of its segment's source tags
// references that tag's def, so Trados pairs them.

// sdlTag is one tag of a rich text.
type sdlTag struct {
	markup  string // the stored tag as XML (a whole element for bpt/ept/ph/it)
	raw     string // the same, exactly as stored
	display string // what the tag-def shows
	name    string // the tag-def's name: the ctype, else the element name
	paired  bool   // the start of a paired tag
}

// sdlTagDef is one <tag> of the header's tag-defs.
type sdlTagDef struct {
	id  string
	tag sdlTag
}

// sdlTagTable numbers the tag-defs of one file.
type sdlTagTable struct {
	defs []sdlTagDef
}

func (t *sdlTagTable) add(tag sdlTag) string {
	id := fmt.Sprintf("%d", len(t.defs)+1)
	t.defs = append(t.defs, sdlTagDef{id: id, tag: tag})
	return id
}

// sdlSegmentTags gives the tags of one segment their tag-def ids: the
// source's are numbered as they come, the target's reuse a source def with
// the same markup, each at most once.
type sdlSegmentTags struct {
	table  *sdlTagTable
	source []sdlTagDef
	used   map[int]bool
}

func newSDLSegmentTags(table *sdlTagTable) *sdlSegmentTags {
	return &sdlSegmentTags{table: table, used: map[int]bool{}}
}

// sourceID numbers a source tag.
func (s *sdlSegmentTags) sourceID(tag sdlTag) string {
	id := s.table.add(tag)
	s.source = append(s.source, sdlTagDef{id: id, tag: tag})
	return id
}

// targetID reuses the first unused source tag with the same markup, or adds
// a def of the target's own.
func (s *sdlSegmentTags) targetID(tag sdlTag) string {
	for i, ref := range s.source {
		if !s.used[i] && ref.tag.paired == tag.paired && ref.tag.markup == tag.markup {
			s.used[i] = true
			return ref.id
		}
	}
	return s.table.add(tag)
}

// sdlContent writes stored rich text (or, without it or when its tags do
// not nest, the plain text) as SDLXLIFF element content. id numbers each
// tag.
func sdlContent(plain, rich string, id func(sdlTag) string) string {
	if rich == "" || !balancedInlineTags(rich) {
		return xmlEscapeText(plain)
	}
	var b strings.Builder
	b.Grow(len(rich))
	for i := 0; i < len(rich); {
		if rich[i] == '<' {
			if m := xliffRichTagRE.FindStringSubmatch(rich[i:]); m != nil {
				if n := sdlWriteTag(&b, rich[i:], m, id); n > 0 {
					i += n
					continue
				}
			}
		}
		end := len(rich)
		if next := strings.IndexByte(rich[i+1:], '<'); next >= 0 {
			end = i + 1 + next
		}
		b.WriteString(xmlEscapeText(rich[i:end]))
		i = end
	}
	return b.String()
}

// sdlWriteTag writes the tag that starts rest (matched as m) and returns how
// many bytes of rest it took, 0 when rest does not start a tag after all.
func sdlWriteTag(b *strings.Builder, rest string, m []string, id func(sdlTag) string) int {
	closing, element, selfClose := m[1] == "/", m[2], m[4] == "/"
	name := sdlTagName(element, m[3])
	placeholder := func(n int, display string) int {
		markup := xliffRichToXML(rest[:n])
		if display == "" {
			display = markup
		}
		fmt.Fprintf(b, `<x id="%s"/>`, id(sdlTag{markup: markup, raw: rest[:n], display: display, name: name}))
		return n
	}
	switch {
	case closing:
		if isOpaqueInlineElement(element) {
			return 0
		}
		b.WriteString("</g>")
		return len(m[0])
	case isOpaqueInlineElement(element) && !selfClose:
		// The whole element, content included, is one placeholder, shown
		// as the native markup it holds.
		endTag := "</" + element + ">"
		end := strings.Index(rest[len(m[0]):], endTag)
		if end < 0 {
			return 0
		}
		native := xmlUnescapeAttr(rest[len(m[0]) : len(m[0])+end])
		return placeholder(len(m[0])+end+len(endTag), native)
	case selfClose || isOpaqueInlineElement(element):
		return placeholder(len(m[0]), "")
	case isEmptyInlineElement(element):
		// Stored as <x id="1"></x>.
		n := len(m[0])
		if strings.HasPrefix(rest[n:], "</"+element+">") {
			n += len("</" + element + ">")
		}
		return placeholder(n, "")
	default:
		markup := xliffRichToXML(m[0])
		fmt.Fprintf(b, `<g id="%s">`, id(sdlTag{markup: markup, raw: m[0], display: markup, name: name, paired: true}))
		return len(m[0])
	}
}

// sdlTagName is the name Trados shows for a tag: its ctype when it has one,
// else the element name.
func sdlTagName(element, attrs string) string {
	for _, a := range xliffRichAttrRE.FindAllStringSubmatch(attrs, -1) {
		if a[1] == "ctype" {
			if v := a[2] + a[3]; v != "" {
				return v
			}
		}
	}
	return element
}

// writeSDLTagDefs writes the header's tag-defs.
func writeSDLTagDefs(b *strings.Builder, t *sdlTagTable) {
	if len(t.defs) == 0 {
		return
	}
	b.WriteString(`<tag-defs xmlns="` + sdlNamespace + `">`)
	for _, d := range t.defs {
		name := xmlEscapeAttr(d.tag.name)
		fmt.Fprintf(b, `<tag id="%s">`, d.id)
		if d.tag.paired {
			fmt.Fprintf(b, `<bpt name="%s" word-end="false">%s</bpt>`, name, xmlEscapeText(d.tag.display))
			fmt.Fprintf(b, `<ept name="%s" word-end="false">%s</ept>`, name, xmlEscapeText("</"+pairedElementName(d.tag.markup)+">"))
		} else {
			fmt.Fprintf(b, `<ph name="%s" word-end="false">%s</ph>`, name, xmlEscapeText(d.tag.display))
		}
		b.WriteString(`</tag>`)
	}
	b.WriteString(`</tag-defs>`)
}

// pairedElementName is the element name of a stored start tag.
func pairedElementName(open string) string {
	if m := xliffRichTagRE.FindStringSubmatch(open); m != nil {
		return m[2]
	}
	return "g"
}
