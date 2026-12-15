package parser

import (
	"encoding/xml"
	"html"
	"regexp"
	"strings"
)

// XLIFF 2 inline codes are stored in the XLIFF 1.2 tag model, the one the
// editor, QA, TMX and the tag chips read:
//
//	<pc …>text</pc>  ↔ <g …>text</g>
//	<ph …/>          ↔ <x …/>
//	<sc id="1" …/>   ↔ <bx id="1" rid="1" …/>   (rid pairs the chips)
//	<ec startRef="1" …/> ↔ <ex startRef="1" rid="1" …/>
//	any other empty element (sm, em, cp) ↔ <x … ctype="x-xliff2-sm"/>
//	any other element with content (mrk) ↔ <bpt>escaped start tag</bpt>
//	  content <ept>escaped end tag</ept>
//
// Every 2.0 attribute is kept as written, so the export writes the file's
// own markup back. 1.2 names never occur in a 2.0 document, so the mapping
// runs both ways. An empty marker is an <x> rather than a <ph> holding its
// markup, because a <ph> chip shows its content: the translator would read
// `<sm id="m2" type="comment"/>` where a short `{m2}` belongs.

var xliff2ToTag = map[string]string{"pc": "g", "ph": "x", "sc": "bx", "ec": "ex"}

// xliff2MarkerCtype prefixes the ctype that names an empty 2.0 element with
// no 1.2 equivalent. Its own prefix, not `x-xml-`, so an XML-format chip
// copied in from a TM never turns into a made-up 2.0 element on export.
const xliff2MarkerCtype = "x-xliff2-"

// xliff2InlineClose is what an open inline element writes at its end tag.
type xliff2InlineClose struct {
	tag    string // the 1.2 end tag to write, "" for none
	native string // for an opaque element: its id; the end tag is wrapped in <ept>
	opaque bool
}

// inline reads the content of a <source> or <target> through its end tag:
// the plain text and, when it holds inline codes, the rich text.
func (w *xliff2Walker) inline() (plain, rich string, err error) {
	var plainBuf, richBuf strings.Builder
	hasTags := false
	var open []xliff2InlineClose
	for {
		before := int(w.d.InputOffset())
		tok, err := w.d.Token()
		if err != nil {
			return "", "", err
		}
		raw := string(w.content[before:int(w.d.InputOffset())])
		switch t := tok.(type) {
		case xml.CharData:
			richBuf.Write(t)
			plainBuf.Write(t)
		case xml.StartElement:
			hasTags = true
			selfClosing := strings.HasSuffix(raw, "/>")
			if name, ok := xliff2ToTag[t.Name.Local]; ok && isXLIFF2CoreNS(t.Name.Space) {
				attrs := xliff2Attrs(raw)
				switch name {
				case "bx":
					attrs += ` rid="` + xmlEscapeAttr(xmlAttr(t, "id")) + `"`
				case "ex":
					attrs += ` rid="` + xmlEscapeAttr(xmlAttr(t, "startRef")) + `"`
				}
				richBuf.WriteString("<" + name + attrs + ">")
				open = append(open, xliff2InlineClose{tag: "</" + name + ">"})
				continue
			}
			if selfClosing {
				richBuf.WriteString("<x" + xliff2Attrs(raw) + ` ctype="` + xmlEscapeAttr(xliff2MarkerCtype+rawElementName(raw)) + `">`)
				open = append(open, xliff2InlineClose{tag: "</x>"})
				continue
			}
			id := idAttr(xmlAttr(t, "id"))
			richBuf.WriteString("<bpt" + id + ">" + xmlEscapeText(raw) + "</bpt>")
			open = append(open, xliff2InlineClose{native: id, opaque: true})
		case xml.EndElement:
			if len(open) == 0 {
				if !hasTags {
					return plainBuf.String(), "", nil
				}
				return plainBuf.String(), richBuf.String(), nil
			}
			c := open[len(open)-1]
			open = open[:len(open)-1]
			if c.opaque {
				richBuf.WriteString("<ept" + c.native + ">" + xmlEscapeText(raw) + "</ept>")
			} else {
				richBuf.WriteString(c.tag)
			}
		}
	}
}

// isXLIFF2CoreNS reports whether an element is in the XLIFF 2 core namespace
// (or none), so a module's element of the same local name is no code.
func isXLIFF2CoreNS(space string) bool {
	return space == "" || strings.HasPrefix(space, "urn:oasis:names:tc:xliff:document:2")
}

// rawElementName is the element name of a raw start tag as written, prefix
// included: `sm` from `<sm id="m2"/>`.
func rawElementName(raw string) string {
	name := strings.TrimPrefix(raw, "<")
	if i := strings.IndexAny(name, " \t\r\n/>"); i >= 0 {
		name = name[:i]
	}
	return name
}

func idAttr(id string) string {
	if id == "" {
		return ""
	}
	return ` id="` + xmlEscapeAttr(id) + `"`
}

// xliff2Attrs is the attributes of a raw start tag as written, prefixes
// included, each double-quoted with its value escaped for rich text.
func xliff2Attrs(raw string) string {
	var b strings.Builder
	head := raw
	if i := strings.IndexAny(raw, " \t\r\n"); i >= 0 {
		head = raw[i:]
	} else {
		return ""
	}
	for _, a := range xliffRichAttrRE.FindAllStringSubmatch(head, -1) {
		val := a[2]
		if val == "" {
			val = a[3]
		}
		b.WriteString(" " + a[1] + `="` + xmlEscapeAttr(html.UnescapeString(val)) + `"`)
	}
	return b.String()
}

// --- export: 1.2 tag model back to XLIFF 2 ---

var (
	tag12RE       = regexp.MustCompile(`<(/?)([\w:.-]+)((?:\s+[\w:.-]+\s*=\s*(?:"[^"]*"|'[^']*'))*)\s*(/?)>`)
	ridAttrRE     = regexp.MustCompile(`\s+rid\s*=\s*(?:"[^"]*"|'[^']*')`)
	markerAttrRE  = regexp.MustCompile(`\s+ctype\s*=\s*"` + xliff2MarkerCtype + `([\w:.-]+)"`)
	nativeEmptyRE = regexp.MustCompile(`^<[\w:.-]+(?:\s[^<>]*)?/>$`)
	nativeOpenRE  = regexp.MustCompile(`^<([\w:.-]+)(?:\s[^<>]*)?>$`)
	nativeCloseRE = regexp.MustCompile(`^</([\w:.-]+)\s*>$`)
)

var tagToXLIFF2 = map[string]string{"g": "pc", "x": "ph", "bx": "sc", "ex": "ec"}

// xliff2Piece is one piece of exported target content: text or markup.
type xliff2Piece struct {
	out string
	// For markup from <bpt>/<ept>: the native element name, so unmatched
	// halves can be dropped.
	openName, closeName string
}

// xliff2FromXLIFF12 turns target content written in the 1.2 tag model
// (xliffTargetFor's output, well-formed XML) into XLIFF 2 content. A tag
// that maps to nothing in 2.0, such as one copied from another format's TM,
// is dropped with its native content; its text stays. A native start or end
// tag left without its other half (a chip the translator deleted) is
// dropped, so the document stays well-formed.
func xliff2FromXLIFF12(xml12 string) string {
	var pieces []xliff2Piece
	for i := 0; i < len(xml12); {
		loc := tag12RE.FindStringSubmatchIndex(xml12[i:])
		if loc == nil {
			pieces = append(pieces, xliff2Piece{out: xml12[i:]})
			break
		}
		if loc[0] > 0 {
			pieces = append(pieces, xliff2Piece{out: xml12[i : i+loc[0]]})
		}
		m := func(k int) string {
			if loc[2*k] < 0 {
				return ""
			}
			return xml12[i+loc[2*k] : i+loc[2*k+1]]
		}
		closing, name, attrs, selfClose := m(1) == "/", m(2), m(3), m(4) == "/"
		next := i + loc[1]
		switch {
		case name == "ph" || name == "bpt" || name == "ept" || name == "it":
			// Opaque: content through the end tag is native markup.
			end := next
			content := ""
			if !closing && !selfClose {
				if j := strings.Index(xml12[next:], "</"+name+">"); j >= 0 {
					content = html.UnescapeString(xml12[next : next+j])
					end = next + j + len("</"+name+">")
				}
			}
			next = end
			switch {
			case name == "ph" && nativeEmptyRE.MatchString(content):
				pieces = append(pieces, xliff2Piece{out: content})
			case name == "bpt" && nativeOpenRE.MatchString(content):
				pieces = append(pieces, xliff2Piece{out: content, openName: nativeOpenRE.FindStringSubmatch(content)[1]})
			case name == "ept" && nativeCloseRE.MatchString(content):
				pieces = append(pieces, xliff2Piece{out: content, closeName: nativeCloseRE.FindStringSubmatch(content)[1]})
			}
		case tagToXLIFF2[name] != "":
			to := tagToXLIFF2[name]
			attrs = ridAttrRE.ReplaceAllString(attrs, "")
			if name == "x" {
				// An empty 2.0 marker (sm, em, cp) goes back under its own name.
				if mk := markerAttrRE.FindStringSubmatch(attrs); mk != nil {
					to, attrs = mk[1], markerAttrRE.ReplaceAllString(attrs, "")
				}
			}
			switch {
			case closing:
				if to == "pc" {
					pieces = append(pieces, xliff2Piece{out: "</pc>"})
				}
			case to == "pc" && !selfClose:
				pieces = append(pieces, xliff2Piece{out: "<pc" + attrs + ">"})
			case to == "pc":
				pieces = append(pieces, xliff2Piece{out: "<pc" + attrs + "></pc>"})
			default:
				pieces = append(pieces, xliff2Piece{out: "<" + to + attrs + "/>"})
			}
		}
		i = next
	}
	keepMatchedNative(pieces)
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(p.out)
	}
	return b.String()
}

// keepMatchedNative blanks the native start and end tags that have no other
// half, pairing them by nesting.
func keepMatchedNative(pieces []xliff2Piece) {
	var open []int
	for i, p := range pieces {
		switch {
		case p.openName != "":
			open = append(open, i)
		case p.closeName != "":
			if n := len(open); n > 0 && pieces[open[n-1]].openName == p.closeName {
				open = open[:n-1]
				continue
			}
			pieces[i].out = ""
		}
	}
	for _, i := range open {
		pieces[i].out = ""
	}
}
