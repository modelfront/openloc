package parser

import (
	"unicode/utf8"

	"openloc/internal/textutil"
)

// Caps on what a file says about one string. A file sets them freely, and an
// XLIFF unit's notes are copied onto each segment of the unit, so they are
// bounded per segment before they are stored.
const (
	MaxStringIDRunes = 500
	MaxContextRunes  = 1000
	// MaxNotesRunes is the most note text one segment keeps, for its file
	// notes and for its own notes each: the notes that fit whole, then the
	// next one cut short.
	MaxNotesRunes = 4000
	// MaxNotes is the most notes one segment keeps, for its file notes and
	// for its own notes each.
	MaxNotes = 20
	// maxInheritedNotes is the most notes a string takes from what encloses
	// it (XLIFF groups, a PowerPoint slide), so its own notes always fit.
	maxInheritedNotes = MaxNotes / 2
)

// maxNotesBytes is what MaxNotesRunes can take in UTF-8. appendNotes counts
// bytes, which costs nothing per note; ClipFileContext then cuts to runes.
const maxNotesBytes = MaxNotesRunes * utf8.UTFMax

// appendNotes appends add to notes until notes holds MaxNotes notes or
// maxNotesBytes bytes. Parsers add notes through it while they read, so a
// note that reaches many strings (a header note, a slide comment) costs at
// most the cap per string however many notes the file has. It appends like
// append: pass a clipped slice (slices.Clip) when notes is shared.
func appendNotes(notes []string, add ...string) []string {
	return appendNotesUpTo(notes, MaxNotes, add...)
}

// appendNotesUpTo is appendNotes with a smaller count than MaxNotes, for
// the notes a string inherits.
func appendNotesUpTo(notes []string, max int, add ...string) []string {
	size := 0
	for _, n := range notes {
		size += len(n)
	}
	for _, n := range add {
		if len(notes) >= max || size >= maxNotesBytes {
			break
		}
		notes = append(notes, n)
		size += len(n)
	}
	return notes
}

// ClipFileContext cuts s's string id, context and notes to the caps above.
func ClipFileContext(s *Segment) {
	s.StringID = textutil.ClipRunes(s.StringID, MaxStringIDRunes)
	s.Context = textutil.ClipRunes(s.Context, MaxContextRunes)
	// A cap each: a long note about the whole file never pushes out the
	// string's own notes, which set the editor's note chip.
	left, count := MaxNotesRunes, MaxNotes
	s.FileNotes = clipNotes(s.FileNotes, &left, &count)
	left, count = MaxNotesRunes, MaxNotes
	s.Notes = clipNotes(s.Notes, &left, &count)
}

// clipNotes keeps the notes that fit in *left runes and *count notes, then
// the next one cut short to the runes left, and takes what it keeps from
// both. Notes that all fit come back as they are.
func clipNotes(notes []string, left, count *int) []string {
	for i, note := range notes {
		n := utf8.RuneCountInString(note)
		if n <= *left && *count > 0 {
			*left -= n
			*count--
			continue
		}
		kept := append([]string(nil), notes[:i]...)
		if *left > 0 && *count > 0 {
			kept = append(kept, textutil.ClipRunes(note, *left))
		}
		*left, *count = 0, 0
		if len(kept) == 0 {
			return nil
		}
		return kept
	}
	return notes
}
