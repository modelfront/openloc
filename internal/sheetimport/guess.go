package sheetimport

import (
	"regexp"
	"strings"
	"unicode"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
)

// The roles Guesser.Columns gives the text columns of a sheet.
const (
	RoleSource = "source"
	RoleTarget = "target"
)

var (
	sourceWords = []string{"source", "term", "terms"}
	targetWords = []string{"target", "translation", "translations"}
)

// A language code as a heading of its own, and one in brackets at the end of
// a heading: "es-ES", "pt_BR", "Term (fr)".
var (
	headingCodeRe   = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]{2,8})*$`)
	bracketedCodeRe = regexp.MustCompile(`[(\[]\s*([A-Za-z]{2,3}(?:[-_][A-Za-z0-9]{2,8})*)\s*[)\]]\s*$`)
)

// ambiguousCodes are language codes that are also everyday headings ("ID",
// "No"). They count as a language only next to another language code.
var ambiguousCodes = map[string]bool{"id": true, "no": true}

// Guesser reads the headings of a first row: which column is the source or a
// target text in which language, and which holds an attribute.
type Guesser struct {
	// SourceLanguage is the language the import's source texts are in: the
	// language column that matches it is the source. Empty: the first
	// language column is.
	SourceLanguage string
	// SoleTarget is the language of a column a heading only calls a target
	// ("Translation"); empty leaves it open.
	SoleTarget string
	// Attribute names the attribute a heading's words name, or "" (nil: no
	// attributes).
	Attribute func(words []string) string

	// codes are the languages the app offers; names maps their lower-case
	// names to codes.
	codes map[string]bool
	names map[string]string
}

// NewGuesser is a Guesser that reads the languages the app offers.
func NewGuesser(languages []db.Language) Guesser {
	g := Guesser{codes: map[string]bool{}, names: map[string]string{}}
	for _, l := range languages {
		code := langcode.Normalize(l.Code)
		g.codes[code] = true
		g.names[strings.ToLower(strings.TrimSpace(l.Name))] = code
	}
	return g
}

// Guess is what a heading says about its column: a Role (RoleSource,
// RoleTarget, an attribute, or "" for nothing) and the language of a text
// column, "" when the heading leaves it open.
type Guess struct {
	Role string
	Lang string
}

// Columns guesses each column from its heading. hasText reports a heading
// that names a source or target column, which makes the first row a header.
// Each attribute goes to the first column that names it.
func (g Guesser) Columns(titles []string) (cols []Guess, hasText bool) {
	cols = make([]Guess, len(titles))
	// ambiguous: the heading is one of ambiguousCodes and nothing else.
	ambiguous := make([]bool, len(titles))
	usedAttr := map[string]bool{}
	codeHeadings := 0
	for i, title := range titles {
		words := headingWords(title)
		if g.Attribute != nil {
			if attr := g.Attribute(words); attr != "" {
				if !usedAttr[attr] {
					usedAttr[attr] = true
					cols[i].Role = attr
				}
				continue
			}
		}
		if lang, isCode := g.language(title); lang != "" {
			cols[i].Lang = lang
			ambiguous[i] = isCode && ambiguousCodes[lang]
			if isCode && !ambiguous[i] {
				codeHeadings++
			}
			continue
		}
		switch {
		case HasWord(words, sourceWords):
			cols[i].Role = RoleSource
		case HasWord(words, targetWords):
			cols[i].Role = RoleTarget
		}
	}

	// The language column of the source language is the source, unless a
	// heading already says "source"; the other languages are targets.
	sourceSet := false
	for _, c := range cols {
		sourceSet = sourceSet || c.Role == RoleSource
	}
	for i := range cols {
		c := &cols[i]
		switch {
		case ambiguous[i] && codeHeadings == 0:
			c.Lang = ""
		case c.Lang != "" && !sourceSet && (g.SourceLanguage == "" || langcode.SameBase(c.Lang, g.SourceLanguage)):
			c.Role, sourceSet = RoleSource, true
		case c.Lang != "":
			c.Role = RoleTarget
		case c.Role == RoleSource:
			c.Lang = g.SourceLanguage
		case c.Role == RoleTarget:
			c.Lang = g.SoleTarget
		}
		hasText = hasText || c.Role == RoleSource || c.Role == RoleTarget
	}
	return cols, hasText
}

// language reads the language a heading names: a code alone or in brackets
// at its end, or the name of a language the app offers. isCode is true for a
// heading that is a code and nothing else. A language the app does not offer
// is not read, since the mapping step could not show it.
func (g Guesser) language(title string) (lang string, isCode bool) {
	title = strings.TrimSpace(title)
	if headingCodeRe.MatchString(title) {
		if code := g.offered(title); code != "" {
			return code, true
		}
	}
	if m := bracketedCodeRe.FindStringSubmatch(title); m != nil {
		if code := g.offered(m[1]); code != "" {
			return code, false
		}
	}
	lower := strings.ToLower(title)
	best := ""
	for name := range g.names {
		if len(name) > len(best) && containsPhrase(lower, name) {
			best = name
		}
	}
	return g.names[best], false
}

// offered returns the normalized code when it names a language the app
// offers, falling back to its base language ("es-419" → "es").
func (g Guesser) offered(code string) string {
	code = strings.ReplaceAll(code, "_", "-")
	if !langcode.Known(code) {
		return ""
	}
	norm := langcode.Normalize(code)
	if g.codes[norm] {
		return norm
	}
	if base := langcode.BaseLang(norm); g.codes[base] {
		return base
	}
	return ""
}

// containsPhrase reports phrase inside text at word boundaries.
func containsPhrase(text, phrase string) bool {
	if phrase == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(text[from:], phrase)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(phrase)
		before := start == 0 || !isWordByte(text[start-1])
		after := end == len(text) || !isWordByte(text[end])
		if before && after {
			return true
		}
		from = start + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 0x80 || unicode.IsLetter(rune(b)) || unicode.IsDigit(rune(b))
}

// headingWords splits a heading into its lower-case words.
func headingWords(title string) []string {
	return strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// HasWord reports whether words holds one of wanted.
func HasWord(words, wanted []string) bool {
	for _, w := range words {
		for _, want := range wanted {
			if w == want {
				return true
			}
		}
	}
	return false
}
