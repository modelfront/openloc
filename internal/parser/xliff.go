package parser

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// XLIFF parses XLIFF 1.2 and SDLXLIFF files, and XLIFF 2.x (xliff2.go).
// Segments are extracted from <trans-unit> elements (skipping translate="no").
// For SDLXLIFF, segments come from <seg-source> <mrk mtype="seg"> elements.
// Key format: "{trans-unit-id}" or "{trans-unit-id}:{mrk-mid}" for multi-segment units.
// Ids are unique only within one <file>, so a unit whose id an earlier unit
// already has is keyed "f{N}/{trans-unit-id}", N being its <file>'s position.
type XLIFF struct {
	// KeepNoTranslate makes Parse return the translate="no" units too, each
	// marked Segment.NoTranslate: a TM import counts them and can take them.
	KeepNoTranslate bool
}

func (p XLIFF) Parse(content []byte) ([]Segment, error) {
	if isXLIFF2(content) {
		return parseXLIFF2(content, p.KeepNoTranslate)
	}
	var segments []Segment
	err := walkAllTransUnits(content, func(u xliffUnit) {
		noTranslate := u.tu.translate == "no"
		if noTranslate && !p.KeepNoTranslate {
			return
		}
		for _, s := range u.tu.segments() {
			if seg, ok := xliffSegment(s, len(segments)); ok {
				seg.NoTranslate = noTranslate
				segments = append(segments, seg)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if len(segments) == 0 {
		return nil, fmt.Errorf("no translatable segments found")
	}
	return segments, nil
}

// xliffSegment is the Segment at position pos for a parsed XLIFF segment;
// false when it has no text and no tags.
func xliffSegment(s parsedSeg, pos int) (Segment, bool) {
	if strings.TrimSpace(s.text) == "" && !TagOnly(s.text, s.richText) {
		return Segment{}, false
	}
	// XLIFF exports often carry HTML inline markup as entity-escaped text
	// inside <source>/<target>: `<b>{name}</b>` ships as
	// `&lt;b&gt;{name}&lt;/b&gt;`, which the XML decoder un-escapes. It goes
	// through inline tag detection like JSON, TXT and XLSX, unless the file's
	// own inline elements already made rich text, which takes precedence.
	srcText, srcRich := s.text, s.richText
	if srcRich == "" {
		srcText, srcRich = DetectInlineTags(s.text)
	}
	tgtText, tgtRich := s.target, s.targetRich
	if tgtRich == "" && s.target != "" {
		tgtText, tgtRich = DetectInlineTags(s.target)
	}
	// A tag-only side has no text at all, not the blanks between its tags.
	if TagOnly(srcText, srcRich) {
		srcText = ""
	}
	if TagOnly(tgtText, tgtRich) {
		tgtText = ""
	}
	return Segment{
		Key:            s.key,
		Text:           srcText,
		RichText:       srcRich,
		Target:         tgtText,
		TargetRichText: tgtRich,
		Position:       pos,
		Meta:           s.meta,
		StringID:       s.stringID,
		Notes:          s.notes,
		FileNotes:      s.fileNotes,
		MaxLength:      s.maxLength,
	}, true
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	xml.Escape(&buf, []byte(s))
	return buf.String()
}

// xliffTargetXML returns newText as XLIFF element content: rich text with
// well-formed inline tags keeps its tags; anything else, tag-like text a
// translator typed included, is escaped whole.
func xliffTargetXML(newText string) string {
	if HasInlineTag(newText) && balancedInlineTags(newText) {
		return xliffRichToXML(newText)
	}
	return xmlEscape(newText)
}

// xliffTargetFor returns translated as the XLIFF element content of the
// target of the source segments segs. A source whose markup is entity-escaped
// HTML, with no XLIFF inline elements, is chipped on import (XLIFF.Parse); its
// target gets the chips back as that HTML, written as text like the source,
// and a tag the source lacks is escaped as text (exportString).
func xliffTargetFor(translated string, segs ...parsedSeg) string {
	var source strings.Builder
	for _, s := range segs {
		if s.richText != "" {
			return xliffTargetXML(translated)
		}
		source.WriteString(s.text)
	}
	if _, rich := DetectInlineTags(source.String()); rich == "" {
		return xliffTargetXML(translated)
	}
	return xmlEscape(sourceInlineMarkup(translated, source.String()))
}

// --- internal trans-unit parsing ---

type transUnit struct {
	id           string
	keyID        string // id, made unique across <file> elements (see XLIFF)
	translate    string // "yes" (default) or "no"
	source       string // plain <source> text
	sourceRich   string // source with inline XLIFF tags (empty if no tags)
	segSource    []segMrk
	hasSegSource bool // the unit has a <seg-source>, even one with no <mrk mtype="seg">
	target       string
	targetRich   string
	segTarget    []segMrk
	hasTarget    bool
	meta         unitMeta // the CAT tool's status attributes (xliff_meta.go)
	resname      string
	notes        []string // the unit's own <note> elements
	fileNotes    []string // the notes of its <file> header
	maxWidth     string   // the maxwidth attribute, in sizeUnit
	sizeUnit     string
}

type segMrk struct {
	mid      string
	text     string
	richText string // text with inline XLIFF tags (empty if no tags)
}

type parsedSeg struct {
	key        string
	mid        string
	text       string
	richText   string // source with inline tags
	target     string
	targetRich string
	meta       *SegmentMeta
	stringID   string
	notes      []string
	fileNotes  []string
	maxLength  int
}

func (tu *transUnit) segments() []parsedSeg {
	// Prefer seg-source mrk segments (SDLXLIFF style)
	if len(tu.segSource) > 0 {
		targetByMid := make(map[string]string, len(tu.segTarget))
		targetRichByMid := make(map[string]string, len(tu.segTarget))
		for _, t := range tu.segTarget {
			targetByMid[t.mid] = t.text
			targetRichByMid[t.mid] = t.richText
		}

		multiSeg := len(tu.segSource) > 1
		var out []parsedSeg
		for _, m := range tu.segSource {
			key := tu.keyID
			mid := m.mid
			if multiSeg {
				key = tu.keyID + ":" + mid
			}
			out = append(out, parsedSeg{
				key: key, mid: mid,
				text: m.text, richText: m.richText,
				target: targetByMid[mid], targetRich: targetRichByMid[mid],
				meta:     tu.meta.meta(mid),
				stringID: tu.stringID(), notes: tu.notes, fileNotes: tu.fileNotes, maxLength: tu.maxLength(),
			})
		}
		return out
	}
	// Tags that Trados put in no <mrk mtype="seg"> are no segment: Trados does
	// not count them. Text outside any segment still imports.
	noText := strings.TrimSpace(tu.source) == ""
	if !noText || (TagOnly(tu.source, tu.sourceRich) && !tu.hasSegSource) {
		return []parsedSeg{{
			key: tu.keyID, text: tu.source, richText: tu.sourceRich,
			target: tu.target, targetRich: tu.targetRich,
			meta:     tu.meta.meta(""),
			stringID: tu.stringID(), notes: tu.notes, fileNotes: tu.fileNotes, maxLength: tu.maxLength(),
		}}
	}
	return nil
}

func parseTransUnit(decoder *xml.Decoder, start xml.StartElement) transUnit {
	tu := transUnit{translate: "yes"}
	tu.meta.unitAttrs = start.Attr
	for _, a := range start.Attr {
		switch a.Name.Local {
		case "id":
			tu.id = a.Value
		case "translate":
			tu.translate = a.Value
		case "resname":
			tu.resname = a.Value
		case "maxwidth":
			tu.maxWidth = a.Value
		case "size-unit":
			tu.sizeUnit = a.Value
		}
	}

	depth := 1
	var inSegSource, inTarget bool
	// Track inline XLIFF tags inside <target> for non-SDLXLIFF files.
	// SDLXLIFF uses <mrk> segments (handled separately), but standard XLIFF
	// has inline tags (bpt/ept/ph/etc.) directly inside <target>.
	var targetPlain, targetRich strings.Builder
	targetHasTags := false
	targetHiddenDepth := 0
	targetOpaqueDepth := 0

	for depth > 0 {
		tok, err := decoder.Token()
		if err != nil {
			break
		}

		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			// The segment is the unit's own <source> and <target>, its direct
			// children (depth 2). Tools nest TM matches with their own pair
			// (memoQ's <mq:insertedmatch>), which must not replace it.
			directChild := depth == 2
			switch t.Name.Local {
			case "alt-trans":
				tu.meta.addAltTrans(t)
				// A TM/MT candidate with its own <source> and <target>; it
				// must not overwrite the trans-unit's own pair.
				if err := decoder.Skip(); err != nil {
					return tu
				}
				depth--
			case "source":
				if !inSegSource && directChild {
					plain, rich := collectTextWithTags(decoder)
					depth-- // collectTextWithTags consumed the closing </source>
					tu.source = strings.TrimSpace(plain)
					tu.sourceRich = rich
				}
			case "note":
				if directChild {
					text, err := readNote(decoder, t)
					if err != nil {
						return tu
					}
					depth-- // readNote consumed the closing </note>
					if text != "" {
						tu.notes = append(tu.notes, text)
					}
				}
			case "seg-source":
				inSegSource = true
				tu.hasSegSource = true
			case "target":
				if !inSegSource && directChild {
					inTarget = true
					tu.hasTarget = true
					tu.meta.targetAttrs = t.Attr
					targetPlain.Reset()
					targetRich.Reset()
					targetHasTags = false
					targetHiddenDepth = 0
					targetOpaqueDepth = 0
				}
			case "mrk":
				mid := xmlAttr(t, "mid")
				mtype := xmlAttr(t, "mtype")
				if mtype == "seg" && mid != "" {
					plain, rich := collectTextWithTags(decoder)
					depth-- // collectTextWithTags consumed the closing </mrk>
					if inSegSource || !inTarget {
						tu.segSource = append(tu.segSource, segMrk{mid: mid, text: plain, richText: rich})
					} else if inTarget {
						tu.segTarget = append(tu.segTarget, segMrk{mid: mid, text: plain, richText: rich})
					}
				}
			case "seg":
				if attrNamespace(t.Name.Space) == nsSDL {
					tu.meta.addSDLSeg(t)
				}
			case "prev-origin":
				if attrNamespace(t.Name.Space) == nsSDL {
					tu.meta.addSDLPrevOrigin(t)
				}
			case "value":
				if key := xmlAttr(t, "key"); attrNamespace(t.Name.Space) == nsSDL && sdlReadValues[key] && tu.meta.lastSDLSeg != "" {
					v, _ := collectTextWithTags(decoder)
					depth-- // collectTextWithTags consumed the closing </sdl:value>
					tu.meta.addSDLValue(key, v)
				}
			default:
				if inTarget && isXLIFFInlineElement(t.Name.Local) {
					targetHasTags = true
					targetRich.WriteString(serializeStartElement(t))
					if t.Name.Local == "bpt" || t.Name.Local == "ept" || t.Name.Local == "it" {
						targetHiddenDepth++
					}
					if isOpaqueInlineElement(t.Name.Local) {
						targetOpaqueDepth++
					}
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "seg":
				if attrNamespace(t.Name.Space) == nsSDL {
					tu.meta.endSDLSeg()
				}
			case "seg-source":
				inSegSource = false
			case "target":
				if inTarget {
					inTarget = false
					tu.target = strings.TrimSpace(targetPlain.String())
					if targetHasTags {
						tu.targetRich = targetRich.String()
					}
				}
			default:
				if inTarget && isXLIFFInlineElement(t.Name.Local) {
					targetRich.WriteString("</" + t.Name.Local + ">")
					if (t.Name.Local == "bpt" || t.Name.Local == "ept" || t.Name.Local == "it") && targetHiddenDepth > 0 {
						targetHiddenDepth--
					}
					if isOpaqueInlineElement(t.Name.Local) && targetOpaqueDepth > 0 {
						targetOpaqueDepth--
					}
				}
			}
		case xml.CharData:
			if inTarget {
				writeRichCharData(&targetRich, t, targetOpaqueDepth > 0)
				if targetHiddenDepth == 0 {
					targetPlain.Write(t)
				}
			}
		}
	}

	return tu
}

// collectText reads all text until the closing tag, stripping inline elements.
func collectText(decoder *xml.Decoder) string {
	plain, _ := collectTextWithTags(decoder)
	return plain
}

// collectTextWithTags reads text AND inline XLIFF elements, returning both
// plain text (for display/search) and rich text (with tags, for round-trip).
// If no inline tags are found, rich == "". In rich text, the content of
// bpt/ept/ph/it and every attribute value stay XML-escaped; text runs are
// stored unescaped, as the editor and the other parsers store them.
func collectTextWithTags(decoder *xml.Decoder) (plain, rich string) {
	var plainBuf, richBuf strings.Builder
	hasTags := false
	depth := 1
	hiddenDepth := 0 // >0 when inside bpt/ept/it (formatting markup hidden from plain text)
	opaqueDepth := 0 // >0 when inside an element whose content is native markup
	for depth > 0 {
		tok, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if isXLIFFInlineElement(t.Name.Local) {
				hasTags = true
				richBuf.WriteString(serializeStartElement(t))
				// bpt/ept/it content is formatting markup (e.g. <b>, </b>) — hide from plain text
				// ph/x/g/hi/sub content is visible placeholders — show in plain text
				if t.Name.Local == "bpt" || t.Name.Local == "ept" || t.Name.Local == "it" {
					hiddenDepth++
				}
				if isOpaqueInlineElement(t.Name.Local) {
					opaqueDepth++
				}
			}
		case xml.EndElement:
			depth--
			if isXLIFFInlineElement(t.Name.Local) {
				richBuf.WriteString("</" + t.Name.Local + ">")
				if (t.Name.Local == "bpt" || t.Name.Local == "ept" || t.Name.Local == "it") && hiddenDepth > 0 {
					hiddenDepth--
				}
				if isOpaqueInlineElement(t.Name.Local) && opaqueDepth > 0 {
					opaqueDepth--
				}
			}
		case xml.CharData:
			writeRichCharData(&richBuf, t, opaqueDepth > 0)
			if hiddenDepth == 0 {
				plainBuf.Write(t)
			}
		}
	}
	if !hasTags {
		return plainBuf.String(), ""
	}
	return plainBuf.String(), richBuf.String()
}

// isXLIFFInlineElement returns true for XLIFF 1.2 inline elements.
func isXLIFFInlineElement(name string) bool {
	switch name {
	case "bpt", "ept", "ph", "it", "x", "bx", "ex", "g", "hi", "sub":
		return true
	}
	return false
}

// serializeStartElement re-serializes an xml.StartElement to its XML string.
func serializeStartElement(el xml.StartElement) string {
	var buf strings.Builder
	buf.WriteString("<")
	buf.WriteString(el.Name.Local)
	for _, a := range el.Attr {
		buf.WriteString(" ")
		buf.WriteString(a.Name.Local)
		buf.WriteString(`="`)
		buf.WriteString(xmlEscapeAttr(a.Value))
		buf.WriteString(`"`)
	}
	buf.WriteString(">")
	return buf.String()
}

func xmlAttr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
