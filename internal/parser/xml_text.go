package parser

import (
	"encoding/xml"
	"fmt"
	"strings"
	"unicode/utf8"
)

// --- text decoding with an offset map ---

// xmlUnescape decodes XML character references and named entities, returning
// the decoded text alongside an index map: offsets[i] is the byte offset in
// raw that produced decoded byte i. offsets has len(plain)+1 entries, the last
// being len(raw), so a decoded range maps cleanly onto a source range.
//
// The offset map is the whole point — sentence splitting works on decoded
// text, but splicing has to happen at raw byte positions, and "&lt;" is four
// raw bytes for one decoded one.
func xmlUnescape(raw string) (string, []int) { return xmlDecode(raw, true) }

// xmlUnescapeText decodes like xmlUnescape, without the offset map, which
// costs eight bytes per byte of text.
func xmlUnescapeText(raw string) string {
	plain, _ := xmlDecode(raw, false)
	return plain
}

// xmlDecode decodes raw; with track it also builds xmlUnescape's offset map.
func xmlDecode(raw string, track bool) (string, []int) {
	// Fast path: no entities means decoded and raw are byte-identical.
	if !strings.ContainsRune(raw, '&') {
		if !track {
			return raw, nil
		}
		offsets := make([]int, len(raw)+1)
		for i := range offsets {
			offsets[i] = i
		}
		return raw, offsets
	}

	var b strings.Builder
	var offsets []int
	if track {
		offsets = make([]int, 0, len(raw)+1)
	}

	i := 0
	for i < len(raw) {
		if raw[i] != '&' {
			b.WriteByte(raw[i])
			if track {
				offsets = append(offsets, i)
			}
			i++
			continue
		}

		semi := strings.IndexByte(raw[i:], ';')
		// Entity names are short; a distant or missing ';' means this is a
		// bare ampersand, not a reference.
		if semi < 0 || semi > 32 {
			b.WriteByte(raw[i])
			if track {
				offsets = append(offsets, i)
			}
			i++
			continue
		}

		body := raw[i+1 : i+semi]
		decoded, ok := decodeXMLEntity(body)
		if !ok {
			b.WriteByte(raw[i])
			if track {
				offsets = append(offsets, i)
			}
			i++
			continue
		}

		// Every byte of the decoded value maps back to the '&' that produced
		// it, so a break can never land inside a reference.
		for j := 0; j < len(decoded); j++ {
			if track {
				offsets = append(offsets, i)
			}
		}
		b.WriteString(decoded)
		i += semi + 1
	}

	if track {
		offsets = append(offsets, len(raw))
	}
	return b.String(), offsets
}

// xmlDecodeText is xmlUnescape that also reads CDATA sections, whose content
// is text as is. sections[i] is the raw range of the whole CDATA section,
// markers included, that decoded byte i came from, and the zero range for a
// byte from outside one. A section with no "]]>" runs to the end of raw.
func xmlDecodeText(raw string) (string, []int, []TextRange) {
	const open, end = "<![CDATA[", "]]>"
	if !strings.Contains(raw, open) {
		decoded, offsets := xmlUnescape(raw)
		return decoded, offsets, make([]TextRange, len(decoded))
	}
	var b strings.Builder
	offsets := make([]int, 0, len(raw)+1)
	sections := make([]TextRange, 0, len(raw))
	for base := 0; base < len(raw); {
		i := strings.Index(raw[base:], open)
		if i < 0 {
			i = len(raw) - base
		}
		text, offs := xmlUnescape(raw[base : base+i])
		b.WriteString(text)
		for _, o := range offs[:len(text)] {
			offsets = append(offsets, base+o)
			sections = append(sections, TextRange{})
		}
		marker := base + i
		if marker >= len(raw) {
			break
		}
		from := marker + len(open)
		to := len(raw)
		next := to
		if j := strings.Index(raw[from:], end); j >= 0 {
			to = from + j
			next = to + len(end)
		}
		b.WriteString(raw[from:to])
		for k := from; k < to; k++ {
			offsets = append(offsets, k)
			sections = append(sections, TextRange{Start: marker, End: next})
		}
		base = next
	}
	offsets = append(offsets, len(raw))
	return b.String(), offsets, sections
}

// xmlPlainText decodes like xmlDecodeText and returns the text alone; without
// a CDATA section it builds no offset map.
func xmlPlainText(raw string) string {
	if !strings.Contains(raw, "<![CDATA[") {
		return xmlUnescapeText(raw)
	}
	text, _, _ := xmlDecodeText(raw)
	return text
}

// xmlCDATAText writes s as one CDATA section; a "]]>" in s is split across
// two sections. Empty text writes nothing.
func xmlCDATAText(s string) string {
	if s == "" {
		return ""
	}
	return "<![CDATA[" + strings.ReplaceAll(s, "]]>", "]]]]><![CDATA[>") + "]]>"
}

// decodeXMLEntity decodes the body of an entity reference (the part between
// '&' and ';'), returning the replacement text.
func decodeXMLEntity(body string) (string, bool) {
	if body == "" {
		return "", false
	}
	if body[0] == '#' {
		var code int
		var err error
		if len(body) > 1 && (body[1] == 'x' || body[1] == 'X') {
			_, err = fmt.Sscanf(body[2:], "%x", &code)
		} else {
			_, err = fmt.Sscanf(body[1:], "%d", &code)
		}
		if err != nil || code <= 0 || code > utf8.MaxRune {
			return "", false
		}
		return string(rune(code)), true
	}
	switch body {
	case "lt":
		return "<", true
	case "gt":
		return ">", true
	case "amp":
		return "&", true
	case "quot":
		return `"`, true
	case "apos":
		return "'", true
	}
	if v, ok := xml.HTMLEntity[body]; ok {
		return v, true
	}
	return "", false
}
