package parser

import "context"

// Segment represents a single translatable unit extracted from a file.
type Segment struct {
	Key            string // e.g. JSON key path, XLIFF unit ID
	Text           string // source text (plain, for display/search/word count)
	RichText       string // source text with inline tags (XLIFF bpt/ept/ph); empty if no tags
	Target         string // pre-existing translation (e.g. MT already in XLIFF), empty if none
	TargetRichText string // target with inline tags (XLIFF bpt/ept/ph); empty if no tags
	Position       int    // order within the file
	Context        string // surrounding context if available
	// StringID is the string's own name in the file, shown to the translator:
	// a resource key, or a spreadsheet cell. Empty when the format has none.
	// Key is the export match key, which may carry a sentence or file suffix.
	StringID string
	// Notes are the developer comments written next to the string, in file
	// order.
	Notes []string
	// FileNotes are the notes about the whole file the string is in (an XLIFF
	// <file> header or <notes>), shown before Notes. They are kept apart so
	// a note on every string of a file does not mark each one as having a
	// note of its own.
	FileNotes []string
	// MaxLength is the most characters the file allows the translation; 0
	// when it sets no limit.
	MaxLength int
	// Meta is what a bilingual file says about the target: confirmation,
	// lock, origin and match score. nil when the file says nothing.
	Meta *SegmentMeta
	// NoTranslate: the file marks the unit translate="no". Only an XLIFF
	// parser with KeepNoTranslate returns such units.
	NoTranslate bool
	// Block is where the block sits, for a join across blocks; nil for a
	// format whose blocks never join. It is read from the file when a join
	// needs it and never stored.
	Block *BlockInfo
}

// Origins a bilingual file can give a target (SegmentMeta.Origin).
const (
	MetaOriginTM    = "tm"
	MetaOriginMT    = "mt"
	MetaOriginHuman = "human"
)

// SegmentMeta is a bilingual file's own record of one target, read from the
// CAT tool's attributes (SDLXLIFF sdl:seg, XLIFF 1.2 state, memoQ mq:*,
// Phrase m:*).
type SegmentMeta struct {
	Confirmed bool
	// StatusKnown: the file states the target's confirmation, confirmed or
	// not. False when it gives only an origin, a score or a lock, or a
	// status this reader does not know (an XLIFF x- state): an import then
	// keeps the segment's own status.
	StatusKnown bool
	Locked      bool
	// Approval is the openloc:approval marker OpenLoc's export writes on a
	// confirmed segment: "human", "assistant" or "auto"; "" when absent.
	Approval string
	// Origin is MetaOriginTM, MetaOriginMT, MetaOriginHuman, or "" when the
	// file does not say.
	Origin string
	// MatchPercent is the TM score, 0–101 (101 = context match); nil unless
	// Origin is MetaOriginTM.
	MatchPercent *int16
	// Edited: a person changed the target after Origin filled it; Origin
	// and MatchPercent then describe that earlier fill (SDLXLIFF
	// sdl:prev-origin under an interactive origin).
	Edited bool
	// Raw holds the attributes the values were read from, plus "dialect".
	Raw map[string]string
}

// Parser extracts translatable segments from a file and can reconstruct the file with translations.
type Parser interface {
	// Parse extracts segments from file content.
	Parse(content []byte) ([]Segment, error)

	// Reconstruct rebuilds the file with translated text.
	// translations maps segment key → translated text.
	Reconstruct(original []byte, translations map[string]string) ([]byte, error)
}

// ExportLangs are the languages of the job an export writes.
type ExportLangs struct {
	Source string
	Target string
}

// LangAwareReconstructor is a Parser whose export depends on the job's
// languages: an XLSX workbook with one column per language writes only the
// target's column, and a PowerPoint deck marks translated text with the
// target language. The export calls ReconstructForLang instead of
// Reconstruct.
type LangAwareReconstructor interface {
	ReconstructForLang(ctx context.Context, original []byte, translations map[string]string, langs ExportLangs) ([]byte, error)
}

// ExportError is a Reconstruct failure the user can fix, such as an
// import-only format or a workbook without a column for the job's language.
// Msg is written by the parser, never carries file content, and is shown to
// the user with a 400.
type ExportError struct {
	Msg string
}

func (e *ExportError) Error() string { return e.Msg }

// SegmentState is what an export writes back about a segment besides its
// text, for formats that record it (SDLXLIFF's sdl:seg).
type SegmentState struct {
	Confirmed bool
	Locked    bool
	// MayClear: OpenLoc read the file's own status when it imported the
	// segment, so its state may also remove a confirmation or a lock the file
	// has. Without it the export only adds them: a segment imported before
	// the status was read is Draft and unlocked whatever the file says.
	MayClear bool
	// Edited: a person changed the text after the TM or MT fill the file
	// records, so an SDLXLIFF export writes it as an edit of that match.
	Edited bool
	// Fill is the TM or MT fill OpenLoc itself made (MetaOriginTM or
	// MetaOriginMT; AI post-editing counts as MT), which an SDLXLIFF export
	// writes as the segment's match. "" when OpenLoc made none, or when the
	// file recorded the segment's fill: the file's own record stays.
	Fill string
	// FillPercent is a TM fill's match percent, 0–101 (101: context match).
	FillPercent *int16
	// Approval is who confirmed it (ApprovalType), written as the unit's
	// openloc:approval marker; "" for an unconfirmed segment.
	Approval string
}

// StateAwareReconstructor is a Parser that can also write each segment's
// confirmation and lock into the file. states is keyed like translations; a
// key without a state leaves the file's own record as it is.
type StateAwareReconstructor interface {
	ReconstructWithState(original []byte, translations map[string]string, states map[string]SegmentState) ([]byte, error)
}
