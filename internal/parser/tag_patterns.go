package parser

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Tag patterns are a filter profile's regular expressions for code in a
// file's strings that is not HTML: Liquid's {% … %}, {{ … }}, printf's %s.
// Text a pattern matches becomes a self-closing chip,
// <x id="N" ctype="x-pattern" original_markup="code"/>, and leaves the plain
// text, so translators, MT, TM and word counts see a tag. The export writes
// the source's code back in its place, looked up by chip id in the source.

// TagPattern is one pattern: an RE2 regular expression and an optional name.
type TagPattern struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

// patternCtype is the ctype of a pattern chip.
const patternCtype = "x-pattern"

// tagPatternFormats are the formats tag patterns apply to.
var tagPatternFormats = map[string]bool{
	"json_i18n": true, "po": true, "pot": true, "txt": true, "xlsx": true, "markdown": true, "mdx": true, "svg": true, "regex": true,
}

// markdownLike reports Markdown and MDX: their strings are Markdown text
// with HTML tags in it, never HTML strings.
func markdownLike(format string) bool { return format == "markdown" || format == "mdx" }

// TagPatternFormat reports whether tag patterns apply to format.
func TagPatternFormat(format string) bool {
	return tagPatternFormats[format]
}

// TagMatcher finds the code tag patterns match.
type TagMatcher struct {
	res []*regexp.Regexp
}

// ValidateTagPattern checks one pattern: it compiles as RE2 and matches no
// empty text.
func ValidateTagPattern(pattern string) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("is not a valid regular expression: %w", err)
	}
	if re.MatchString("") {
		return fmt.Errorf("matches empty text")
	}
	return nil
}

// CompileTagPatterns compiles patterns; nil when there are none.
func CompileTagPatterns(patterns []TagPattern) (*TagMatcher, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	m := &TagMatcher{}
	for i, p := range patterns {
		if err := ValidateTagPattern(p.Pattern); err != nil {
			return nil, fmt.Errorf("tag pattern %d %w", i+1, err)
		}
		m.res = append(m.res, regexp.MustCompile(p.Pattern))
	}
	return m, nil
}

// find returns the code ranges in s, in order, none overlapping: at each
// position the longest match of any pattern.
func (m *TagMatcher) find(s string) [][2]int {
	var all [][2]int
	for _, re := range m.res {
		for _, loc := range re.FindAllStringIndex(s, -1) {
			if loc[1] > loc[0] {
				all = append(all, [2]int{loc[0], loc[1]})
			}
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i][0] != all[j][0] {
			return all[i][0] < all[j][0]
		}
		return all[i][1] > all[j][1]
	})
	var out [][2]int
	end := 0
	for _, r := range all {
		if r[0] >= end {
			out = append(out, r)
			end = r[1]
		}
	}
	return out
}

// patternChip writes the chip for code.
func patternChip(id int, code string) string {
	return `<x id="` + strconv.Itoa(id) + `" ctype="` + patternCtype + `" original_markup="` + xmlEscapeAttr(code) + `"/>`
}

// isPatternChip reports whether a rich-text token is a pattern chip.
func isPatternChip(tag string) bool {
	return strings.HasPrefix(tag, "<x") && strings.Contains(tag, ` ctype="`+patternCtype+`"`)
}

// HasPatternChips reports whether rich holds a pattern chip.
func HasPatternChips(rich string) bool {
	if !strings.Contains(rich, patternCtype) {
		return false
	}
	for _, tag := range richToken.FindAllString(rich, -1) {
		if isPatternChip(tag) {
			return true
		}
	}
	return false
}

// PatternRichExport reports whether a file read with o is a plain-text file
// (or Markdown or MDX) with tag patterns, whose export reads a translation's rich
// text for its pattern chips. See PatternTranslation.
func PatternRichExport(format string, o ParseOptions) bool {
	return len(o.TagPatterns) > 0 && TagPatternFormat(format) && (!o.InlineHTML || markdownLike(format))
}

// PatternTranslation is the stored form of a translation a PatternRichExport
// export writes: its rich text when it has one, else its text. Rich text
// holds text as written, as every format's does.
func PatternTranslation(text, rich string) string {
	if rich != "" {
		return rich
	}
	return text
}

// patternTagger reads the strings of inner with tag patterns. With plain,
// the strings are plain text: the export writes a translation's text as it
// is, with each pattern chip replaced by its code and every other chip left
// out (a line break is a line break); stripFormatting also drops the editor's
// formatting tags, as a Markdown export does. Without plain, the strings are
// HTML and the inner parser writes their tags.
type patternTagger struct {
	inner           Parser
	m               *TagMatcher
	plain           bool
	stripFormatting bool
}

// langPatternTagger is a patternTagger over a LangAwareReconstructor.
type langPatternTagger struct{ patternTagger }

func wrapTagger(inner Parser, m *TagMatcher, plain, stripFormatting bool) Parser {
	t := patternTagger{inner: inner, m: m, plain: plain, stripFormatting: stripFormatting}
	if _, ok := inner.(LangAwareReconstructor); ok {
		return langPatternTagger{t}
	}
	return t
}

func (p patternTagger) Parse(content []byte) ([]Segment, error) {
	segs, err := p.inner.Parse(content)
	if err != nil {
		return nil, err
	}
	for i := range segs {
		base := segs[i].RichText
		if base == "" {
			base = segs[i].Text
		}
		segs[i].Text, segs[i].RichText = p.tag(segs[i].Text, segs[i].RichText, sequentialIDs(maxChipID(base)))
		if segs[i].Target != "" || segs[i].TargetRichText != "" {
			own := clearPatternIDs(segs[i].TargetRichText, segs[i].RichText)
			segs[i].Target, segs[i].TargetRichText = p.tag(segs[i].Target, own, sourceIDs(segs[i].RichText, own))
		}
	}
	return segs, nil
}

// sequentialIDs numbers chips after last, in order.
func sequentialIDs(last int) func(code string) int {
	return func(string) int {
		last++
		return last
	}
}

// clearPatternIDs is a target's rich text with each of its own chips whose id
// a source pattern chip has moved to a new id after both strings' ids, so the
// target's pattern chips can take the source's ids.
func clearPatternIDs(targetRich, sourceRich string) string {
	taken := map[string]bool{}
	for _, tag := range richToken.FindAllString(sourceRich, -1) {
		if m := chipID.FindStringSubmatch(tag); m != nil && isPatternChip(tag) {
			taken[m[1]] = true
		}
	}
	if len(taken) == 0 || targetRich == "" {
		return targetRich
	}
	next := sequentialIDs(max(maxChipID(sourceRich), maxChipID(targetRich)))
	return richToken.ReplaceAllStringFunc(targetRich, func(tag string) string {
		m := chipID.FindStringSubmatchIndex(tag)
		if m == nil || !taken[tag[m[2]:m[3]]] {
			return tag
		}
		return tag[:m[2]] + strconv.Itoa(next("")) + tag[m[3]:]
	})
}

// sourceIDs numbers the chips of a target string: each code takes the id of
// a source chip with the same code not taken yet, so the export writes it
// where the target has it; a code the source lacks takes a new id after both
// strings' own.
func sourceIDs(sourceRich, targetRich string) func(code string) int {
	free := map[string][]int{}
	for _, tag := range richToken.FindAllString(sourceRich, -1) {
		if isPatternChip(tag) {
			if m := chipID.FindStringSubmatch(tag); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil {
					code := originalMarkupOf(tag)
					free[code] = append(free[code], n)
				}
			}
		}
	}
	next := sequentialIDs(max(maxChipID(sourceRich), maxChipID(targetRich)))
	return func(code string) int {
		if ids := free[code]; len(ids) > 0 {
			free[code] = ids[1:]
			return ids[0]
		}
		return next(code)
	}
}

func (p patternTagger) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	restored, err := p.restore(original, translations)
	if err != nil {
		return nil, err
	}
	return p.inner.Reconstruct(original, restored)
}

func (p langPatternTagger) ReconstructForLang(ctx context.Context, original []byte, translations map[string]string, langs ExportLangs) ([]byte, error) {
	restored, err := p.restore(original, translations)
	if err != nil {
		return nil, err
	}
	return p.inner.(LangAwareReconstructor).ReconstructForLang(ctx, original, restored, langs)
}

// tag turns the code in a string into chips, numbered by id. The text around
// the chips stays as written.
func (p patternTagger) tag(text, rich string, id func(code string) int) (string, string) {
	base := rich
	if base == "" {
		base = text
	}
	found := false
	var out strings.Builder
	pos := 0
	writeText := func(s string) {
		prev := 0
		for _, r := range p.m.find(s) {
			out.WriteString(s[prev:r[0]])
			code := s[r[0]:r[1]]
			out.WriteString(patternChip(id(code), code))
			found = true
			prev = r[1]
		}
		out.WriteString(s[prev:])
	}
	for _, loc := range richToken.FindAllStringIndex(base, -1) {
		writeText(base[pos:loc[0]])
		out.WriteString(base[loc[0]:loc[1]])
		pos = loc[1]
	}
	writeText(base[pos:])
	if !found {
		return text, rich
	}
	return p.withoutCode(text), out.String()
}

// withoutCode is text with the code the patterns find left out, the same
// ranges the chips take.
func (p patternTagger) withoutCode(text string) string {
	var b strings.Builder
	prev := 0
	for _, r := range p.m.find(text) {
		b.WriteString(text[prev:r[0]])
		prev = r[1]
	}
	b.WriteString(text[prev:])
	return b.String()
}

// maxChipID is the highest numeric chip id in rich, 0 when none.
func maxChipID(rich string) int {
	highest := 0
	for _, tag := range richToken.FindAllString(rich, -1) {
		if m := chipID.FindStringSubmatch(tag); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > highest {
				highest = n
			}
		}
	}
	return highest
}

// restore writes the source's code in place of each pattern chip of every
// translation, by key and chip id.
func (p patternTagger) restore(original []byte, translations map[string]string) (map[string]string, error) {
	segs, err := p.Parse(original)
	if err != nil {
		return nil, err
	}
	source := make(map[string]string, len(segs))
	for _, s := range segs {
		source[s.Key] = s.RichText
	}
	out := make(map[string]string, len(translations))
	for k, v := range translations {
		out[k] = p.restoreOne(v, source[k])
	}
	return out, nil
}

// restoreOne is translation with each pattern chip replaced by the code of
// the source chip with its id; a chip the source lacks is dropped. With
// plain, every other chip is written as lineBreakText (a self-closing
// line-break chip is a line break).
func (p patternTagger) restoreOne(translation, sourceRich string) string {
	if p.stripFormatting {
		translation = StripFormattingTags(translation)
	}
	if !HasPatternChips(translation) && (!p.plain || !richToken.MatchString(translation)) {
		return translation
	}
	codes := map[string]string{}
	for _, tag := range richToken.FindAllString(sourceRich, -1) {
		if isPatternChip(tag) {
			if m := chipID.FindStringSubmatch(tag); m != nil {
				codes[m[1]] = originalMarkupOf(tag)
			}
		}
	}
	var out strings.Builder
	pos := 0
	for _, loc := range richToken.FindAllStringIndex(translation, -1) {
		out.WriteString(translation[pos:loc[0]])
		tag := translation[loc[0]:loc[1]]
		switch {
		case isPatternChip(tag):
			if m := chipID.FindStringSubmatch(tag); m != nil {
				out.WriteString(codes[m[1]])
			}
		case !p.plain:
			out.WriteString(tag)
		default:
			out.WriteString(lineBreakText(tag))
		}
		pos = loc[1]
	}
	out.WriteString(translation[pos:])
	return out.String()
}

// RestorePatternChips is rich text of an HTML-strings file with each pattern
// chip replaced by the code of the source chip with its id, as the export
// writes it; a chip sourceRich lacks is dropped.
func RestorePatternChips(rich, sourceRich string) string {
	return patternTagger{}.restoreOne(rich, sourceRich)
}

// tagPatternParser is GetParserWith for a file with tag patterns.
func tagPatternParser(format string, o ParseOptions) (Parser, error) {
	m, err := CompileTagPatterns(o.TagPatterns)
	if err != nil {
		return nil, err
	}
	plain := !o.InlineHTML || markdownLike(format)
	switch format {
	case "po", "pot":
		return wrapTagger(PO{PlainText: plain}, m, plain, false), nil
	case "xlsx":
		return wrapTagger(XLSX{PlainText: plain, Layout: o.XLSXLayout}, m, plain, false), nil
	case "svg":
		// The drawing's text is XML: its own tags stay and are written back.
		return wrapTagger(withSegmenter(SVG{Options: o.SVG}, o), m, false, false), nil
	}
	var inner Parser
	switch format {
	case "txt":
		inner = TXT{PlainText: plain}
	case "json_i18n":
		inner = JSONi18n{PlainText: plain, Options: o.JSON}
	case "regex":
		inner = RegexText{Options: o.Regex}
	case "mdx":
		inner = MDX{}
	default:
		inner = Markdown{}
	}
	s := sentenceSegmenter{inner: wrapTagger(inner, m, plain, markdownLike(format)), richExport: true}
	return withSegmenter(s, o), nil
}
