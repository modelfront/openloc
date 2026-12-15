package parser

import "slices"

// LayoutFor is the layout that rules naming sheets and columns give this
// workbook: every visible sheet named in sheets (all visible sheets when
// sheets is empty), each with the sheet layout fields of each. nil when the
// workbook is bilingual, so row 1 reads it, or when no named sheet is a
// visible one.
func (in XLSXInspection) LayoutFor(sheets []string, each XLSXSheetLayout) *XLSXLayout {
	if in.Bilingual {
		return nil
	}
	var l XLSXLayout
	for _, s := range in.Sheets {
		if len(sheets) > 0 && !slices.Contains(sheets, s.Name) {
			continue
		}
		sheet := each
		sheet.Name = s.Name
		sheet.Columns = slices.Clone(each.Columns)
		sheet.TargetColumns = slices.Clone(each.TargetColumns)
		l.Sheets = append(l.Sheets, sheet)
	}
	if len(l.Sheets) == 0 {
		return nil
	}
	l.Normalize()
	return &l
}
