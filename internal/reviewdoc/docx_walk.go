package reviewdoc

import (
	"encoding/xml"
	"strings"

	"openloc/internal/segnum"
)

// rowReader walks word/document.xml and collects the rows of the first
// top-level table. Text is the accepted view: inside w:del or w:moveFrom
// nothing is kept, w:ins and w:moveTo are ordinary content. Paragraphs of one
// cell are joined with a space.
type rowReader struct {
	doc      *Document
	tblLvl   int  // nesting of w:tbl
	inReview bool // inside the first top-level table
	seenTbl  bool
	row      *DocRow
	header   bool
	cell     int // index of the current cell in its row
	cells    [4]strings.Builder
	sep      bool // a paragraph with text ended: the next text starts with a space
	runLvl   int  // nesting of w:r: w:tab outside a run is a tab stop, not text
	skip     int  // nesting of w:del / w:moveFrom
	inText   bool // inside a w:t the accepted view keeps
	inSdtPr  bool
	rowIDs   []string        // comment ids anchored in the current row
	head     strings.Builder // text of the current paragraph above the table
	inHead   bool            // inside a w:t above the table
	anchors  map[string]int  // comment id → index of its row in doc.Rows
}

func attr(e xml.StartElement, local string) string {
	for _, a := range e.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// inCell reports whether the walk is inside a cell of a review-table row.
func (r *rowReader) inCell() bool {
	return r.inReview && r.row != nil && r.cell >= 0
}

func (r *rowReader) start(e xml.StartElement) {
	switch e.Name.Local {
	case "tbl":
		r.tblLvl++
		if r.tblLvl == 1 && !r.seenTbl {
			r.inReview, r.seenTbl = true, true
		}
	case "tr":
		if r.inReview && r.tblLvl == 1 {
			r.row, r.header, r.cell, r.rowIDs = &DocRow{}, false, -1, r.rowIDs[:0]
			for i := range r.cells {
				r.cells[i].Reset()
			}
		}
	case "tblHeader":
		// Only the review table's own rows: a table a reviewer put in a
		// cell may have header rows of its own.
		if r.row != nil && r.tblLvl == 1 {
			r.header = true
		}
	case "tc":
		if r.row != nil && r.tblLvl == 1 {
			r.cell++
			r.sep = false
		}
	case "r":
		r.runLvl++
	case "del", "moveFrom":
		r.skip++
	case "p":
		if r.tblLvl == 0 && !r.seenTbl {
			r.head.Reset()
		}
	case "t":
		r.inText = r.inCell() && r.skip == 0
		r.inHead = r.tblLvl == 0 && !r.seenTbl && r.skip == 0
	case "tab":
		if r.runLvl > 0 {
			r.text("\t")
		}
	case "br", "cr":
		if r.runLvl > 0 {
			r.text("\n")
		}
	case "noBreakHyphen":
		if r.runLvl > 0 {
			r.text("\u2011")
		}
	case "softHyphen":
		if r.runLvl > 0 {
			r.text("\u00ad")
		}
	case "sdtPr":
		r.inSdtPr = true
	case "tag":
		if r.inSdtPr && r.inCell() && r.cell == 0 {
			if v := attr(e, "val"); strings.HasPrefix(v, keyTagPrefix) {
				r.row.Key = strings.TrimPrefix(v, keyTagPrefix)
			}
		}
	case "commentRangeStart", "commentReference":
		// Kept with the row until finishRow knows the row is kept: a later
		// w:tblHeader can still make it a header row.
		if r.inReview && r.row != nil {
			r.rowIDs = append(r.rowIDs, attr(e, "id"))
		}
	}
}

func (r *rowReader) end(local string) {
	switch local {
	case "tbl":
		if r.tblLvl == 1 {
			r.inReview = false
		}
		r.tblLvl--
	case "tr":
		if r.row != nil && r.tblLvl == 1 {
			r.finishRow()
		}
	case "p":
		if r.inCell() && r.cells[r.cellIndex()].Len() > 0 {
			r.sep = true
		}
		if r.tblLvl == 0 && !r.seenTbl && r.doc.HeaderTargetLanguage == "" {
			r.doc.HeaderTargetLanguage = headerLanguage(r.head.String())
		}
	case "r":
		r.runLvl--
	case "del", "moveFrom":
		r.skip--
	case "t":
		r.inText, r.inHead = false, false
	case "sdtPr":
		r.inSdtPr = false
	}
}

// cellIndex is the buffer of the current cell. The cells past the fourth
// (Match, Status) share the last buffer, and text writes nothing for them.
func (r *rowReader) cellIndex() int {
	if r.cell >= len(r.cells) {
		return len(r.cells) - 1
	}
	return r.cell
}

func (r *rowReader) text(s string) {
	if !r.inCell() || r.skip > 0 || r.cell >= len(r.cells) {
		return
	}
	b := &r.cells[r.cellIndex()]
	if r.sep {
		b.WriteByte(' ')
		r.sep = false
	}
	b.WriteString(s)
}

func (r *rowReader) finishRow() {
	row := r.row
	r.row = nil
	if r.header {
		return
	}
	if n := strings.TrimSpace(r.cells[0].String()); segnum.IsLabel(n) {
		row.Number = n
	}
	row.Source = r.cells[1].String()
	row.Target = r.cells[2].String()
	row.Comment = r.cells[3].String()
	for _, id := range r.rowIDs {
		r.anchors[id] = len(r.doc.Rows)
	}
	r.doc.Rows = append(r.doc.Rows, *row)
}
