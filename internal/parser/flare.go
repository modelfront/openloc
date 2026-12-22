package parser

import (
	"context"
	"strings"

	"openloc/internal/langcode"
	"openloc/internal/segmentation"
)

// Flare reads a MadCap Flare source file: a topic, snippet or template page
// (XHTML with MadCap: elements), a table of contents, a browse sequence, a
// variable set, a glossary, a micro content file, a page layout, a language
// skin or a target. It is the XML parser with Flare's rules, so a translated
// file is the source with only the text spliced in: Flare opens a file only
// when it is well-formed and every name keeps its case.
type Flare struct {
	// Segmenter splits a text into sentences; nil is the conservative
	// built-in set.
	Segmenter *segmentation.Segmenter
	// Options are the file's filter options; nil is DefaultFlareOptions.
	Options *XMLOptions
}

var (
	_ SentenceJoiner         = Flare{}
	_ LangAwareReconstructor = Flare{}
)

// xml returns the XML parser that reads content. target is the language an
// export writes on the root element; "" leaves it as it is.
func (p Flare) xml(content []byte, target string) XML {
	skin := isFlareLanguageSkin(content)
	rules := defaultFlareRules
	switch {
	case p.Options != nil:
		rules = flareRules(*p.Options, skin)
	case skin:
		rules = defaultFlareLanguageSkinRules
	}
	return XML{Segmenter: p.Segmenter, dialect: &xmlDialect{
		rules: rules,
		tagEdits: func(doc *xmlDoc, specs []xmlSegmentSpec, translations map[string]string) map[*xmlNode][]spliceEdit {
			edits := map[*xmlNode][]spliceEdit{}
			flareLanguageEdit(doc, target, edits)
			flareVariableEdits(doc, specs, translations, edits)
			return edits
		},
	}}
}

// Parse reads the file with its tracked changes accepted. Reconstruct,
// ReconstructForLang and SentenceBlocks do the same, so the segments and the
// translated file come from the same text.
func (p Flare) Parse(content []byte) ([]Segment, error) {
	accepted := acceptFlareChanges(content)
	return p.xml(accepted, "").Parse(accepted)
}

// Reconstruct writes translations without knowing the job's languages, so
// the file's language stays as it is. The export uses ReconstructForLang.
func (p Flare) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	accepted := acceptFlareChanges(original)
	return p.xml(accepted, "").Reconstruct(accepted, translations)
}

// ReconstructForLang writes translations and names the target language on
// the root element of a file that names its language there.
func (p Flare) ReconstructForLang(_ context.Context, original []byte, translations map[string]string, langs ExportLangs) ([]byte, error) {
	accepted := acceptFlareChanges(original)
	return p.xml(accepted, langcode.Normalize(langs.Target)).Reconstruct(accepted, translations)
}

func (p Flare) SentenceBlocks(original []byte) ([]SentenceBlock, error) {
	accepted := acceptFlareChanges(original)
	return p.xml(accepted, "").SentenceBlocks(accepted)
}

// flareLanguageAttrs names, per root element, the attribute that holds a
// Flare file's language: a topic, a language skin, the project file and a
// target. A file's own language outranks the project's in Flare, so a
// translated file that kept the source language would build with the wrong
// one.
var flareLanguageAttrs = map[string]string{
	"html":            "xml:lang",
	"Stylesheet":      "xml:lang",
	"CatapultProject": "xml:lang",
	"CatapultTarget":  "Language",
}

// flareLanguageEdit sets the root's language attribute (flareLanguageAttrs)
// to target, when the root has it.
func flareLanguageEdit(doc *xmlDoc, target string, edits map[*xmlNode][]spliceEdit) {
	root := doc.root
	if target == "" || root == nil {
		return
	}
	attr, ok := flareLanguageAttrs[root.name]
	if !ok {
		return
	}
	if rng, ok := attrValueRange(root.startTag(doc.src), attr); ok && rng.Start < rng.End {
		edits[root] = append(edits[root], spliceEdit{rng: rng, text: xmlEscapeAttrValue(target)})
	}
}

// flareVariableEdits keeps a variable's cached value in step with its
// translation: a <Variable> stores its text a second time in
// EvaluatedDefinition. Only a definition that is one plain segment and whose
// cached value was its text is rewritten; any other stays as Flare wrote it.
func flareVariableEdits(doc *xmlDoc, specs []xmlSegmentSpec, translations map[string]string, edits map[*xmlNode][]spliceEdit) {
	for _, spec := range specs {
		n := spec.node
		if spec.attr != "" || spec.block != "" || n.name != "Variable" || len(spec.content.inlines) > 0 {
			continue
		}
		translated := translations[spec.key]
		// A translation with tags has no plain form to cache.
		if translated == "" || strings.Contains(translated, "<g ") || strings.Contains(translated, "<x ") {
			continue
		}
		tag := n.startTag(doc.src)
		rng, ok := attrValueRange(tag, "EvaluatedDefinition")
		if !ok || strings.TrimSpace(xmlUnescapeText(tag[rng.Start:rng.End])) != spec.content.plain {
			continue
		}
		edits[n] = append(edits[n], spliceEdit{rng: rng, text: xmlEscapeAttrValue(translated)})
	}
}
