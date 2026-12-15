package file

import (
	"fmt"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

// FileMismatchError refuses an XLIFF that is not an export of the file it is
// imported into. Trans-unit ids are per-file counters (seg:1, line:3), so an
// export of another file of the same format matches by id alone; its source
// text tells it apart. Matched counts the file's units whose id is in the
// task, SourceDiffers those of them whose source text is not the task's.
type FileMismatchError struct {
	Matched       int
	SourceDiffers int
}

func (e *FileMismatchError) Error() string {
	if e.Matched == 0 {
		return "no trans-unit id of the upload is in the file"
	}
	return fmt.Sprintf("%d of %d matched trans-units have a different source text", e.SourceDiffers, e.Matched)
}

// Message is the reason shown to the importer; fileName is the task's file.
func (e *FileMismatchError) Message(fileName string) string {
	if e.Matched == 0 {
		return fmt.Sprintf("None of the segments in the file are in %s. Import the bilingual XLIFF downloaded from this task, and download it again after splitting or joining segments.", fileName)
	}
	return fmt.Sprintf("This file is not an export of %s: %d of %d segments have a different source text. Import the bilingual XLIFF downloaded from this task.", fileName, e.SourceDiffers, e.Matched)
}

// checkReimportMatchesFile refuses an upload none of whose units is in the
// task, or whose matched units mostly carry another source text. Half or
// fewer differing passes: another CAT tool may let its user edit a few
// sources. Whitespace is ignored: another tool may reflow it, and a stored
// line break is an empty <x ctype="lb"/> in the export, which reads back as
// nothing.
func checkReimportMatchesFile(rows []db.ListTranslationsByFileForReimportRow, incoming []parser.Segment) error {
	byKey := make(map[string]string, len(incoming))
	for _, s := range incoming {
		if s.Key != "" {
			byKey[s.Key] = s.Text
		}
	}
	matched, differs := 0, 0
	for _, row := range rows {
		source, ok := byKey[ptr.Deref(row.SegmentKey)]
		if !ok {
			continue
		}
		matched++
		if dropSpace(source) != dropSpace(row.SourceText) {
			differs++
		}
	}
	if matched == 0 || differs*2 > matched {
		return &FileMismatchError{Matched: matched, SourceDiffers: differs}
	}
	return nil
}

func dropSpace(s string) string { return strings.Join(strings.Fields(s), "") }
