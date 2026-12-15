package qa

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"openloc/internal/inlinetag"
)

// WhitespaceCheckType is the rule that reports misplaced spaces in the
// target. A space is any Unicode space separator: a regular, no-break or
// narrow no-break space, and so on. Tabs and line breaks are not spaces.
const WhitespaceCheckType = "whitespace"

// maxWhitespacePlaces caps how many places one message names.
const maxWhitespacePlaces = 5

// noSpaceBefore are the marks no language writes a space before. French puts
// one before ; : ! ? and », so those are not checked.
var noSpaceBefore = map[rune]bool{',': true, '.': true, ')': true, ']': true, '}': true}

// DefaultWhitespaceConfig has every sub-check on.
func DefaultWhitespaceConfig() WhitespaceConfig {
	return WhitespaceConfig{MultipleSpaces: true, LeadingTrailing: true, BeforePunctuation: true}
}

// ValidateWhitespaceConfig checks a whitespace config for saving and returns
// it with every sub-check spelled out. Unknown fields are a client error.
func ValidateWhitespaceConfig(raw []byte) ([]byte, error) {
	return validateRuleConfig(WhitespaceCheckType, raw, DefaultWhitespaceConfig())
}

// checkWhitespace reports, in one finding, runs of two or more spaces in the
// target, spaces before the marks in noSpaceBefore, and a target that starts
// or ends with a space where the source does not, or the other way round.
// Each inline tag counts as one character that is neither space nor
// punctuation, so a tag between two spaces keeps them apart and the content
// a placeholder shows is never read.
func checkWhitespace(ctx context.Context, p CheckAllParams, severity string) []Issue {
	cfg := readRuleConfig(ctx, WhitespaceCheckType, p.RuleConfigs[WhitespaceCheckType], DefaultWhitespaceConfig(), "qa.whitespace_config_malformed")
	source, target := visibleText(p.Source, p.SourceRichText), visibleText(p.Target, p.TargetRichText)
	var parts []string
	if cfg.MultipleSpaces {
		if m := multipleSpaces(target); m != "" {
			parts = append(parts, m)
		}
	}
	if cfg.BeforePunctuation {
		parts = append(parts, spacesBeforePunctuation(target)...)
	}
	if cfg.LeadingTrailing {
		parts = append(parts, edgeSpaces(source, target)...)
	}
	if len(parts) == 0 {
		return nil
	}
	// One finding: findings are stored one per check type.
	return []Issue{{CheckType: WhitespaceCheckType, Severity: severity, Message: strings.Join(parts, "; ")}}
}

// tagRune stands for an inline tag in the text the check reads.
const tagRune = '\uFFFC'

// visible is a segment's text as runes, each inline tag one tagRune, with the
// label each tag shows in the editor.
type visible struct {
	r      []rune
	labels map[int]string
}

// visibleText reads a segment side: its rich text when it has one, entities
// decoded, else its plain text.
func visibleText(plain, rich string) visible {
	tags := inlinetag.Tags(rich)
	if rich == "" || len(tags) == 0 {
		if rich != "" {
			plain = inlinetag.EncodeVisible(inlinetag.NewTable(), rich)
		}
		return visible{r: []rune(plain)}
	}
	v := visible{labels: map[int]string{}}
	pos := 0
	for _, tg := range tags {
		// The text between two tags holds none, so encoding only decodes it.
		v.r = append(v.r, []rune(inlinetag.EncodeVisible(inlinetag.NewTable(), rich[pos:tg.Start]))...)
		v.labels[len(v.r)] = inlinetag.Label(tg)
		v.r = append(v.r, tagRune)
		pos = tg.End
	}
	v.r = append(v.r, []rune(inlinetag.EncodeVisible(inlinetag.NewTable(), rich[pos:]))...)
	return v
}

// show is what position i looks like in the editor.
func (v visible) show(i int) string {
	if l, ok := v.labels[i]; ok {
		return l
	}
	return string(v.r[i])
}

func isSpace(r rune) bool { return unicode.Is(unicode.Zs, r) }

// multipleSpaces reports every run of two or more spaces: one at the start,
// and each other one by the word before it. A run with no word before it,
// after a line break or a tab, is reported unnamed.
func multipleSpaces(v visible) string {
	t := v.r
	atStart, found := false, false
	var places []string
	for i := 0; i < len(t); {
		if !isSpace(t[i]) {
			i++
			continue
		}
		j := i
		for j < len(t) && isSpace(t[j]) {
			j++
		}
		if j-i >= 2 {
			found = true
			if i == 0 {
				atStart = true
			} else {
				places = append(places, wordBefore(v, i))
			}
		}
		i = j
	}
	var where []string
	if atStart {
		where = append(where, "at the start")
	}
	if a := after(places); a != "" {
		where = append(where, a)
	}
	if !found {
		return ""
	}
	if len(where) == 0 {
		return "Multiple spaces"
	}
	return "Multiple spaces " + strings.Join(where, " and ")
}

// spacesBeforePunctuation reports each space before a mark in noSpaceBefore.
// A mark followed by a letter or digit starts a word or number (".NET",
// ".5") and is not punctuation.
func spacesBeforePunctuation(v visible) []string {
	t := v.r
	var out []string
	for i := 1; i < len(t); i++ {
		if !noSpaceBefore[t[i]] || !isSpace(t[i-1]) {
			continue
		}
		if i+1 < len(t) && (unicode.IsLetter(t[i+1]) || unicode.IsDigit(t[i+1])) {
			continue
		}
		start := i - 1
		for start > 0 && isSpace(t[start-1]) {
			start--
		}
		msg := fmt.Sprintf("Space before %q", string(t[i]))
		if a := after([]string{wordBefore(v, start)}); a != "" {
			msg += " " + a
		}
		out = append(out, msg)
	}
	return capPlaces(out)
}

// edgeSpaces reports a start or end that has a space on one side only.
func edgeSpaces(source, target visible) []string {
	var out []string
	for _, edge := range []struct {
		name string
		has  func([]rune) bool
	}{
		{"starts", func(r []rune) bool { return len(r) > 0 && isSpace(r[0]) }},
		{"ends", func(r []rune) bool { return len(r) > 0 && isSpace(r[len(r)-1]) }},
	} {
		src, tgt := edge.has(source.r), edge.has(target.r)
		switch {
		case tgt && !src:
			out = append(out, "Target "+edge.name+" with a space; the source does not")
		case src && !tgt:
			out = append(out, "Source "+edge.name+" with a space; the target does not")
		}
	}
	return out
}

// wordBefore returns what the editor shows between the previous whitespace
// and position i, at most 20 characters of it, a tag counting as one.
func wordBefore(v visible, i int) string {
	start := i
	for start > 0 && !unicode.IsSpace(v.r[start-1]) && i-start < 20 {
		start--
	}
	var b strings.Builder
	for k := start; k < i; k++ {
		b.WriteString(v.show(k))
	}
	return b.String()
}

// after renders `after "a", "b"` for the named places, capped; an empty name
// is a place at the start of a line and is not named.
func after(places []string) string {
	var named []string
	for _, p := range places {
		if p != "" {
			named = append(named, fmt.Sprintf("%q", p))
		}
	}
	if len(named) == 0 {
		return ""
	}
	return "after " + strings.Join(capPlaces(named), ", ")
}

// capPlaces keeps the first maxWhitespacePlaces items and says how many more
// there are.
func capPlaces(items []string) []string {
	if len(items) <= maxWhitespacePlaces {
		return items
	}
	out := append([]string(nil), items[:maxWhitespacePlaces]...)
	out[maxWhitespacePlaces-1] += fmt.Sprintf(" and %d more", len(items)-maxWhitespacePlaces)
	return out
}
