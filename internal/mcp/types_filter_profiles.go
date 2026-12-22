package mcp

import (
	"context"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
)

// filterProfileTools is the Backend slice for filter profiles: every member
// reads; managers write.
type filterProfileTools interface {
	ListFilterProfiles(ctx context.Context, in ListFilterProfilesIn) (FilterProfileList, error)
	GetFilterProfile(ctx context.Context, in GetFilterProfileIn) (FilterProfileDetail, error)
	CreateFilterProfile(ctx context.Context, in CreateFilterProfileIn) (FilterProfileDetail, error)
	PreviewUpdateFilterProfile(ctx context.Context, in UpdateFilterProfileIn) (Preview, error)
	UpdateFilterProfile(ctx context.Context, in UpdateFilterProfileIn) (FilterProfileDetail, error)
	PreviewDeleteFilterProfile(ctx context.Context, in DeleteFilterProfileIn) (Preview, error)
	DeleteFilterProfile(ctx context.Context, in DeleteFilterProfileIn) (DeletedConfig, error)
	SetFilterProfileDefault(ctx context.Context, in SetFilterProfileDefaultIn) (FilterProfileDefaults, error)
}

type ListFilterProfilesIn struct {
	Format string `json:"format,omitempty" jsonschema:"keep one format's profiles: html, xlsx, json_i18n, po, txt, markdown, mdx, xml, svg, flare (MadCap Flare) or idml (InDesign)"`
}

type FilterProfileDetail struct {
	ProfileID        int64                 `json:"profile_id"`
	Name             string                `json:"name"`
	Format           string                `json:"format"`
	Builtin          bool                  `json:"builtin"`
	OrgDefault       bool                  `json:"org_default"`
	BuiltinKey       string                `json:"builtin_key,omitempty"`
	Description      string                `json:"description,omitempty"`
	BasedOnProfileID *int64                `json:"based_on_profile_id,omitempty"`
	Options          filterprofile.Options `json:"options"`
	Extensions       []string              `json:"extensions"`
}

type FilterProfileList struct {
	Profiles []FilterProfileDetail `json:"profiles"`
}

type GetFilterProfileIn struct {
	ProfileID int64 `json:"profile_id" jsonschema:"the profile, from openloc_list_filter_profiles"`
}

// FilterOptionsIn are a profile's options as a tool takes them; only the
// fields of the profile's format count.
type FilterOptionsIn struct {
	InlineHTML *bool `json:"inline_html,omitempty" jsonschema:"json_i18n, po, txt and xlsx: tags in strings, such as <b>, become protected tags (default true). Tags only: attribute text is not translated and the options of an HTML file configuration do not apply. false reads strings as plain text"`
	// XLSX: the rules for a workbook without language codes in row 1.
	XLSX        *XLSXRulesIn         `json:"xlsx,omitempty" jsonschema:"xlsx: sheets (names; empty = every visible sheet), header_row (row 1 is not translated), columns (letters; empty = every text cell) and target_columns ([{language, column}]: each target language written into its own column, such as fr in C, next to exactly one source column in columns, which keeps its text; empty = each translation replaces its source cell; export refuses a language with no column) and context_column (a letter: its cell is the context of its row's segments, never translated; not one of columns or target_columns) and limit_column (a letter: its cell is the most characters the translation of its row may have, a whole number above 0, any other value means no limit; never translated; not one of columns, target_columns or context_column). Empty rules ask the uploader"`
	HTML        *parser.HTMLOptions  `json:"html,omitempty" jsonschema:"html: attributes (element name to the attributes translated; only text attributes: alt, title, placeholder, abbr, label, summary, text aria-*, and value on input), meta_description and skip_pre (leave <pre> untranslated). Left out on create: the defaults"`
	XML         *parser.XMLOptions   `json:"xml,omitempty" jsonschema:"xml and flare (a MadCap Flare file is read with XML options; names are local names, so variable is MadCap:variable): inline_elements, no_translate ([{name, value}] attribute markers, each with a value), ref_elements, ref_attributes (cross-references kept as one tag), skip_elements (left out, kept as is), attributes (element name, or * for every element, to the attributes whose text is translated, each value a segment of its own; names without a prefix, case kept; never xmlns, id, lang, space, base, href, src, class or style, nor an event handler such as onclick, in any case; empty = none) and limit ({kind, name}: where the file stores the most characters a translation may have, kind attribute or tag and its name; left out or empty: no limit; an upload's own xml_limit answer wins over it). Left out on create: the defaults"`
	SVG         *parser.SVGOptions   `json:"svg,omitempty" jsonschema:"svg: skip_elements (left out, kept as is; style, script, metadata and foreignObject always are), no_translate ([{name, value}] attribute markers, each with a value) and title_and_desc (translate the drawing's title and description). Left out on create: the defaults"`
	IDML        *parser.IDMLOptions  `json:"idml,omitempty" jsonschema:"idml (InDesign): parent_pages (translate the text placed only on parent pages, default true; false leaves it in the source language). Left out on create: the defaults"`
	JSON        *parser.JSONOptions  `json:"json,omitempty" jsonschema:"json_i18n: exclude_keys (Go RE2 regular expressions, at most 20, each at most 200 characters, none matching an empty key, matched against each string's dotted key path such as @title.placeholders.count.type; a matched string is not translated and is exported as it is; ^@ leaves out the metadata of a Flutter .arb file). Left out: every key is translated"`
	Regex       *parser.RegexOptions `json:"regex,omitempty" jsonschema:"regex (regex text): rules ([{name, pattern}], 1 to 20) Go RE2 regular expressions of at most 1000 characters, none matching empty text, run over the whole file with ^ and $ at each line ((?s) lets . match a line break). Each needs a group named source (the text to translate) and may have groups named target (an existing translation, imported for review; the export writes the translation there) and key (the string's name), no other named group. The first match wins where two overlap; text outside matches is exported as it is. The file must be UTF-8"`
	TagPatterns []parser.TagPattern  `json:"tag_patterns,omitempty" jsonschema:"json_i18n, po, txt, xlsx, markdown, mdx, svg and regex: [{name, pattern}] Go RE2 regular expressions (at most 20, each at most 200 characters, none matching empty text); text a pattern matches becomes a protected tag, such as template code {{ … }}. Left out: none"`
}

func (o *FilterOptionsIn) options() *filterprofile.Options {
	if o == nil {
		return nil
	}
	out := &filterprofile.Options{InlineHTML: o.InlineHTML, HTML: o.HTML, XML: o.XML, SVG: o.SVG, IDML: o.IDML, JSON: o.JSON, Regex: o.Regex, TagPatterns: o.TagPatterns}
	if o.XLSX != nil {
		out.XLSX = &filterprofile.XLSXRules{Sheets: o.XLSX.Sheets, HeaderRow: o.XLSX.HeaderRow, Columns: o.XLSX.Columns, TargetColumns: o.XLSX.TargetColumns, ContextColumn: o.XLSX.ContextColumn, LimitColumn: o.XLSX.LimitColumn}
	}
	return out
}

type CreateFilterProfileIn struct {
	Name          string           `json:"name"`
	Format        string           `json:"format,omitempty" jsonschema:"html, xlsx, json_i18n, po (also .pot), txt, markdown, mdx, xml, svg, flare (MadCap Flare), idml (InDesign) or regex (regex text: any text file read by the profile's own rules; needs at least one extension, the only way a file reaches it, and no project, template or org default names it); left out with from_profile_id, the copied profile's"`
	Options       *FilterOptionsIn `json:"options,omitempty" jsonschema:"the options; leave out to copy from_profile_id"`
	FromProfileID *int64           `json:"from_profile_id,omitempty" jsonschema:"copy this profile (a built-in or the organization's)"`
	Extensions    []string         `json:"extensions,omitempty" jsonschema:"extra file endings OpenLoc does not read itself, such as .arb (JSON), .pxml (XML) or .properties (txt): an upload with one is read in this profile's format with this profile, unless the upload picks another of its format. Each ending belongs to at most one profile of the organization; never one OpenLoc already reads (.json, .xml, ...); none on flare profiles; at most 20. A copy never takes the endings of the profile it copies"`
}

type UpdateFilterProfileIn struct {
	ProfileID  int64            `json:"profile_id"`
	Name       *string          `json:"name,omitempty"`
	Options    *FilterOptionsIn `json:"options,omitempty" jsonschema:"replaces the whole options"`
	Extensions *[]string        `json:"extensions,omitempty" jsonschema:"replaces the extra file endings OpenLoc does not read itself, such as .arb (JSON), .pxml (XML) or .properties (txt): an upload with one is read in this profile's format with this profile, unless the upload picks another of its format. Each ending belongs to at most one profile of the organization; never one OpenLoc already reads (.json, .xml, ...); none on flare profiles; at most 20. Left out: unchanged; [] removes them all"`
	Confirm
}

type DeleteFilterProfileIn struct {
	ProfileID int64 `json:"profile_id"`
	Confirm
}

// XLSXRulesIn are filterprofile.XLSXRules with every field optional.
type XLSXRulesIn struct {
	Sheets        []string                  `json:"sheets,omitempty"`
	HeaderRow     bool                      `json:"header_row,omitempty"`
	Columns       []string                  `json:"columns,omitempty"`
	TargetColumns []parser.XLSXTargetColumn `json:"target_columns,omitempty"`
	ContextColumn string                    `json:"context_column,omitempty"`
	LimitColumn   string                    `json:"limit_column,omitempty"`
}

type SetFilterProfileDefaultIn struct {
	Format    string `json:"format" jsonschema:"html, xlsx, json_i18n, po (also .pot), txt, markdown, mdx, xml, svg, flare (MadCap Flare) or idml (InDesign)"`
	ProfileID *int64 `json:"profile_id" jsonschema:"a built-in or one of the organization's profiles of that format; null goes back to the built-in Default"`
}

type FilterProfileDefault struct {
	Format    string `json:"format"`
	ProfileID int64  `json:"profile_id"`
	Name      string `json:"name"`
}

type FilterProfileDefaults struct {
	Defaults []FilterProfileDefault `json:"defaults"`
}
