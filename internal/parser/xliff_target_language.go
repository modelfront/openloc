package parser

import (
	"regexp"
	"strings"

	"openloc/internal/langcode"
)

var (
	// A <file> tag only: <file-info> and other <file…> names do not match.
	xliffFileTag     = regexp.MustCompile(`<file(?:[\s/][^>]*)?>`)
	xliffTargetAttr  = regexp.MustCompile(`\btarget-language\s*=\s*("[^"]*"|'[^']*')`)
	xliffRootTag     = regexp.MustCompile(`<xliff\b[^>]*>`)
	xliffTrgLangAttr = regexp.MustCompile(`\btrgLang\s*=\s*("[^"]*"|'[^']*')`)
	// The root's own version only: whitespace, not a prefix's colon, before
	// it, so a tool's sdl:version="2.0" on a 1.2 root does not count.
	xliffVersion2 = regexp.MustCompile(`\sversion\s*=\s*["']2`)
)

// SetXLIFFTargetLanguage names lang as the target language of an exported
// XLIFF: target-language on every <file> in XLIFF 1.x, trgLang on the root
// in XLIFF 2, added where missing. The uploaded file may name
// another language, or none; the export holds lang's translations. A value
// that already names lang among the project's targets keeps its own spelling
// (langcode.Names): DE stays DE, and de-DE stays de-DE for de.
func SetXLIFFTargetLanguage(doc []byte, lang string, targets []string) []byte {
	if lang == "" {
		return doc
	}
	out := string(doc)
	if loc := xliffRootTag.FindStringIndex(out); loc != nil && xliffVersion2.MatchString(out[loc[0]:loc[1]]) {
		root := out[loc[0]:loc[1]]
		if xliffTrgLangAttr.MatchString(root) {
			root = replaceLangAttr(xliffTrgLangAttr, root, "trgLang", lang, targets)
		} else {
			// XLIFF 2 requires trgLang once a target exists.
			root = root[:len(root)-1] + ` trgLang="` + lang + `">`
		}
		return []byte(out[:loc[0]] + root + out[loc[1]:])
	}
	out = xliffFileTag.ReplaceAllStringFunc(out, func(tag string) string {
		if xliffTargetAttr.MatchString(tag) {
			return replaceLangAttr(xliffTargetAttr, tag, "target-language", lang, targets)
		}
		end := len(tag) - 1
		if strings.HasSuffix(tag, "/>") {
			end = len(tag) - 2
		}
		return tag[:end] + ` target-language="` + lang + `"` + tag[end:]
	})
	return []byte(out)
}

// replaceLangAttr sets the attribute attr re matches in tag to lang, unless
// it already names lang among targets.
func replaceLangAttr(re *regexp.Regexp, tag, attr, lang string, targets []string) string {
	return re.ReplaceAllStringFunc(tag, func(m string) string {
		v := re.FindStringSubmatch(m)[1]
		if langcode.Names(v[1:len(v)-1], lang, targets) {
			return m
		}
		return attr + `="` + lang + `"`
	})
}
