package parser

import (
	"errors"
	"fmt"
)

// XLSXExportProblem says, before any work is done, why a workbook read
// without a column layout could not be written back for these target
// languages: row 1 has a single language code, or a language has no column
// of its own. "" means it can. A workbook without language codes in row 1 is
// always fine: its cells are translated in place.
func XLSXExportProblem(content []byte, targetLangs []string) (string, error) {
	f, err := openXLSX(content)
	if err != nil {
		return "", fmt.Errorf("xlsx check: open failed: %w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return "", nil
	}
	header, err := xlsxFirstRow(f, sheets[0])
	if err != nil {
		return "", fmt.Errorf("xlsx check: %w", err)
	}
	_, targetCols, detectErr := detectLanguageColumns(header)
	if detectErr != nil {
		if oneLanguageAmongHeadings(header) {
			return "Row 1 of the workbook has one language code, so its translation could not be written back. Remove the code from row 1, or head each language column with its code.", nil
		}
		return "", nil
	}
	for _, lang := range targetLangs {
		if _, err := xlsxTargetColumn(targetCols, lang); err != nil {
			var exp *ExportError
			if errors.As(err, &exp) {
				return exp.Msg, nil
			}
			return "", err
		}
	}
	return "", nil
}
