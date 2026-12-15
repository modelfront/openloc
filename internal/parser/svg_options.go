package parser

// SVGOptions are an SVG file's filter options.
type SVGOptions struct {
	// SkipElements are left out of translation, besides the elements an SVG
	// never translates (metadata, style, script, foreignObject and
	// Illustrator's private data).
	SkipElements []string `json:"skip_elements"`
	// NoTranslate leaves out an element and its subtree when one of its
	// attributes has the given value.
	NoTranslate []XMLAttrValue `json:"no_translate"`
	// TitleAndDesc translates the drawing's <title> and <desc> labels.
	TitleAndDesc bool `json:"title_and_desc"`
}

// DefaultSVGOptions returns the built-in rules: translate="no" leaves an
// element out, and the title and description are translated.
func DefaultSVGOptions() SVGOptions {
	return SVGOptions{
		SkipElements: []string{},
		NoTranslate:  []XMLAttrValue{{Name: "translate", Value: "no"}},
		TitleAndDesc: true,
	}
}

// svgFixedSkips are never translated: metadata holds XMP, whose dc:title is
// not the drawing's; foreignObject holds HTML or Illustrator's pointer to
// its data.
var svgFixedSkips = []string{"metadata", "foreignObject", "style", "script", "pgf"}

// SVGInlineElements are the lines and links inside a text: tags of its
// segment, never segments of their own, so a configuration cannot skip them.
var SVGInlineElements = []string{"tspan", "textPath", "a", "tref", "altGlyph"}

func (o SVGOptions) rules() *xmlRules {
	r := XMLOptions{
		InlineElements: SVGInlineElements,
		NoTranslate:    o.NoTranslate,
		SkipElements:   append(append([]string{}, svgFixedSkips...), o.SkipElements...),
	}.rules()
	containers := []string{"text"}
	if o.TitleAndDesc {
		containers = append(containers, "title", "desc")
	}
	r.containers = stringSet(containers)
	r.xyLines = true
	return r
}

// svgDialectFor is the dialect of an SVG read with o; nil is the defaults.
func svgDialectFor(o *SVGOptions) *xmlDialect {
	if o == nil {
		return svgDialect
	}
	return &xmlDialect{rules: o.rules(), dtdEntities: true, exportEdits: svgDropIllustratorData}
}
