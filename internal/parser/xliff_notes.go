package parser

import (
	"encoding/xml"
	"slices"
	"strings"
)

// notesScope tracks the <file> and <group> elements around the decoder's
// position and the notes each one gives every unit inside it: a <note>
// directly under a <group>, or under a <file>'s <header>. Depth comes from the
// tokens, not the element names, so a lenient decoder's unclosed elements
// cannot shift it.
//
// Each frame holds what a unit inside it inherits, capped (appendNotes) and
// built when the frame opens or takes a note, so every unit shares it rather
// than gathering the notes of every enclosing frame again.
type notesScope struct {
	depth  int
	frames []notesFrame
	// header is the depth of the open <header> of the innermost <file>, or 0.
	header int
}

type notesFrame struct {
	depth int
	file  bool // a <file>: its notes are about the whole file
	// fileNotes are the notes of the enclosing <file>'s header; groupNotes
	// those of every enclosing group, outermost first. Both are clipped
	// (slices.Clip), so appending to them copies.
	fileNotes, groupNotes []string
}

// start records a start element other than a trans-unit or a note taken by
// addNote. Nesting deeper than maxXMLDepth is refused, as in every XML read.
func (s *notesScope) start(name string) error {
	s.depth++
	if s.depth > maxXMLDepth {
		return ErrXMLTooDeep
	}
	switch name {
	case "file", "group":
		f := notesFrame{depth: s.depth, file: name == "file"}
		if n := len(s.frames); n > 0 && !f.file {
			f.fileNotes, f.groupNotes = s.frames[n-1].fileNotes, s.frames[n-1].groupNotes
		}
		s.frames = append(s.frames, f)
	case "header":
		if n := len(s.frames); n > 0 && s.frames[n-1].depth == s.depth-1 && s.header == 0 {
			s.header = s.depth
		}
	}
	return nil
}

// end records an end element.
func (s *notesScope) end() {
	if s.header == s.depth {
		s.header = 0
	}
	for n := len(s.frames); n > 0 && s.frames[n-1].depth >= s.depth; n-- {
		s.frames = s.frames[:n-1]
	}
	if s.depth > 0 {
		s.depth--
	}
}

// takesNote reports whether a <note> starting here belongs to the innermost
// frame: it is a direct child of that <group>, or of its <file>'s <header>.
func (s *notesScope) takesNote() bool {
	n := len(s.frames)
	if n == 0 {
		return false
	}
	return s.frames[n-1].depth == s.depth || (s.header != 0 && s.header == s.depth)
}

func (s *notesScope) addNote(text string) {
	if text == "" {
		return
	}
	f := &s.frames[len(s.frames)-1]
	if f.file {
		f.fileNotes = slices.Clip(appendNotes(f.fileNotes, text))
		return
	}
	f.groupNotes = slices.Clip(appendNotesUpTo(f.groupNotes, maxInheritedNotes, text))
}

// inherit returns the file notes of the enclosing <file>, and own preceded
// by the notes of every enclosing group, outermost first. The slices it
// returns may be shared: callers never append to them in place.
func (s *notesScope) inherit(own []string) (fileNotes, notes []string) {
	n := len(s.frames)
	if n == 0 {
		return nil, own
	}
	f := s.frames[n-1]
	if len(f.groupNotes) == 0 {
		return f.fileNotes, own
	}
	return f.fileNotes, appendNotes(f.groupNotes, own...)
}

// readNote reads a <note> element through its end tag and returns its
// trimmed text.
func readNote(decoder *xml.Decoder, start xml.StartElement) (string, error) {
	var n struct {
		Text string `xml:",chardata"`
	}
	if err := decoder.DecodeElement(&n, &start); err != nil {
		return "", err
	}
	return strings.TrimSpace(n.Text), nil
}
