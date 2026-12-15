package file

import (
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

// restoreSDLTargets gives each SDLXLIFF target the tags OpenLoc stored for
// its segment (parser.RestoreSDLTags). A generated SDLXLIFF names its tags by
// tag-def id, so without this every tagged segment would read as changed and
// would be saved with Trados' tags. lineBreaks are the file's line-break
// tag-defs (parser.SDLLineBreakTagIDs). Other files, and segments whose source
// tags do not line up, are left as read. The result is a copy.
func restoreSDLTargets(rows []db.ListTranslationsByFileForReimportRow, incoming []parser.Segment, lineBreaks map[string]bool) []parser.Segment {
	storedSource := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.SourceRichText != nil {
			storedSource[ptr.Deref(r.SegmentKey)] = *r.SourceRichText
		}
	}
	out := make([]parser.Segment, len(incoming))
	copy(out, incoming)
	for i, s := range out {
		if s.Meta == nil || s.Meta.Raw["dialect"] != "sdlxliff" || s.RichText == "" || s.TargetRichText == "" {
			continue
		}
		stored, ok := storedSource[s.Key]
		if !ok {
			continue
		}
		if rich, plain, ok := parser.RestoreSDLTags(stored, s.RichText, s.TargetRichText, s.Target, lineBreaks); ok {
			out[i].TargetRichText, out[i].Target = rich, plain
		}
	}
	return out
}
