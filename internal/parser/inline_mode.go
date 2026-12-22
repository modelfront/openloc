package parser

import (
	"encoding/json"
	"fmt"

	"openloc/internal/segmentation"
)

// The strings of a JSON i18n, PO/POT, TXT or XLSX file are HTML or plain
// text, as the "Strings contain HTML" setting says. HTML strings get chips on
// import and keep only the source's tags on export; a plain-text string is
// all text: no chips, and its translation is written as is.

// inlineHTMLFormats are the formats the setting applies to.
var inlineHTMLFormats = map[string]bool{
	"json_i18n": true,
	"po":        true,
	"pot":       true,
	"txt":       true,
	"xlsx":      true,
}

// InlineHTMLFormat reports whether the "Strings contain HTML" setting applies
// to format.
func InlineHTMLFormat(format string) bool {
	return inlineHTMLFormats[format]
}

// GetParserFor returns the parser for a file of format whose strings are HTML
// when inlineHTML is true, plain text otherwise. inlineHTML matters only for
// an InlineHTMLFormat; GetParser is GetParserFor with inlineHTML on.
func GetParserFor(format string, inlineHTML bool) (Parser, error) {
	if inlineHTML || !InlineHTMLFormat(format) {
		return GetParser(format)
	}
	switch format {
	case "json_i18n":
		return sentenceSegmenter{inner: JSONi18n{PlainText: true}}, nil
	case "po", "pot":
		return PO{PlainText: true}, nil
	case "txt":
		return sentenceSegmenter{inner: TXT{PlainText: true}}, nil
	default:
		return XLSX{PlainText: true}, nil
	}
}

// importString splits a string read from a file into its plain and rich text,
// as DetectInlineTags does; a plain-text string has no chips.
func importString(text string, plainText bool) (plain, rich string) {
	if plainText {
		return text, ""
	}
	return DetectInlineTags(text)
}

// exportString is what the export writes for translated, whose source string
// in the file is source.
func exportString(translated, source string, plainText bool) string {
	if plainText {
		return translated
	}
	return sourceInlineMarkup(translated, source)
}

// TextFormatTranslation is the stored form of a translation that an
// InlineHTMLFormat export writes: in an HTML file the rich text when there is
// one, so its chips turn back into the source's tags, else the text; in a
// plain-text file the text.
func TextFormatTranslation(text, rich string, inlineHTML bool) string {
	if inlineHTML && rich != "" {
		return rich
	}
	return text
}

// ParseOptions are the per-file choices a file is parsed and exported with,
// stored on the file row.
type ParseOptions struct {
	InlineHTML bool
	// Segmenter splits prose blocks into sentences; nil uses the conservative
	// built-in set (segmentation.ConservativeID).
	Segmenter *segmentation.Segmenter
	// XLSXLayout is the uploader's column layout of a workbook; nil reads an
	// Excel file by its row 1.
	XLSXLayout *XLSXLayout
	// HTML, XML and SVG are the file's filter options for an HTML, generic
	// XML or SVG file; nil is DefaultHTMLOptions / DefaultXMLOptions /
	// DefaultSVGOptions. A MadCap Flare file's are XML too; nil is
	// DefaultFlareOptions.
	HTML *HTMLOptions
	XML  *XMLOptions
	SVG  *SVGOptions
	// IDML are an InDesign file's filter options; nil is DefaultIDMLOptions.
	IDML *IDMLOptions
	// JSON are a JSON file's filter options; nil translates every key.
	JSON *JSONOptions
	// SplitListMarkers lets a list marker that opens a block ("1.", "a)")
	// end a sentence of its own, as files whose segmentation snapshot has an
	// engine below 2 are split (segmentation.Snapshot.Engine).
	SplitListMarkers bool
	// TagPatterns turn the code they match into chips, in a TagPatternFormat;
	// none reads the file as before.
	TagPatterns []TagPattern
	// Regex are a regex text file's rules; nil reads no text.
	Regex *RegexOptions
}

// GetParserWith is GetParserFor that also applies an Excel column layout and
// the file's segmentation rules.
func GetParserWith(format string, o ParseOptions) (Parser, error) {
	if len(o.TagPatterns) > 0 && TagPatternFormat(format) {
		return tagPatternParser(format, o)
	}
	if format == "xlsx" && o.XLSXLayout != nil {
		return XLSX{PlainText: !o.InlineHTML, Layout: o.XLSXLayout}, nil
	}
	switch {
	case format == "html" && o.HTML != nil:
		return withSegmenter(sentenceSegmenter{inner: HTML{Options: o.HTML}, richExport: true}, o), nil
	case format == "xml" && o.XML != nil:
		return withSegmenter(XML{Options: o.XML}, o), nil
	case format == "svg" && o.SVG != nil:
		return withSegmenter(SVG{Options: o.SVG}, o), nil
	case format == "flare" && o.XML != nil:
		return withSegmenter(Flare{Options: o.XML}, o), nil
	case format == "idml" && o.IDML != nil:
		return withSegmenter(IDML{Options: o.IDML}, o), nil
	case format == "regex":
		return withSegmenter(sentenceSegmenter{inner: RegexText{Options: o.Regex}, richExport: true}, o), nil
	case format == "json_i18n" && o.JSON != nil:
		// As GetParserFor builds it, with the key filter.
		inner := JSONi18n{PlainText: !o.InlineHTML, Options: o.JSON}
		return withSegmenter(sentenceSegmenter{inner: inner, richExport: o.InlineHTML}, o), nil
	}
	p, err := GetParserFor(format, o.InlineHTML)
	if err != nil {
		return nil, err
	}
	return withSegmenter(p, o), nil
}

// withSegmenter returns p splitting sentences as o says, for the parsers that
// split; a nil Segmenter keeps the conservative default.
func withSegmenter(p Parser, o ParseOptions) Parser {
	if v, ok := p.(sentenceSegmenter); ok {
		v.splitMarkers = o.SplitListMarkers
		if o.Segmenter != nil {
			v.seg = o.Segmenter
		}
		return v
	}
	seg := o.Segmenter
	if seg == nil {
		return p
	}
	switch v := p.(type) {
	case XML:
		v.Segmenter = seg
		return v
	case PPTX:
		v.Segmenter = seg
		return v
	case IDML:
		v.Segmenter = seg
		return v
	case SVG:
		v.Segmenter = seg
		return v
	case Flare:
		v.Segmenter = seg
		return v
	}
	return p
}

// FileXLSXLayout decodes the layout stored on a file row; nil when none.
func FileXLSXLayout(raw []byte) (*XLSXLayout, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	return ParseXLSXLayout(raw)
}

// StoredFile holds the columns of a file row that say how it is parsed.
type StoredFile struct {
	InlineHTML bool
	// XLSXLayout is the stored Excel layout (FileXLSXLayout).
	XLSXLayout []byte
	// XMLLimit is the uploader's answer for a generic XML file (FileXMLLimit).
	XMLLimit []byte
	// Segmentation is the segmentation snapshot the file was imported with;
	// nil or JSON null is the conservative built-in set.
	Segmentation []byte
	// FilterProfile is the file's filter profile snapshot; nil is the defaults.
	FilterProfile []byte
}

// FileOptions are the ParseOptions a stored file is parsed with again: its
// strings mode, its Excel layout, its segmentation snapshot, the HTML, XML,
// SVG, InDesign or JSON options of its filter profile snapshot, and the uploader's character
// limit for a generic XML file, which replaces the snapshot's. Every re-parse
// of a stored file goes through here, so every read gives the import's segments.
func FileOptions(f StoredFile) (ParseOptions, error) {
	layout, err := FileXLSXLayout(f.XLSXLayout)
	if err != nil {
		return ParseOptions{}, fmt.Errorf("read stored xlsx layout: %w", err)
	}
	snap, ok, err := segmentation.ReadSnapshot(f.Segmentation)
	if err != nil {
		return ParseOptions{}, err
	}
	o := ParseOptions{InlineHTML: f.InlineHTML, XLSXLayout: layout, SplitListMarkers: true}
	if ok {
		if o, err = SnapshotOptions(f.InlineHTML, layout, snap); err != nil {
			return ParseOptions{}, err
		}
	}
	if len(f.FilterProfile) > 0 && string(f.FilterProfile) != "null" {
		// The parse-relevant part of filterprofile.Snapshot.
		var filter struct {
			Options struct {
				HTML        *HTMLOptions  `json:"html"`
				XML         *XMLOptions   `json:"xml"`
				SVG         *SVGOptions   `json:"svg"`
				IDML        *IDMLOptions  `json:"idml"`
				JSON        *JSONOptions  `json:"json"`
				TagPatterns []TagPattern  `json:"tag_patterns"`
				Regex       *RegexOptions `json:"regex"`
			} `json:"options"`
		}
		if err := json.Unmarshal(f.FilterProfile, &filter); err != nil {
			return ParseOptions{}, fmt.Errorf("read stored filter profile: %w", err)
		}
		o.HTML, o.XML, o.SVG, o.IDML, o.JSON, o.TagPatterns, o.Regex = filter.Options.HTML, filter.Options.XML, filter.Options.SVG, filter.Options.IDML, filter.Options.JSON, filter.Options.TagPatterns, filter.Options.Regex
	}
	limit, err := FileXMLLimit(f.XMLLimit)
	if err != nil {
		return ParseOptions{}, fmt.Errorf("read stored xml limit: %w", err)
	}
	if limit != nil {
		o.XML = o.XML.WithLimit(*limit)
	}
	return o, nil
}

// SnapshotOptions are the ParseOptions of a file split with snap: its rules,
// and what its engine version decides.
func SnapshotOptions(inlineHTML bool, layout *XLSXLayout, snap segmentation.Snapshot) (ParseOptions, error) {
	seg, err := segmentation.Cached(snap.RuleSet)
	if err != nil {
		return ParseOptions{}, err
	}
	return ParseOptions{InlineHTML: inlineHTML, XLSXLayout: layout, Segmenter: seg, SplitListMarkers: snap.Engine < 2}, nil
}
