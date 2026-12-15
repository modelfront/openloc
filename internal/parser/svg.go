package parser

import (
	"errors"
	"fmt"

	"openloc/internal/segmentation"
)

// SVG reads the text of an SVG drawing: <text> elements, with their <tspan>
// lines and runs as tags, and the <title> and <desc> labels. It is the XML
// parser with SVG's rules, so a translated file is the source with only the
// text spliced in.
//
// Illustrator's "Save As SVG" declares its namespaces as DOCTYPE entities,
// which this parser reads, and can embed a private copy of the artwork
// (<i:pgf>) that Illustrator opens instead of the SVG. The translated file
// leaves that copy out, or Illustrator would show the source text.
type SVG struct {
	// Segmenter splits a text element into sentences; nil is the
	// conservative built-in set.
	Segmenter *segmentation.Segmenter
	// Options are the file's filter options; nil is DefaultSVGOptions.
	Options *SVGOptions
}

var (
	// ErrSVGEmpty is a drawing without text, most often one whose text was
	// converted to outlines.
	ErrSVGEmpty = errors.New("svg: no text to translate")
	// ErrSVGAllSkipped is a drawing with text that the file configuration
	// leaves out entirely.
	ErrSVGAllSkipped = errors.New("svg: the file configuration leaves out every text")
	// ErrSVGMalformed is a file that is not well-formed XML.
	ErrSVGMalformed = errors.New("svg: not a valid SVG file")
)

var _ SentenceJoiner = SVG{}

var svgDialect = &xmlDialect{
	rules:       DefaultSVGOptions().rules(),
	dtdEntities: true,
	exportEdits: svgDropIllustratorData,
}

func (p SVG) xml() XML { return XML{Segmenter: p.Segmenter, dialect: svgDialectFor(p.Options)} }

func (p SVG) Parse(content []byte) ([]Segment, error) {
	segs, err := p.xml().Parse(content)
	if err != nil {
		return nil, svgError(err)
	}
	if len(segs) == 0 {
		if p.Options != nil {
			// Read again with the defaults only to tell the two causes apart.
			if all, err := (SVG{}).xml().Parse(content); err == nil && len(all) > 0 {
				return nil, ErrSVGAllSkipped
			}
		}
		return nil, ErrSVGEmpty
	}
	return segs, nil
}

func (p SVG) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	out, err := p.xml().Reconstruct(original, translations)
	return out, svgError(err)
}

func (p SVG) SentenceBlocks(original []byte) ([]SentenceBlock, error) {
	blocks, err := p.xml().SentenceBlocks(original)
	return blocks, svgError(err)
}

// svgError turns a decoder error into ErrSVGMalformed; the errors with a
// message of their own pass through.
func svgError(err error) error {
	if err == nil {
		return nil
	}
	for _, keep := range []error{errTooManyElements, ErrXMLTooDeep, errXMLEntities, segmentation.ErrTooCostly} {
		if errors.Is(err, keep) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", ErrSVGMalformed, err)
}

// svgDropIllustratorData removes Illustrator's private copy of the artwork:
// the <i:pgf> element and the <foreignObject> that only points to it, which
// leaves the <switch> drawing the SVG.
func svgDropIllustratorData(doc *xmlDoc) []spliceEdit {
	var edits []spliceEdit
	var walk func(n *xmlNode)
	walk = func(n *xmlNode) {
		if n.name == "pgf" || (n.name == "foreignObject" && onlyPgfRefs(n)) {
			edits = append(edits, spliceEdit{rng: TextRange{Start: n.outerStart, End: n.outerEnd}})
			return
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(doc.root)
	return edits
}

func onlyPgfRefs(n *xmlNode) bool {
	for _, c := range n.children {
		if c.name != "pgfRef" {
			return false
		}
	}
	return len(n.children) > 0
}
