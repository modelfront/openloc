package parser

import (
	"bytes"
	"encoding/xml"
	"regexp"
	"strings"
)

// flareNamespace is the namespace every MadCap Flare file declares on the
// elements that use a MadCap: name.
const flareNamespace = "http://www.madcapsoftware.com/Schemas/MadCap.xsd"

// flareExtensions are the Flare file types read by name: snippets, template
// pages, tables of contents, browse sequences, variable sets, glossaries,
// micro content, page layouts, language skins and targets. A topic is an .htm
// file and is told apart by its content (isFlareTopic).
var flareExtensions = []string{".flsnp", ".flmsp", ".fltoc", ".flbrs", ".flvar", ".flglo", ".flmco", ".flpgl", ".fllng", ".fltar"}

// isFlareFilename reports a file name with one of the flareExtensions.
func isFlareFilename(lower string) bool {
	for _, ext := range flareExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// isFlareTopic reports whether the document's root element is an <html> that
// declares the MadCap namespace, which is what Flare writes on every topic.
// A page of a built output declares it too, and names the target it was built
// for (data-mc-target-type): that one is a web page, not a source file.
// A page that is not well-formed up to its root element is not a topic.
func isFlareTopic(content []byte) bool {
	se, ok := xmlRootElement(content)
	if !ok || !strings.EqualFold(se.Name.Local, "html") {
		return false
	}
	declared := false
	for _, a := range se.Attr {
		if a.Name.Local == "data-mc-target-type" {
			return false
		}
		if a.Name.Space == "xmlns" && a.Value == flareNamespace {
			declared = true
		}
	}
	return declared
}

// xmlRootElement reads the document up to its root element; ok is false when
// it is not well-formed that far.
func xmlRootElement(content []byte) (xml.StartElement, bool) {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(content, []byte("\xEF\xBB\xBF"))))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, false
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se, true
		}
	}
}

// FlareProjectLanguage reads the language of a Flare project file (.flprj):
// the xml:lang of its <CatapultProject> root. ok is false for another file,
// and lang is "" for a project that names no language.
func FlareProjectLanguage(content []byte) (lang string, ok bool) {
	se, found := xmlRootElement(content)
	if !found || se.Name.Local != "CatapultProject" {
		return "", false
	}
	for _, a := range se.Attr {
		if a.Name.Local == "lang" && (a.Name.Space == "xml" || a.Name.Space == "http://www.w3.org/XML/1998/namespace") {
			return strings.TrimSpace(a.Value), true
		}
	}
	return "", true
}

// isFlareLanguageSkin reports a language skin: its root is a <Stylesheet>.
func isFlareLanguageSkin(content []byte) bool {
	se, ok := xmlRootElement(content)
	return ok && se.Name.Local == "Stylesheet"
}

// DefaultFlareOptions returns the built-in rules of a MadCap Flare file. Names
// are local names, so "variable" is MadCap:variable.
//
//   - Inline: HTML's inline markup and Flare's inline elements, so one alone
//     in a paragraph stays a tag of its text.
//   - A cross-reference is one placeholder: Flare writes its text again from
//     the topic it points to.
//   - Skipped: scripts, styles, preformatted text and code snippets.
//   - Not translated: translate="no", and a date variable, whose text is a
//     date format.
//   - Attributes: a table of contents entry's title, an index keyword's term,
//     and the alt and title text of any element.
func DefaultFlareOptions() XMLOptions {
	return XMLOptions{
		InlineElements: []string{
			"b", "i", "em", "strong", "u", "sup", "sub", "br",
			"span", "a", "code", "tt", "small", "big",
			"img", "kbd", "var", "samp", "cite", "q", "abbr", "mark", "s", "font",
			"variable", "snippetText", "conditionalText", "keyword", "concept", "conceptLink",
			"annotation", "toggler", "footnote", "glossaryTerm", "xref",
			"expanding", "expandingHead", "expandingBody",
			"popup", "popupHead", "popupBody", "dropDownHotspot",
		},
		NoTranslate: []XMLAttrValue{
			{Name: "translate", Value: "no"},
			{Name: "Type", Value: "DateTime"},
		},
		RefElements:   []string{"xref"},
		RefAttributes: []string{},
		SkipElements:  []string{"script", "style", "pre", "codeSnippetBody", "codeSnippetCopyButton"},
		Attributes: map[string][]string{
			"TocEntry":    {"Title"},
			"keyword":     {"term"},
			XMLAnyElement: {"alt", "title"},
		},
	}
}

// flareToken matches a Flare system token, such as "[%=System.LinkedTitle%]":
// Flare fills it in when it builds.
var flareToken = regexp.MustCompile(`\[%=[^\]]*%\]`)

// flareTokensOnly matches a value that holds nothing but tokens.
var flareTokensOnly = regexp.MustCompile(`^(?:\s*` + flareToken.String() + `)+\s*$`)

// flareSkinCode matches a format code of a language skin, such as
// "{pageref}" in a cross-reference format: Flare fills it in when it builds.
var flareSkinCode = regexp.MustCompile(`\{[^{}\s][^{}]*\}`)

// flareTargetAttrs are a target's PDF metadata on <DocumentProperties>. They
// are translated whatever the file configuration says: a target is read for
// nothing else.
var flareTargetAttrs = []string{"Title", "Subject", "Keywords"}

// flareRules are the rules of a Flare file read with o: a token is a
// protected tag, a value of tokens alone and a block that is one
// cross-reference give no segment, a topic's title is its segments' context,
// and a target's PDF metadata is translated. In a language skin a format code
// is a protected tag too; only there, since a brace in a topic is the
// writer's text.
func flareRules(o XMLOptions, languageSkin bool) *xmlRules {
	r := o.rules()
	if r.attrs == nil {
		r.attrs = map[string]map[string]bool{}
	}
	if r.attrs["DocumentProperties"] == nil {
		r.attrs["DocumentProperties"] = map[string]bool{}
	}
	for _, a := range flareTargetAttrs {
		r.attrs["DocumentProperties"][a] = true
	}
	r.skipAttrValue = flareTokensOnly.MatchString
	r.refBlocksEmpty = true
	r.textTokens = flareToken
	if languageSkin {
		r.textTokens = regexp.MustCompile(flareToken.String() + `|` + flareSkinCode.String())
	}
	r.headTitle = true
	return r
}

var (
	defaultFlareRules             = flareRules(DefaultFlareOptions(), false)
	defaultFlareLanguageSkinRules = flareRules(DefaultFlareOptions(), true)
)
