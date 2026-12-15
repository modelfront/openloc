package preview

import (
	"context"
	"fmt"
	"regexp"
	"slices"
)

// Side is the text a preview shows in every segment's place.
type Side string

const (
	// SideTarget shows the current translation (any status, drafts too), or
	// the source where there is none, as the export writes the file.
	SideTarget Side = "target"
	// SideSource shows the source text.
	SideSource Side = "source"
)

// ParseSide reads the side query parameter; empty is the target.
func ParseSide(s string) (Side, error) {
	switch Side(s) {
	case "", SideTarget:
		return SideTarget, nil
	case SideSource:
		return SideSource, nil
	}
	return "", fmt.Errorf("side must be %q or %q", SideTarget, SideSource)
}

// Kind says how the client shows a Document.
type Kind string

const (
	// KindHTML is a marked HTML document (XLSX: cells carry data-seg).
	KindHTML Kind = "html"
	// KindDOCX is a marked Word file the client renders itself.
	KindDOCX Kind = "docx"
	// KindUnavailable is a format without a visual layout of its own.
	KindUnavailable Kind = "unavailable"
)

// Document is a rendered preview.
type Document struct {
	Kind Kind `json:"kind"`
	// Reason says why a document is unavailable, when the format is not the
	// reason; shown to the user as is.
	Reason string `json:"reason,omitempty"`
	HTML   string `json:"html,omitempty"`
	// DOCX is the marked Word file; JSON carries it as base64.
	DOCX []byte `json:"docx,omitempty"`
	// Sheets lists a workbook's visible sheets; Sheet is the one rendered.
	Sheets []string `json:"sheets,omitempty"`
	Sheet  string   `json:"sheet,omitempty"`
	// Truncated says the rendered sheet holds more rows or columns than shown.
	Truncated bool `json:"truncated,omitempty"`
}

// MaxDocumentBytes is the largest file a whole-document preview other than a
// deck renders: the rendered document, and for a Word file its base64 copy,
// are held in memory and loaded into the browser whole.
const MaxDocumentBytes = 20 << 20

// MaxDeckBytes is the largest deck a preview renders, the size of the
// largest upload. A deck's size is mostly pictures: the rebuild copies them
// as they are and the page embeds them only up to the picture budget, so a
// large deck costs server memory (about four times its size while it
// renders), not page size.
const MaxDeckBytes = 50 << 20

// MaxBytes is the largest file of format a whole-document preview renders.
func MaxBytes(format string) int {
	if format == "pptx" || format == "idml" {
		return MaxDeckBytes
	}
	return MaxDocumentBytes
}

// TooLargeReason is the reason a file over MaxBytes shows no preview.
const TooLargeReason = "This file is too large to preview."

// Formats are the file formats the preview renders. web/src/api/editor.ts
// PREVIEW_FORMATS mirrors it (TestFormats_MatchTheClientList).
var Formats = []string{"html", "markdown", "mdx", "txt", "docx", "xlsx", "pptx", "idml", "svg"}

// Supports reports a file format the preview renders.
func Supports(format string) bool {
	return slices.Contains(Formats, format)
}

// UsesMarks reports a format whose segments are found by marks in the
// rendered text; a workbook's cells carry their segment ids instead.
func UsesMarks(format string) bool {
	return Supports(format) && format != "xlsx"
}

// Render turns a marked file of a supported text format into a Document.
// XLSX goes through RenderXLSX.
func Render(ctx context.Context, format string, marked []byte) (Document, error) {
	switch format {
	case "html":
		out, err := SanitizeHTML(marked)
		if err != nil {
			return Document{}, err
		}
		return Document{Kind: KindHTML, HTML: out}, nil
	case "markdown":
		out, err := RenderMarkdown(marked)
		if err != nil {
			return Document{}, err
		}
		return Document{Kind: KindHTML, HTML: out}, nil
	case "mdx":
		out, err := RenderMDX(marked)
		if err != nil {
			return Document{}, err
		}
		return Document{Kind: KindHTML, HTML: out}, nil
	case "txt":
		return Document{Kind: KindHTML, HTML: RenderText(marked)}, nil
	case "docx":
		return Document{Kind: KindDOCX, DOCX: marked}, nil
	case "pptx":
		return RenderPPTX(ctx, marked)
	case "idml":
		return RenderIDML(ctx, marked)
	case "svg":
		return RenderSVG(marked)
	}
	return Document{}, fmt.Errorf("preview: no renderer for format %q", format)
}

// markdownPrefix is a Markdown block's leading syntax: heading hashes, list
// bullets and numbers, blockquote markers.
var markdownPrefix = regexp.MustCompile(`^[ \t]*(?:#{1,6}(?:[ \t]+|$)|[-*+](?:[ \t]+|$)|\d+[.)](?:[ \t]+|$)|>[ \t]?)+`)

// MarkdownPrefixLen is the byte length of text's leading block syntax, where
// the open mark goes so a heading stays a heading. Text that is all block
// syntax (a list number the sentence splitter cut off as its own segment)
// has a prefix as long as itself.
func MarkdownPrefixLen(text string) int {
	return len(markdownPrefix.FindString(text))
}
