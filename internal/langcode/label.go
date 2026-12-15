package langcode

import (
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Label names a language the way an LLM prompt should carry it: the English
// name followed by the canonical code — "Austrian German (de-AT)".
//
// Both halves earn their place. A bare code leaves the model to guess whether
// "de-at" is a language, a country or a typo. A bare name is ambiguous the
// other way: "German" says nothing about which variant the job wants, which is
// the whole point of running de-AT rather than de.
//
// The name comes from CLDR, so it is the one an English-speaking reviewer would
// recognize. The code is re-rendered in canonical BCP 47 casing ("de-AT", not
// the lowercase form the database stores) because that is the form the model
// has seen everywhere else.
//
// A code CLDR does not recognize — including the Wildcard sentinel — comes back
// unchanged. Naming it is a nicety; passing it through is what keeps the prompt
// correct.
func Label(code string) string {
	code = strings.TrimSpace(code)
	if code == "" {
		return ""
	}
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	name := display.English.Languages().Name(tag)
	if name == "" {
		return code
	}
	return name + " (" + tag.String() + ")"
}

// BCP47 renders code in canonical BCP 47 casing — "es-MX", "zh-Hans" — the
// form documents such as Office files write, rather than the lowercase form
// the database stores. A code that does not parse comes back unchanged.
func BCP47(code string) string {
	code = strings.TrimSpace(code)
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	return tag.String()
}

// Known reports a code that names a language CLDR knows, such as "id" or
// "pt-BR". A short word that merely parses as a code ("sku", "qty") does not.
func Known(code string) bool {
	tag, err := language.Parse(strings.TrimSpace(code))
	return err == nil && display.English.Languages().Name(tag) != ""
}

// WithRegion renders code in canonical BCP 47 casing with a region, as CAT
// tools such as Trados need one: a code without a region gets the one it
// most likely means ("en" → "en-US"), and a script the region implies is
// dropped ("zh-Hans" → "zh-CN", but "sr-Latn" → "sr-Latn-RS"). A code with
// a region keeps it; one that does not parse comes back unchanged. Names
// reads such a file back as the code it was written for.
func WithRegion(code string) string {
	code = strings.TrimSpace(code)
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	if script, conf := tag.Script(); conf == language.Exact {
		if _, rconf := tag.Region(); rconf == language.Exact {
			return tag.String()
		}
		region, _ := tag.Region()
		base, _ := tag.Base()
		if plain, err := language.Compose(base, region); err == nil {
			if s, _ := plain.Script(); s == script {
				return plain.String()
			}
		}
		if withRegion, err := language.Compose(tag, region); err == nil {
			return withRegion.String()
		}
		return tag.String()
	}
	if region, conf := tag.Region(); conf != language.Exact {
		if withRegion, err := language.Compose(tag, region); err == nil {
			tag = withRegion
		}
	}
	return tag.String()
}

// CATLanguage is the code a CAT file names lang by, among a project's
// targets: its WithRegion form, unless that form is another of the targets
// ("de-DE" in a project with "de" and "de-de"), which would make the file
// name that other target on its way back (Names). Then it is lang itself.
func CATLanguage(lang string, targets []string) string {
	regional := WithRegion(lang)
	if n := Normalize(regional); n != Normalize(lang) && slices.Contains(NormalizeAll(targets), n) {
		return BCP47(lang)
	}
	return regional
}
