package parser

import (
	"errors"
	"strings"

	"openloc/internal/segmentation"
)

// importMessages maps the parse errors a user can fix to the message the
// upload shows. Messages are written here, never carry file content, and go
// back to the user with a 400. Order matters only where one sentinel wraps
// another, which none do.
var importMessages = []struct {
	err error
	msg string
}{
	{ErrPPTXLegacy, msgPPTXLegacy},
	{ErrPPTXEncrypted, "This presentation is password-protected. Remove the password in PowerPoint, save the file, and upload it again."},
	{ErrPPTXTooLarge, "This presentation is too large to translate: its slides and notes are more than 64 MB when unzipped, or hold too many shapes. Split it into smaller files and upload them separately."},
	{ErrPPTXMalformed, "This file is not a valid PowerPoint presentation (.pptx). Open it in PowerPoint, save it again, and upload it."},
	{ErrPPTXEmpty, "This presentation has no text to translate."},
	{ErrIDMLTooLarge, "This InDesign file is too large to translate: its stories and spreads are more than 64 MB when unzipped, or hold too many elements. Split the document into smaller files and upload them separately."},
	{ErrIDMLMalformed, "This file is not a valid InDesign Markup file (.idml). Open the document in InDesign, choose File → Save As, select InDesign CS4 or later (IDML) as the format, and upload the .idml file."},
	{ErrIDMLEmpty, "This InDesign file has no text to translate."},
	{ErrSVGMalformed, "This file is not a valid SVG file. Open the artwork in Illustrator, choose File → Save As, select SVG (svg) as the format, and upload the .svg file."},
	{ErrSVGAllSkipped, "The file configuration leaves out every text of this SVG file. Upload it with another file configuration, or change the elements to skip and the do-not-translate markers of this one."},
	{ErrSVGEmpty, "This SVG file has no text to translate. If the artwork shows text, it was converted to outlines: in Illustrator, save it as SVG again with the font type set to SVG, and upload the new file."},
	{errXMLEntities, "This file declares entities that expand to more than 1 MB of text. Remove them from the file's DOCTYPE and upload it again."},
	{ErrXLSXEncrypted, "This workbook is password-protected. Remove the password in Excel, save the file, and upload it again."},
	{ErrXLSXTooLarge, "This workbook is too large: it is more than 256 MB when unzipped."},
	{ErrXLSXMalformed, msgXLSXMalformed},
	{ErrXLSXOutOfGrid, msgXLSXMalformed},
	{ErrXLSXEmpty, "This workbook has no text to translate."},
	{ErrXLSXLegacy, msgXLSXLegacy},
	{errTooManyElements, "This file has too many elements or attributes to translate (more than 2,000,000 elements or 4,000,000 attributes). Split it into smaller files and upload them separately."},
	{ErrXMLTooDeep, "This file's elements are nested too deeply (more than 1,000 levels). Check that the file is valid, fix it, and upload it again."},
	{ErrRegexNoRules, "The file configuration of this file has no patterns. Add a rule with a source group to it, and upload the file again."},
	{ErrRegexEmpty, "The patterns of this file's configuration find no text to translate in it. Check that the file matches them, or change the rules under File configurations."},
	{ErrRegexNotUTF8, "This file is not UTF-8 text. Save it as UTF-8 and upload it again."},
	{ErrRegexTooCostly, "The rules of this file's configuration take too long to run on a file this size. Split the file, or use fewer or simpler rules under File configurations."},
	{segmentation.ErrTooCostly, "The rules of this project's segmentation profile take too long to run on this file. An owner, admin or project manager can pick another profile in the project's settings, or make the profile's patterns more specific under File configurations → Segmentation profiles."},
}

const (
	msgPPTXLegacy    = "PowerPoint 97–2003 files (.ppt) are not supported. Open the file in PowerPoint, save it as .pptx, and upload it again."
	msgXLSXMalformed = "This file is not a valid Excel workbook (.xlsx). Open it in Excel, save it again, and upload it."
	msgXLSXLegacy    = "Excel 97–2003 files (.xls) are not supported. Open the file in Excel, save it as .xlsx, and upload it again."
	msgInDesign      = "InDesign documents (.indd, .indt) cannot be read outside InDesign. Open the document in InDesign, choose File → Save As, select InDesign CS4 or later (IDML) as the format, and upload the .idml file."
	msgIllustrator   = "Illustrator and EPS files (.ai, .eps) are not supported. Open the artwork in Illustrator, choose File → Save As, select SVG (svg) as the format, and upload the .svg file."
	msgSVGZ          = "Compressed SVG files (.svgz) are not supported. Save the artwork as SVG (svg), not SVG Compressed, and upload the .svg file."
)

// ImportMessage returns the message to show when Parse failed for a reason
// the user can fix. ok is false for every other error, which the upload
// answers with a generic message.
func ImportMessage(err error) (msg string, ok bool) {
	// Errors that carry their own message: a workbook, or the part of it a
	// layout chose, with no text, and a layout that does not fit the file.
	var noText *XLSXNoTextError
	if errors.As(err, &noText) {
		return noText.Msg, true
	}
	var regexErr *RegexImportError
	if errors.As(err, &regexErr) {
		return regexErr.Msg, true
	}
	var layout *XLSXLayoutError
	if errors.As(err, &layout) {
		return layout.Msg, true
	}
	for _, m := range importMessages {
		if errors.Is(err, m.err) {
			return m.msg, true
		}
	}
	return "", false
}

// UnsupportedFormatMessage returns the message for a file whose extension no
// parser handles but that a user can convert, such as a .ppt or .xls. ok is
// false when there is no specific advice.
func UnsupportedFormatMessage(filename string) (msg string, ok bool) {
	switch lower := strings.ToLower(filename); {
	case strings.HasSuffix(lower, ".ppt"):
		return msgPPTXLegacy, true
	case strings.HasSuffix(lower, ".xls"):
		return msgXLSXLegacy, true
	case strings.HasSuffix(lower, ".indd"), strings.HasSuffix(lower, ".indt"), strings.HasSuffix(lower, ".inx"):
		return msgInDesign, true
	case strings.HasSuffix(lower, ".ai"), strings.HasSuffix(lower, ".ait"), strings.HasSuffix(lower, ".eps"):
		return msgIllustrator, true
	case strings.HasSuffix(lower, ".svgz"):
		return msgSVGZ, true
	}
	return "", false
}
