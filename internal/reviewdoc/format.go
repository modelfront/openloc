package reviewdoc

import (
	"context"
	"path"
	"strings"
)

// Format is a review file's kind, named as the export's format parameter
// names it.
type Format string

const (
	FormatDOCX Format = "review_docx" // a Word table
	FormatXLSX Format = "review_xlsx" // an Excel workbook
)

// ParseFormat reads an export's format parameter.
func ParseFormat(s string) (Format, bool) {
	switch f := Format(s); f {
	case FormatDOCX, FormatXLSX:
		return f, true
	}
	return "", false
}

// FormatFromName is the format of an uploaded review file, by its extension.
func FormatFromName(name string) (Format, bool) {
	switch strings.ToLower(path.Ext(strings.TrimSpace(name))) {
	case ".docx":
		return FormatDOCX, true
	case ".xlsx":
		return FormatXLSX, true
	}
	return "", false
}

// Ext is the file extension, without the dot.
func (f Format) Ext() string {
	if f == FormatXLSX {
		return "xlsx"
	}
	return "docx"
}

// ContentType is the file's MIME type.
func (f Format) ContentType() string {
	if f == FormatXLSX {
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
}

// App names the program the file is made for, for messages to a person.
func (f Format) App() string {
	if f == FormatXLSX {
		return "Excel"
	}
	return "Word"
}

// Write builds the review file of t.
func (f Format) Write(t Table) ([]byte, error) {
	if f == FormatXLSX {
		return WriteXLSX(t)
	}
	return WriteDOCX(t)
}

// Read reads a review file back.
func (f Format) Read(ctx context.Context, content []byte) (*Document, error) {
	if f == FormatXLSX {
		return ReadXLSX(ctx, content)
	}
	return ReadDOCX(ctx, content)
}
