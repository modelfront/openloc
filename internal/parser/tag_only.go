package parser

import (
	"regexp"
	"strings"
)

// inlineTagRE finds an XLIFF inline tag, start or end, with or without
// attributes. The editor's hasXliffTags (web/src/lib/xliff-tiptap.ts) uses
// the same pattern, so both sides agree on what holds a tag.
var inlineTagRE = regexp.MustCompile(`</?(bpt|ept|ph|it|x|bx|ex|g|hi)[\s>/]`)

// HasInlineTag reports whether s holds an XLIFF inline tag.
func HasInlineTag(s string) bool {
	return inlineTagRE.MatchString(s)
}

// TagOnly reports whether a segment is made only of inline tags: no text,
// and rich text with at least one inline tag (a page-number field, an image
// anchor). Such a segment is content, translated by keeping or moving its
// tags. The editor's isTagOnly (web/src/lib/segment-status.ts) is the same
// rule.
func TagOnly(text, rich string) bool {
	return strings.TrimSpace(text) == "" && HasInlineTag(rich)
}

// RichVisibleText is the text a reader sees in XLIFF rich text: its text
// runs, the content of <g>, <hi> and <sub> included; tags and the native
// markup inside bpt, ept, ph and it are left out.
func RichVisibleText(rich string) string {
	var b strings.Builder
	var opaque []string
	for i := 0; i < len(rich); {
		if rich[i] == '<' {
			if m := xliffRichTagRE.FindStringSubmatch(rich[i:]); m != nil && richTagAllowed(m, opaque) {
				closing, name, selfClose := m[1] == "/", m[2], m[4] == "/"
				switch {
				case closing && len(opaque) > 0 && opaque[len(opaque)-1] == name:
					opaque = opaque[:len(opaque)-1]
				case !closing && !selfClose && isOpaqueInlineElement(name):
					opaque = append(opaque, name)
				}
				i += len(m[0])
				continue
			}
		}
		end := len(rich)
		if next := strings.IndexByte(rich[i+1:], '<'); next >= 0 {
			end = i + 1 + next
		}
		if len(opaque) == 0 {
			b.WriteString(rich[i:end])
		}
		i = end
	}
	return b.String()
}

// HasTarget reports whether the file gives the segment a target: text, or
// only tags when the source is only tags too. A tags-only target on a source
// with text is untranslated.
func (s Segment) HasTarget() bool {
	return s.Target != "" || (TagOnly(s.Target, s.TargetRichText) && TagOnly(s.Text, s.RichText))
}
