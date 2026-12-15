package parser

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// XLIFF 2.x (2.0, 2.1, 2.2) is read by the same XLIFF parser, by version:
//
//   - Segments are the <segment> elements of each <unit>, in <file>/<group>*.
//     Key: the unit id, or "<unit id>:<segment id>" (the segment's position in
//     the unit, from 1, when it has no id) for a unit with several segments;
//     "f<N>/" prefixes a unit id an earlier <file> already has, as in 1.2.
//   - translate="no" on a file, group or unit leaves its units out.
//   - Unit name → StringID; <notes> of the file → FileNotes; <notes> of the
//     groups and unit → Notes, outermost first; slr:sizeRestriction in code points → MaxLength.
//   - <segment state subState> → SegmentMeta (xliff2Meta); export writes the
//     state back (xliff2_reconstruct.go).
//   - Inline codes map onto the 1.2 tag model the editor, QA and TMX know
//     (xliff2_inline.go).
//
// <ignorable> elements and module data such as mtc:matches are left as they
// are.

// isXLIFF2 reports whether content's root <xliff> element is version 2.x.
func isXLIFF2(content []byte) bool {
	loc := xliffRootTag.FindIndex(content)
	return loc != nil && xliffVersion2.Match(content[loc[0]:loc[1]])
}

// xliff2Segment is one <segment>: what Parse reports and the bytes it spans,
// from "<segment" through "</segment>".
type xliff2Segment struct {
	parsedSeg
	id         string
	start, end int
	hasTarget  bool
}

// xliff2Unit is one <unit> and its segments.
type xliff2Unit struct {
	keyID string
	// noTranslate: translate="no" on the unit, or on a group or file around it.
	noTranslate bool
	start       int // byte offset of the <unit> start tag
	segs        []xliff2Segment
}

// xliff2Scope is what a file or group passes on to the units inside it.
type xliff2Scope struct {
	// depth counts the enclosing <file> and <group> elements; past maxXMLDepth
	// the file is refused, as in every XML read.
	depth     int
	translate bool
	fileNotes []string // the <file>'s own <notes>
	notes     []string
	// codePoints: sizes are counted in characters (the general profile is
	// xliff:codepoints, the module's default).
	codePoints bool
}

type xliff2Walker struct {
	content   []byte
	d         *xml.Decoder
	file      int
	firstFile map[string]int
	// keepNoTranslate: units that are not translatable are visited too.
	keepNoTranslate bool
	visit           func(xliff2Unit)
}

// walkXLIFF2Units decodes every unit in document order and calls visit for
// each translatable one.
func walkXLIFF2Units(content []byte, visit func(xliff2Unit)) error {
	return walkXLIFF2(content, false, visit)
}

// walkXLIFF2 is walkXLIFF2Units that, with keepNoTranslate, also visits the
// units that are not translatable. Without it such a unit is not read at all,
// so its id never changes the key of a later unit.
func walkXLIFF2(content []byte, keepNoTranslate bool, visit func(xliff2Unit)) error {
	d := xml.NewDecoder(bytes.NewReader(content))
	d.Strict = false
	w := &xliff2Walker{content: content, d: d, firstFile: map[string]int{}, keepNoTranslate: keepNoTranslate, visit: visit}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("xml parse error: %w", err)
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "file" {
			w.file++
			if err := w.container(el, xliff2Scope{translate: true, codePoints: true}); err != nil {
				return fmt.Errorf("xml parse error: %w", err)
			}
		}
	}
}

// container reads a <file> or <group> through its end tag.
func (w *xliff2Walker) container(el xml.StartElement, scope xliff2Scope) error {
	scope.translate = xliff2Translate(el, scope.translate)
	scope.depth++
	if scope.depth > maxXMLDepth {
		return ErrXMLTooDeep
	}
	// Notes are capped as they are read (appendNotes) and clipped, so a nested
	// group or a unit adding its own copies at most the cap.
	scope.notes = slices.Clip(scope.notes)
	isFile := el.Name.Local == "file"
	for {
		start := int(w.d.InputOffset())
		tok, err := w.d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			switch {
			case t.Name.Local == "notes":
				notes, err := w.notes()
				if err != nil {
					return err
				}
				if isFile {
					scope.fileNotes = slices.Clip(appendNotes(scope.fileNotes, notes...))
				} else {
					scope.notes = slices.Clip(appendNotesUpTo(scope.notes, maxInheritedNotes, notes...))
				}
			case t.Name.Local == "group":
				if err := w.container(t, scope); err != nil {
					return err
				}
			case t.Name.Local == "unit":
				if err := w.unit(t, scope, start); err != nil {
					return err
				}
			case t.Name.Local == "profiles" && isSizeRestrictionNS(t.Name.Space):
				profile := xmlAttr(t, "generalProfile")
				scope.codePoints = profile == "" || profile == "xliff:codepoints"
				if err := w.d.Skip(); err != nil {
					return err
				}
			default:
				if err := w.d.Skip(); err != nil {
					return err
				}
			}
		}
	}
}

// notes reads a <notes> element through its end tag.
func (w *xliff2Walker) notes() ([]string, error) {
	var out []string
	for {
		tok, err := w.d.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return out, nil
		case xml.StartElement:
			if t.Name.Local != "note" {
				if err := w.d.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			text, err := readNote(w.d, t)
			if err != nil {
				return nil, err
			}
			if text != "" {
				out = append(out, text)
			}
		}
	}
}

// unit reads a <unit> through its end tag and visits it when translatable,
// or when the walker keeps the others.
func (w *xliff2Walker) unit(el xml.StartElement, scope xliff2Scope, unitStart int) error {
	noTranslate := !xliff2Translate(el, scope.translate)
	if noTranslate && !w.keepNoTranslate {
		return w.d.Skip()
	}
	id, name := xmlAttr(el, "id"), xmlAttr(el, "name")
	var approval string
	for _, a := range el.Attr {
		if a.Name.Local == "approval" && attrNamespace(a.Name.Space) == nsOpenLoc {
			approval = a.Value
		}
	}
	maxLength := 0
	if scope.codePoints {
		for _, a := range el.Attr {
			if a.Name.Local == "sizeRestriction" && isSizeRestrictionNS(a.Name.Space) {
				if n, err := strconv.Atoi(strings.TrimSpace(a.Value)); err == nil && n > 0 {
					maxLength = n
				}
			}
		}
	}
	notes := scope.notes
	var segs []xliff2Segment
	for done := false; !done; {
		start := int(w.d.InputOffset())
		tok, err := w.d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			done = true
		case xml.StartElement:
			switch t.Name.Local {
			case "notes":
				own, err := w.notes()
				if err != nil {
					return err
				}
				notes = slices.Clip(appendNotes(notes, own...))
			case "segment":
				seg, err := w.segment(t, start)
				if err != nil {
					return err
				}
				segs = append(segs, seg)
			default:
				if err := w.d.Skip(); err != nil {
					return err
				}
			}
		}
	}

	keyID := id
	if first, seen := w.firstFile[id]; !seen {
		w.firstFile[id] = w.file
	} else if first != w.file {
		keyID = fmt.Sprintf("f%d/%s", w.file, id)
	}
	stringID := name
	if stringID == "" && !machineUnitID.MatchString(id) {
		stringID = id
	}
	for i := range segs {
		s := &segs[i]
		s.key = keyID
		if len(segs) > 1 {
			sub := s.id
			if sub == "" {
				sub = strconv.Itoa(i + 1)
			}
			s.key = keyID + ":" + sub
		}
		s.stringID, s.notes, s.fileNotes, s.maxLength = stringID, notes, scope.fileNotes, maxLength
		// The unit's approval marker says which kind of confirmation its
		// segments carry, as on an XLIFF 1.2 <trans-unit>.
		if s.meta != nil && approval != "" {
			s.meta.Approval = approval
			s.meta.Raw["openloc:approval"] = approval
		}
	}
	w.visit(xliff2Unit{keyID: keyID, noTranslate: noTranslate, start: unitStart, segs: segs})
	return nil
}

// segment reads a <segment> that starts at byte start through its end tag.
func (w *xliff2Walker) segment(el xml.StartElement, start int) (xliff2Segment, error) {
	seg := xliff2Segment{id: xmlAttr(el, "id"), start: start}
	seg.meta = xliff2Meta(xmlAttr(el, "state"), xmlAttr(el, "subState"))
	for {
		tok, err := w.d.Token()
		if err != nil {
			return seg, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			seg.end = int(w.d.InputOffset())
			return seg, nil
		case xml.StartElement:
			switch t.Name.Local {
			case "source":
				plain, rich, err := w.inline()
				if err != nil {
					return seg, err
				}
				seg.text, seg.richText = strings.TrimSpace(plain), rich
			case "target":
				plain, rich, err := w.inline()
				if err != nil {
					return seg, err
				}
				seg.target, seg.targetRich, seg.hasTarget = strings.TrimSpace(plain), rich, true
			default:
				if err := w.d.Skip(); err != nil {
					return seg, err
				}
			}
		}
	}
}

// xliff2Translate is an element's translate attribute, else inherited.
func xliff2Translate(el xml.StartElement, inherited bool) bool {
	for _, a := range el.Attr {
		if a.Name.Local == "translate" && a.Name.Space == "" {
			return a.Value != "no"
		}
	}
	return inherited
}

func isSizeRestrictionNS(space string) bool {
	return space == "slr" || strings.Contains(space, "sizerestriction")
}

// xliff2Meta reads a segment's state: initial is an unconfirmed target;
// translated, reviewed and final are confirmed. nil when the segment has no
// state.
func xliff2Meta(state, subState string) *SegmentMeta {
	if state == "" {
		return nil
	}
	m := &SegmentMeta{Raw: map[string]string{"dialect": "xliff2", "state": state}}
	if subState != "" {
		m.Raw["subState"] = subState
	}
	switch state {
	case "initial":
		m.StatusKnown = true
	case "translated", "reviewed", "final":
		m.Confirmed, m.StatusKnown = true, true
	}
	return m
}

// parseXLIFF2 is XLIFF.Parse for an XLIFF 2.x document.
func parseXLIFF2(content []byte, keepNoTranslate bool) ([]Segment, error) {
	var segments []Segment
	err := walkXLIFF2(content, keepNoTranslate, func(u xliff2Unit) {
		for _, s := range u.segs {
			if seg, ok := xliffSegment(s.parsedSeg, len(segments)); ok {
				seg.NoTranslate = u.noTranslate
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
