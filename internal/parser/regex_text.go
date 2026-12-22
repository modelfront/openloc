package parser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A regex text file is a text file OpenLoc has no parser for, read by a file
// configuration's rules. Each rule is one RE2 pattern whose named groups say
// what the match holds: `source` (required) is the text to translate,
// `target` an existing translation and `key` the string's name. The patterns
// run over the whole file with ^ and $ matching at every line, before a
// Windows line end too; a match may span lines. Text outside the
// matches is never translated and is exported byte for byte. The export
// writes a translation into the match's target group when its rule has one,
// else in place of the source text.

// RegexOptions are a regex text file's filter options.
type RegexOptions struct {
	Rules []RegexRule `json:"rules"`
}

// RegexRule is one pattern and an optional name for people.
type RegexRule struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

// The named groups a rule may have.
const (
	regexGroupSource = "source"
	regexGroupTarget = "target"
	regexGroupKey    = "key"
)

var regexGroups = []string{regexGroupSource, regexGroupTarget, regexGroupKey}

// Import errors of a regex text file (ImportMessage).
var (
	ErrRegexNoRules   = errors.New("regex text: no rules")
	ErrRegexEmpty     = errors.New("regex text: no match")
	ErrRegexNotUTF8   = errors.New("regex text: not UTF-8")
	ErrRegexTooCostly = errors.New("regex text: rules too costly for the file")
)

// RegexImportError is a file the rules read but cannot import as it is. Msg
// is written here, names a line and never carries file content.
type RegexImportError struct {
	Msg string
}

func (e *RegexImportError) Error() string { return e.Msg }

// regexCostBudget bounds the work of reading one file: the bytes the rules
// read, each search counted, times the rule's weight (regexRule.weight).
// Searching through a reader, Go's regexp spends at most about 1.1 ns per
// unit (measured on rules of 5 to 20 instructions), so the budget is about
// 20 seconds; a file over it is refused, not read for minutes. The count
// never depends on timing, so the export of an imported file meets the same
// outcome.
var regexCostBudget int64 = 16 << 30

// regexAttemptCost is what one search costs besides the bytes it reads.
const regexAttemptCost = 8

// regexByteCost is what each byte read costs besides the rule's program
// size: the reader's own work, which dominates for a small rule.
const regexByteCost = 16

// ValidateRegexRule checks one rule's pattern: it compiles as RE2, has a
// `source` group, names no other group than the three a rule may have, and
// matches no empty text.
func ValidateRegexRule(pattern string) error {
	re, err := compileRegexRule(pattern)
	if err != nil {
		return fmt.Errorf("is not a valid regular expression: %w", err)
	}
	for _, name := range re.SubexpNames() {
		if name != "" && !slices.Contains(regexGroups, name) {
			return fmt.Errorf("has a group named %q; groups may be named source, target or key", name)
		}
	}
	if re.SubexpIndex(regexGroupSource) < 0 {
		return fmt.Errorf("needs a group named source, such as (?P<source>.+)")
	}
	if re.MatchString("") {
		return fmt.Errorf("matches empty text")
	}
	return nil
}

// compileRegexRule compiles pattern with ^ and $ matching at every line; a
// pattern may turn that off with (?-m).
func compileRegexRule(pattern string) (*regexp.Regexp, error) {
	return regexp.Compile("(?m)" + pattern)
}

// RegexText parses a text file with a file configuration's rules.
type RegexText struct {
	Options *RegexOptions
}

// regexRule is a compiled rule with its group numbers; -1 for a group the
// rule does not have. size is its program's instruction count.
type regexRule struct {
	re *regexp.Regexp
	// after is re behind one character of any kind, to search from inside
	// the text with the character before as context (findAllCounted).
	after               *regexp.Regexp
	source, target, key int
	// weight is the cost of one byte read: the program size plus
	// regexByteCost.
	weight int
}

// regexMatch is one match the file is read by: its rule and the byte offsets
// of the match and its groups (regexp's submatch index) in the matched text.
type regexMatch struct {
	rule *regexRule
	loc  []int
}

func (m regexMatch) group(i int) (start, end int, ok bool) {
	if i < 0 || m.loc[2*i] < 0 {
		return 0, 0, false
	}
	return m.loc[2*i], m.loc[2*i+1], true
}

func (p RegexText) compile() ([]*regexRule, error) {
	if p.Options == nil || len(p.Options.Rules) == 0 {
		return nil, ErrRegexNoRules
	}
	out := make([]*regexRule, 0, len(p.Options.Rules))
	for i, r := range p.Options.Rules {
		if err := ValidateRegexRule(r.Pattern); err != nil {
			return nil, fmt.Errorf("rule %d %w", i+1, err)
		}
		re, _ := compileRegexRule(r.Pattern) // validated above
		after, err := regexAfter(r.Pattern)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		size, err := regexProgramSize(r.Pattern)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		out = append(out, &regexRule{
			re:     re,
			after:  after,
			source: re.SubexpIndex(regexGroupSource),
			target: re.SubexpIndex(regexGroupTarget),
			key:    re.SubexpIndex(regexGroupKey),
			weight: size + regexByteCost,
		})
	}
	return out, nil
}

// regexAfter is pattern behind one character of any kind (regexRule.after),
// built on the parsed pattern: text joined around it would change a pattern
// that ends in \Q, which quotes to its end.
func regexAfter(pattern string) (*regexp.Regexp, error) {
	re, err := syntax.Parse("(?m)"+pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	behind := &syntax.Regexp{Op: syntax.OpConcat, Sub: []*syntax.Regexp{{Op: syntax.OpAnyChar}, re}}
	return regexp.Compile(behind.String())
}

// regexProgramSize is the number of instructions regexp runs pattern as.
func regexProgramSize(pattern string) (int, error) {
	re, err := syntax.Parse("(?m)"+pattern, syntax.Perl)
	if err != nil {
		return 0, err
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return 0, err
	}
	return len(prog.Inst), nil
}

// utf8BOM is skipped before matching, so ^ matches at the first character.
var utf8BOM = []byte("\uFEFF")

// regexText is a file as the rules read it: the text after any byte order
// mark with each \r\n read as \n, so $ matches before a Windows line end and
// no group takes its \r, and how to find a position of it in the file.
type regexText struct {
	text   string
	offset int   // bytes before the text: a byte order mark
	crlf   []int // the positions in text of each \n that is \r\n in the file
}

// fileOffset is the position in the file of position p of the text. A
// position just before a \n that is \r\n in the file is before the \r.
func (t regexText) fileOffset(p int) int {
	return t.offset + p + sort.SearchInts(t.crlf, p)
}

// line is the line number of position p of the text.
func (t regexText) line(p int) int {
	return strings.Count(t.text[:p], "\n") + 1
}

func readRegexText(content []byte) (regexText, error) {
	if !utf8.Valid(content) {
		return regexText{}, ErrRegexNotUTF8
	}
	t := regexText{}
	if bytes.HasPrefix(content, utf8BOM) {
		t.offset = len(utf8BOM)
	}
	rest := content[t.offset:]
	if !bytes.Contains(rest, []byte("\r\n")) {
		t.text = string(rest)
		return t, nil
	}
	var b strings.Builder
	b.Grow(len(rest))
	for {
		i := bytes.Index(rest, []byte("\r\n"))
		if i < 0 {
			b.Write(rest)
			break
		}
		b.Write(rest[:i])
		t.crlf = append(t.crlf, b.Len())
		b.WriteByte('\n')
		rest = rest[i+2:]
	}
	t.text = b.String()
	return t, nil
}

// matches returns the matches the file is read by, in file order: every
// match of every rule, where two overlap the one that starts first, and at
// the same start the rule listed first. Each rule runs over the whole text
// once, so ^, $ and \b see the real neighbours of every match.
func (p RegexText) matches(content []byte) ([]regexMatch, regexText, error) {
	rules, err := p.compile()
	if err != nil {
		return nil, regexText{}, err
	}
	t, err := readRegexText(content)
	if err != nil {
		return nil, regexText{}, err
	}
	weight := 0
	for _, r := range rules {
		weight += r.weight
	}
	if int64(len(t.text))*int64(weight) > regexCostBudget {
		return nil, regexText{}, ErrRegexTooCostly
	}
	var all []regexMatch
	order := map[*regexRule]int{}
	var cost int64
	for i, r := range rules {
		order[r] = i
		if err := findAllCounted(r, t.text, &cost, regexCostBudget, func(loc []int) {
			all = append(all, regexMatch{rule: r, loc: loc})
		}); err != nil {
			return nil, regexText{}, err
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].loc[0] != all[j].loc[0] {
			return all[i].loc[0] < all[j].loc[0]
		}
		return order[all[i].rule] < order[all[j].rule]
	})
	out := all[:0]
	end := 0
	for _, m := range all {
		if m.loc[0] < end {
			continue
		}
		out = append(out, m)
		end = m.loc[1]
	}
	return out, t, nil
}

// countedReader reads a string rune by rune and counts the bytes read.
type countedReader struct {
	s string
	n int
}

func (r *countedReader) ReadRune() (rune, int, error) {
	if r.n >= len(r.s) {
		return 0, 0, io.EOF
	}
	c, size := utf8.DecodeRuneInString(r.s[r.n:])
	r.n += size
	return c, size, nil
}

// findAllCounted calls emit with every match of r in text, as regexp's
// FindAllStringSubmatchIndex finds them, and adds what each search reads to
// cost. A rule whose every match reads to the end of the file costs the
// square of its length there, which bytes times program size cannot see, so
// it stops with ErrRegexTooCostly once cost passes budget. A search from
// inside the text starts one character early with r.after, so ^, $ and \b
// see the character before.
func findAllCounted(r *regexRule, text string, cost *int64, budget int64, emit func([]int)) error {
	prevEnd := -1
	for pos := 0; pos <= len(text); {
		start, re := pos, r.re
		if pos > 0 {
			_, w := utf8.DecodeLastRuneInString(text[:pos])
			start, re = pos-w, r.after
		}
		rd := countedReader{s: text[start:]}
		loc := re.FindReaderSubmatchIndex(&rd)
		*cost += int64(rd.n+regexAttemptCost) * int64(r.weight)
		if *cost > budget {
			return ErrRegexTooCostly
		}
		if loc == nil {
			return nil
		}
		for i := range loc {
			if loc[i] >= 0 {
				loc[i] += start
			}
		}
		if pos > 0 {
			// Group 0 of r.after includes the character before the match.
			_, w := utf8.DecodeRuneInString(text[loc[0]:])
			loc[0] += w
		}
		accept := true
		if loc[1] == pos {
			// An empty match: never right after the previous match, and the
			// next search starts one character on.
			accept = loc[0] != prevEnd
			if pos < len(text) {
				_, w := utf8.DecodeRuneInString(text[pos:])
				pos += w
			} else {
				pos++
			}
		} else {
			pos = loc[1]
		}
		prevEnd = loc[1]
		if accept {
			emit(loc)
		}
	}
	return nil
}

// trimmedSpan narrows [start, end) of text to its text without the
// surrounding white space, so the export keeps that space.
func trimmedSpan(text string, start, end int) (int, int) {
	s := strings.TrimLeftFunc(text[start:end], unicode.IsSpace)
	start = end - len(s)
	end = start + len(strings.TrimRightFunc(s, unicode.IsSpace))
	return start, end
}

// regexKey is the export key of the n-th match (0-based).
func regexKey(n int) string { return "match:" + strconv.Itoa(n+1) }

func (p RegexText) Parse(content []byte) ([]Segment, error) {
	ms, t, err := p.matches(content)
	if err != nil {
		return nil, err
	}
	var segs []Segment
	for n, m := range ms {
		s, e, ok := m.group(m.rule.source)
		if !ok {
			continue
		}
		s, e = trimmedSpan(t.text, s, e)
		if s == e {
			continue
		}
		seg := Segment{Key: regexKey(n), Text: t.text[s:e], Position: len(segs)}
		if m.rule.target >= 0 {
			ts, te, ok := m.group(m.rule.target)
			if !ok {
				// The export would have no place for the translation.
				return nil, &RegexImportError{Msg: fmt.Sprintf("The text on line %d has no place for its translation: its rule has a target group that matched nothing there. Change the rule so its target group always matches, even if empty, and upload the file again.", t.line(m.loc[0]))}
			}
			ts, te = trimmedSpan(t.text, ts, te)
			seg.Target = t.text[ts:te]
		}
		if s, e, ok := m.group(m.rule.key); ok {
			seg.StringID = strings.TrimSpace(t.text[s:e])
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return nil, ErrRegexEmpty
	}
	return segs, nil
}

func (p RegexText) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	ms, t, err := p.matches(original)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.Grow(len(original))
	done := 0
	for n, m := range ms {
		translated, found := translations[regexKey(n)]
		if !found {
			continue
		}
		group := m.rule.source
		if m.rule.target >= 0 {
			group = m.rule.target
		}
		s, e, ok := m.group(group)
		if !ok {
			continue // Parse refuses such a file
		}
		s, e = trimmedSpan(t.text, s, e)
		s, e = t.fileOffset(s), t.fileOffset(e)
		if len(t.crlf) > 0 {
			// A multi-line string of a Windows file takes its line ends.
			translated = strings.ReplaceAll(strings.ReplaceAll(translated, "\r\n", "\n"), "\n", "\r\n")
		}
		b.Write(original[done:s])
		b.WriteString(translated)
		done = e
	}
	b.Write(original[done:])
	return b.Bytes(), nil
}
