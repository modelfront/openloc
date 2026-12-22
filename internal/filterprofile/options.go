package filterprofile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// The filter formats: a file format, with .pot under "po". Android string
// resources, XLIFF, DOCX, PPTX, PDF and Apple .strings have no filter
// profiles.
const (
	FormatHTML     = "html"
	FormatJSON     = "json_i18n"
	FormatMarkdown = "markdown"
	FormatMDX      = "mdx"
	FormatPO       = "po"
	FormatTXT      = "txt"
	FormatXLSX     = "xlsx"
	FormatXML      = "xml"
	FormatSVG      = "svg"
	FormatFlare    = "flare"
	FormatIDML     = "idml"
	// FormatRegex is a text file read by the profile's own patterns. It has
	// no ending of its own: a file is read with such a profile only through
	// the profile's extra file endings, so it has no built-in, no org
	// default and no project pick (Pickable).
	FormatRegex = "regex"
)

// Formats lists the filter formats in display order.
var Formats = []string{FormatHTML, FormatXLSX, FormatJSON, FormatPO, FormatTXT, FormatMarkdown, FormatMDX, FormatXML, FormatSVG, FormatFlare, FormatIDML, FormatRegex}

// Pickable reports a format a project, template or org default may name a
// profile for: every format but FormatRegex.
func Pickable(format string) bool {
	return slices.Contains(Formats, format) && format != FormatRegex
}

// FormatOf returns the filter format of a file format; false when the file
// format has no filter profiles.
func FormatOf(fileFormat string) (string, bool) {
	if fileFormat == "pot" {
		return FormatPO, true
	}
	if slices.Contains(Formats, fileFormat) {
		return fileFormat, true
	}
	return "", false
}

// inlineHTMLFormats are the filter formats whose strings may hold HTML.
var inlineHTMLFormats = []string{FormatJSON, FormatPO, FormatTXT, FormatXLSX}

// Options are a filter profile's import options. Only the fields of the
// profile's format are set: InlineHTML for JSON, PO, TXT and Excel, XLSX for
// Excel, HTML for HTML, XML for generic XML and for MadCap Flare, SVG for SVG,
// IDML for InDesign, JSON for JSON, Regex for regex text, and TagPatterns for JSON, PO, TXT, Excel, Markdown, MDX, SVG and regex text.
type Options struct {
	// InlineHTML: tags in strings become protected tags; false reads them as
	// plain text.
	InlineHTML *bool               `json:"inline_html,omitempty"`
	XLSX       *XLSXRules          `json:"xlsx,omitempty"`
	HTML       *parser.HTMLOptions `json:"html,omitempty"`
	XML        *parser.XMLOptions  `json:"xml,omitempty"`
	SVG        *parser.SVGOptions  `json:"svg,omitempty"`
	IDML       *parser.IDMLOptions `json:"idml,omitempty"`
	JSON       *parser.JSONOptions `json:"json,omitempty"`
	// Regex are the rules of a regex text profile.
	Regex *parser.RegexOptions `json:"regex,omitempty"`
	// TagPatterns: text they match becomes a protected tag.
	TagPatterns []parser.TagPattern `json:"tag_patterns,omitempty"`
}

// XLSXRules choose what an Excel workbook without language codes in row 1
// translates, by name and letter, so one profile fits every workbook of the
// same shape. No rules: the upload asks.
type XLSXRules struct {
	// Sheets are the sheet names to translate; none means every visible sheet.
	Sheets []string `json:"sheets"`
	// HeaderRow: row 1 names the columns and is not translated.
	HeaderRow bool `json:"header_row"`
	// Columns are column letters ("B"); none means every text cell.
	Columns []string `json:"columns"`
	// TargetColumns write each target language into its own column next to
	// the one source column in Columns, keeping the source text; none writes
	// each translation back into its source cell.
	TargetColumns []parser.XLSXTargetColumn `json:"target_columns"`
	// ContextColumn is the letter of a column whose cell is the context of
	// its row's segments; it is never translated. Empty: none.
	ContextColumn string `json:"context_column"`
	// LimitColumn is the letter of a column whose cell is the most characters
	// the translation of its row may have; it is never translated. Empty: none.
	LimitColumn string `json:"limit_column"`
}

// Empty reports rules that choose nothing, so the upload asks.
func (r XLSXRules) Empty() bool {
	return len(r.Sheets) == 0 && !r.HeaderRow && len(r.Columns) == 0 && len(r.TargetColumns) == 0 && r.ContextColumn == "" && r.LimitColumn == ""
}

// Layout is the layout the rules give the inspected workbook; nil when it
// is bilingual or none of the named sheets is a visible one.
func (r XLSXRules) Layout(in parser.XLSXInspection) *parser.XLSXLayout {
	return in.LayoutFor(r.Sheets, parser.XLSXSheetLayout{
		HeaderRow: r.HeaderRow, Columns: r.Columns, TargetColumns: r.TargetColumns,
		ContextColumn: r.ContextColumn, LimitColumn: r.LimitColumn,
	})
}

// Caps on the lists a profile holds.
const (
	maxSheets     = 100
	maxColumns    = 200
	maxSheetName  = 31 // Excel's own limit
	maxXLSXColumn = 16384
	// maxNames caps each HTML or XML name list (elements, attributes).
	maxNames   = 200
	maxNameLen = 100
	// Each pattern runs over every string of a file at import and export.
	maxTagPatterns    = 20
	maxTagPatternLen  = 200
	maxTagPatternName = 100
	// Each key pattern runs over every key of a file at import and export.
	maxKeyPatterns   = 20
	maxKeyPatternLen = 200
	// Each rule runs over a whole regex text file at import and export.
	maxRegexRules      = 20
	maxRegexPatternLen = 1000
)

// normalized returns o for format: the format's fields, defaults filled in,
// lists trimmed and de-duplicated. It is what a profile stores and returns.
func normalized(format string, o Options) Options {
	var out Options
	if slices.Contains(inlineHTMLFormats, format) {
		on := true
		if o.InlineHTML != nil {
			on = *o.InlineHTML
		}
		out.InlineHTML = &on
	}
	if format == FormatXLSX {
		r := XLSXRules{Sheets: []string{}, Columns: []string{}, TargetColumns: []parser.XLSXTargetColumn{}}
		if o.XLSX != nil {
			r.HeaderRow = o.XLSX.HeaderRow
			r.Sheets = uniqueTrimmed(o.XLSX.Sheets, false)
			r.Columns = uniqueTrimmed(o.XLSX.Columns, true)
			r.TargetColumns = parser.NormalizeXLSXTargets(o.XLSX.TargetColumns)
			r.ContextColumn = strings.ToUpper(strings.TrimSpace(o.XLSX.ContextColumn))
			r.LimitColumn = strings.ToUpper(strings.TrimSpace(o.XLSX.LimitColumn))
		}
		out.XLSX = &r
	}
	if format == FormatHTML {
		h := parser.DefaultHTMLOptions()
		if o.HTML != nil {
			h = *o.HTML
		}
		h.Attributes = normalizedAttributes(h.Attributes, true)
		out.HTML = &h
	}
	if parser.TagPatternFormat(format) {
		out.TagPatterns = normalizedTagPatterns(o.TagPatterns)
	}
	if format == FormatXML || format == FormatFlare {
		x := parser.DefaultXMLOptions()
		if format == FormatFlare {
			x = parser.DefaultFlareOptions()
		}
		if o.XML != nil {
			x = *o.XML
		}
		x.InlineElements = uniqueTrimmed(x.InlineElements, false)
		x.RefElements = uniqueTrimmed(x.RefElements, false)
		x.RefAttributes = uniqueTrimmed(x.RefAttributes, false)
		x.SkipElements = uniqueTrimmed(x.SkipElements, false)
		x.NoTranslate = normalizedMarks(x.NoTranslate)
		x.Attributes = normalizedAttributes(x.Attributes, false)
		x.Limit = x.Limit.Normalized()
		out.XML = &x
	}
	if format == FormatSVG {
		v := parser.DefaultSVGOptions()
		if o.SVG != nil {
			v = *o.SVG
		}
		v.SkipElements = uniqueTrimmed(v.SkipElements, false)
		v.NoTranslate = normalizedMarks(v.NoTranslate)
		out.SVG = &v
	}
	if format == FormatIDML {
		d := parser.DefaultIDMLOptions()
		if o.IDML != nil {
			d = *o.IDML
		}
		out.IDML = &d
	}
	if format == FormatJSON {
		j := parser.JSONOptions{}
		if o.JSON != nil {
			j = *o.JSON
		}
		j.ExcludeKeys = uniqueTrimmed(j.ExcludeKeys, false)
		out.JSON = &j
	}
	if format == FormatRegex {
		r := parser.RegexOptions{Rules: []parser.RegexRule{}}
		if o.Regex != nil {
			for _, p := range normalizedTagPatterns(regexRulesAsPatterns(o.Regex.Rules)) {
				r.Rules = append(r.Rules, parser.RegexRule(p))
			}
		}
		out.Regex = &r
	}
	return out
}

func regexRulesAsPatterns(rules []parser.RegexRule) []parser.TagPattern {
	out := make([]parser.TagPattern, len(rules))
	for i, r := range rules {
		out[i] = parser.TagPattern(r)
	}
	return out
}

func validateRegex(r *parser.RegexOptions) error {
	if r == nil {
		return nil
	}
	if len(r.Rules) == 0 {
		return httputil.WithField("regex", httputil.NewClientError("Add at least one rule with a source group."))
	}
	if len(r.Rules) > maxRegexRules {
		return httputil.WithField("regex", httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d rules.", maxRegexRules)))
	}
	for i, p := range r.Rules {
		if len([]rune(p.Pattern)) > maxRegexPatternLen {
			return httputil.WithField("regex", httputil.NewClientError(fmt.Sprintf("Rule %d is too long: at most %d characters.", i+1, maxRegexPatternLen)))
		}
		if len([]rune(p.Name)) > maxTagPatternName {
			return httputil.WithField("regex", httputil.NewClientError(fmt.Sprintf("The name of rule %d is too long: at most %d characters.", i+1, maxTagPatternName)))
		}
		if err := parser.ValidateRegexRule(p.Pattern); err != nil {
			return httputil.WithField("regex", httputil.NewClientError(fmt.Sprintf("Rule %d %s.", i+1, err)))
		}
	}
	return nil
}

// normalizedAttributes trims the element and attribute names of translated
// attributes, lower-cased when lower is set (HTML names are
// case-insensitive), merges an element named twice and drops empty names
// and elements left with no attribute. Never nil.
func normalizedAttributes(in map[string][]string, lower bool) map[string][]string {
	out := make(map[string][]string, len(in))
	for elem, names := range in {
		elem = strings.TrimSpace(elem)
		if lower {
			elem, names = strings.ToLower(elem), lowerAll(names)
		}
		if elem == "" {
			continue
		}
		if names := uniqueTrimmed(append(out[elem], names...), false); len(names) > 0 {
			out[elem] = names
		}
	}
	return out
}

// normalizedMarks trims names and drops nameless and repeated markers.
func normalizedMarks(in []parser.XMLAttrValue) []parser.XMLAttrValue {
	marks := []parser.XMLAttrValue{}
	seen := map[parser.XMLAttrValue]bool{}
	for _, m := range in {
		m.Name = strings.TrimSpace(m.Name)
		if m.Name != "" && !seen[m] {
			seen[m] = true
			marks = append(marks, m)
		}
	}
	return marks
}

// normalizedTagPatterns trims names and drops empty and repeated patterns;
// a pattern keeps its spaces, which match.
func normalizedTagPatterns(in []parser.TagPattern) []parser.TagPattern {
	out := []parser.TagPattern{}
	seen := map[string]bool{}
	for _, p := range in {
		if p.Pattern == "" || seen[p.Pattern] {
			continue
		}
		seen[p.Pattern] = true
		out = append(out, parser.TagPattern{Name: strings.TrimSpace(p.Name), Pattern: p.Pattern})
	}
	return out
}

func validateTagPatterns(ps []parser.TagPattern) error {
	if len(ps) > maxTagPatterns {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d tag patterns.", maxTagPatterns))
	}
	for i, p := range ps {
		if len([]rune(p.Pattern)) > maxTagPatternLen {
			return httputil.NewClientError(fmt.Sprintf("Tag pattern %d is too long: at most %d characters.", i+1, maxTagPatternLen))
		}
		if len([]rune(p.Name)) > maxTagPatternName {
			return httputil.NewClientError(fmt.Sprintf("The name of tag pattern %d is too long: at most %d characters.", i+1, maxTagPatternName))
		}
		if err := parser.ValidateTagPattern(p.Pattern); err != nil {
			return httputil.NewClientError(fmt.Sprintf("Tag pattern %d %s.", i+1, err))
		}
	}
	return nil
}

func validateJSON(j *parser.JSONOptions) error {
	if j == nil {
		return nil
	}
	if len(j.ExcludeKeys) > maxKeyPatterns {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d key patterns.", maxKeyPatterns))
	}
	for i, p := range j.ExcludeKeys {
		if len([]rune(p)) > maxKeyPatternLen {
			return httputil.NewClientError(fmt.Sprintf("Key pattern %d is too long: at most %d characters.", i+1, maxKeyPatternLen))
		}
		if err := parser.ValidateJSONKeyPattern(p); err != nil {
			return httputil.NewClientError(fmt.Sprintf("Key pattern %d %s.", i+1, err))
		}
	}
	return nil
}

// validate checks normalized options.
func validate(o Options) error {
	if err := validateTagPatterns(o.TagPatterns); err != nil {
		return err
	}
	if err := validateJSON(o.JSON); err != nil {
		return err
	}
	if err := validateRegex(o.Regex); err != nil {
		return err
	}
	if err := validateHTML(o.HTML); err != nil {
		return err
	}
	if err := validateXML(o.XML); err != nil {
		return err
	}
	if err := validateSVG(o.SVG); err != nil {
		return err
	}
	if o.XLSX == nil {
		return nil
	}
	if len(o.XLSX.Sheets) > maxSheets {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d sheets.", maxSheets))
	}
	for _, s := range o.XLSX.Sheets {
		if s == "" || len([]rune(s)) > maxSheetName {
			return httputil.NewClientError(fmt.Sprintf("%q is not a sheet name: 1 to %d characters.", s, maxSheetName))
		}
	}
	if len(o.XLSX.Columns) > maxColumns {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d columns.", maxColumns))
	}
	for _, c := range o.XLSX.Columns {
		if n, err := excelize.ColumnNameToNumber(c); err != nil || n < 1 || n > maxXLSXColumn {
			return httputil.NewClientError(fmt.Sprintf("%q is not a column.", c))
		}
	}
	if err := parser.ValidateXLSXTargets(o.XLSX.Columns, o.XLSX.TargetColumns); err != nil {
		return httputil.NewClientError(err.Error())
	}
	if err := parser.ValidateXLSXContextColumn(o.XLSX.ContextColumn, o.XLSX.Columns, o.XLSX.TargetColumns); err != nil {
		return httputil.NewClientError(err.Error())
	}
	if err := parser.ValidateXLSXLimitColumn(o.XLSX.LimitColumn, o.XLSX.ContextColumn, o.XLSX.Columns, o.XLSX.TargetColumns); err != nil {
		return httputil.NewClientError(err.Error())
	}
	return nil
}

// uniqueTrimmed trims each value, drops empties and repeats, and upper-cases
// when upper is set.
func uniqueTrimmed(in []string, upper bool) []string {
	out := []string{}
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if upper {
			v = strings.ToUpper(v)
		}
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func lowerAll(in []string) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = strings.ToLower(v)
	}
	return out
}

// checkSizes refuses lists longer than the caps before anything walks them:
// normalizing and validating are per-item work on a body of up to 1 MB.
func checkSizes(o Options) error {
	lists := [][]string{}
	if o.XLSX != nil {
		if len(o.XLSX.Sheets) > maxSheets {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d sheets.", maxSheets))
		}
		if len(o.XLSX.Columns) > maxColumns {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d columns.", maxColumns))
		}
		if len(o.XLSX.TargetColumns) > parser.MaxXLSXTargetColumns {
			return httputil.NewClientError(fmt.Sprintf("At most %d languages can have their own column.", parser.MaxXLSXTargetColumns))
		}
	}
	if o.HTML != nil {
		if len(o.HTML.Attributes) > maxNames {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can name at most %d elements.", maxNames))
		}
		for _, attrs := range o.HTML.Attributes {
			lists = append(lists, attrs)
		}
	}
	var marks [][]parser.XMLAttrValue
	if o.XML != nil {
		lists = append(lists, o.XML.InlineElements, o.XML.RefElements, o.XML.RefAttributes, o.XML.SkipElements)
		marks = append(marks, o.XML.NoTranslate)
		if len(o.XML.Attributes) > maxNames {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can name at most %d elements.", maxNames))
		}
		for _, attrs := range o.XML.Attributes {
			lists = append(lists, attrs)
		}
	}
	if o.SVG != nil {
		lists = append(lists, o.SVG.SkipElements)
		marks = append(marks, o.SVG.NoTranslate)
	}
	for _, m := range marks {
		if len(m) > maxNames {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d do-not-translate markers.", maxNames))
		}
	}
	if len(o.TagPatterns) > maxTagPatterns {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d tag patterns.", maxTagPatterns))
	}
	if o.Regex != nil && len(o.Regex.Rules) > maxRegexRules {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d rules.", maxRegexRules))
	}
	if o.JSON != nil && len(o.JSON.ExcludeKeys) > maxKeyPatterns {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d key patterns.", maxKeyPatterns))
	}
	for _, l := range lists {
		if len(l) > maxNames {
			return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d names in a list.", maxNames))
		}
	}
	return nil
}
