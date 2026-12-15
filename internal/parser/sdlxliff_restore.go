package parser

import (
	"fmt"
	"strconv"
	"strings"
)

// RestoreSDLTags gives an SDLXLIFF target back the tags OpenLoc stored. A
// generated SDLXLIFF names each tag by a tag-def id (SerializeBilingualSDLXLIFF),
// and Trados writes the target with those ids. The file's source holds the
// same tags as the stored source, in the same order, so the n-th source tag
// of the file is the n-th stored one; each target tag is replaced by the
// stored tag its id stands for, written exactly as stored. ok is false, and
// the target unchanged, when the file's source already holds the stored tags
// (an uploaded SDLXLIFF) or its tags do not line up with the stored ones
// (count or kind). A target tag whose id the source does not have becomes a
// new line-break tag when lineBreaks (SDLLineBreakTagIDs) names its id, the
// form the editor saves a typed line break in; any other is kept.
//
// The file's plain text has nothing for a tag, while OpenLoc's has "\n" for
// a self-closing line-break tag (lineBreakText), so plain is filePlain with
// those breaks put back. It stays filePlain when the target's text does not
// read as filePlain.
func RestoreSDLTags(storedSource, fileSource, fileTarget, filePlain string, lineBreaks map[string]bool) (rich, plain string, ok bool) {
	if XLIFFRichTextEqual(storedSource, fileSource) {
		return fileTarget, filePlain, false
	}
	stored := storedSDLTags(storedSource)
	ids := fileSDLTags(fileSource)
	if len(stored) == 0 || len(stored) != len(ids) {
		return fileTarget, filePlain, false
	}
	byID := make(map[string]sdlTag, len(ids))
	for i, ft := range ids {
		if ft.paired != stored[i].paired {
			return fileTarget, filePlain, false
		}
		byID[ft.id] = stored[i]
	}

	nextID := maxNumericTagID(storedSource)
	var b strings.Builder
	b.Grow(len(fileTarget) + len(fileTarget)/4)
	// text is the target's text alone; withBreaks adds each written tag's
	// plain text.
	var text, withBreaks strings.Builder
	writeTag := func(tag string) {
		b.WriteString(tag)
		withBreaks.WriteString(lineBreakText(tag))
	}
	var open []string // closing tags of the open paired tags, innermost last
	for i := 0; i < len(fileTarget); {
		m := xliffRichTagRE.FindStringSubmatch(fileTarget[i:])
		if fileTarget[i] != '<' || m == nil {
			end := len(fileTarget)
			if next := strings.IndexByte(fileTarget[i+1:], '<'); next >= 0 {
				end = i + 1 + next
			}
			b.WriteString(fileTarget[i:end])
			chunk := xmlUnescapeText(fileTarget[i:end])
			text.WriteString(chunk)
			withBreaks.WriteString(chunk)
			i = end
			continue
		}
		closing, element := m[1] == "/", m[2]
		n := len(m[0])
		switch {
		case closing && element == "g" && len(open) > 0:
			b.WriteString(open[len(open)-1])
			open = open[:len(open)-1]
		case !closing && (element == "g" || element == "x"):
			if element == "x" && m[4] != "/" && strings.HasPrefix(fileTarget[i+n:], "</x>") {
				n += len("</x>")
			}
			tag, ok := byID[tagID(m[3])]
			switch {
			case ok && element == "g" && tag.paired:
				b.WriteString(tag.raw)
				open = append(open, "</"+pairedElementName(tag.markup)+">")
			case ok && element == "x" && !tag.paired:
				writeTag(tag.raw)
			case !ok && element == "x" && lineBreaks[tagID(m[3])]:
				nextID++
				writeTag(fmt.Sprintf(`<x id="%d" ctype="lb" original_tag="br"/>`, nextID))
			default:
				b.WriteString(fileTarget[i : i+n])
				if element == "g" {
					open = append(open, "</g>")
				}
			}
		default:
			b.WriteString(m[0])
		}
		i += n
	}
	if text.String() != filePlain {
		return b.String(), filePlain, true
	}
	return b.String(), withBreaks.String(), true
}

// sdlFileTag is a tag of a file's rich text: its id and whether it pairs.
type sdlFileTag struct {
	id     string
	paired bool
}

// fileSDLTags lists the <g> and <x> tags of a file's rich text in order.
func fileSDLTags(rich string) []sdlFileTag {
	var out []sdlFileTag
	for i := strings.IndexByte(rich, '<'); i >= 0 && i < len(rich); {
		m := xliffRichTagRE.FindStringSubmatch(rich[i:])
		if m != nil && m[1] == "" && (m[2] == "g" || m[2] == "x") {
			out = append(out, sdlFileTag{id: tagID(m[3]), paired: m[2] == "g"})
		} else if m != nil && m[1] == "" {
			// Another inline element: not a file this restores.
			return nil
		}
		next := strings.IndexByte(rich[i+1:], '<')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return out
}

// storedSDLTags lists the tags of stored rich text as the SDLXLIFF writer
// numbers them.
func storedSDLTags(rich string) []sdlTag {
	if rich == "" || !balancedInlineTags(rich) {
		return nil
	}
	var out []sdlTag
	sdlContent("", rich, func(t sdlTag) string {
		out = append(out, t)
		return ""
	})
	return out
}

// tagID is the id attribute of a tag's attribute text.
func tagID(attrs string) string {
	for _, a := range xliffRichAttrRE.FindAllStringSubmatch(attrs, -1) {
		if a[1] == "id" {
			return a[2] + a[3]
		}
	}
	return ""
}

// maxNumericTagID is the highest numeric id among a rich text's tags, so a
// new tag can take the next one; 0 when none is numeric.
func maxNumericTagID(rich string) int {
	highest := 0
	for i := strings.IndexByte(rich, '<'); i >= 0; {
		if m := xliffRichTagRE.FindStringSubmatch(rich[i:]); m != nil {
			if n, err := strconv.Atoi(tagID(m[3])); err == nil && n > highest {
				highest = n
			}
		}
		next := strings.IndexByte(rich[i+1:], '<')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return highest
}
