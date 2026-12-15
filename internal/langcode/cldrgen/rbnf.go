package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// rbnf runs a locale's CLDR spell-out rules (the cldr-rbnf package) for
// whole numbers that are zero or more. It covers what those rules use of
// ICU's RuleBasedNumberFormat:
//
//   - a rule applies from its base value up to the next rule's; its divisor
//     is the highest power of its radix (10, or the one after "/") not above
//     the base value;
//   - →→ formats the remainder by the divisor, ←← the quotient, with the
//     rule set named between the arrows or else the rule's own; →→→ formats
//     the remainder with the rule before this one;
//   - =%name= formats the same number with another rule set;
//   - text in [ ] is left out when the remainder is 0, and [a|b] is a when
//     it is not and b when it is;
//   - $(cardinal,one{…}other{…})$ picks the text for the quotient's plural
//     category ($(ordinal,…)$ by the ordinal categories);
//   - a rule whose number is a multiple of its divisor while its base value
//     is not, and that has a remainder substitution, yields to the rule
//     before it.
//
// Negative, fraction, infinity and not-a-number rules are skipped, and a
// decimal format substitution (=#,##0=) writes digits.
type rbnf struct {
	sets              map[string]*ruleSet
	cardinal, ordinal pluralRules
}

type ruleSet struct {
	name  string
	rules []*rule // whole-number rules by ascending base value
}

type rule struct {
	base, divisor int64
	body          string
	set           *ruleSet
	prev          *rule
}

// errNoRule is a number below a rule set's first whole-number rule: the set
// does not spell it.
var errNoRule = errors.New("no rule for the number")

// maxDepth bounds the substitutions one number goes through; the spell-out
// rules need a handful.
const maxDepth = 64

func parseRBNF(sets map[string]any, cardinal, ordinal pluralRules) (*rbnf, error) {
	r := &rbnf{sets: map[string]*ruleSet{}, cardinal: cardinal, ordinal: ordinal}
	for name, v := range sets {
		list, ok := v.([]any)
		if !ok || !strings.HasPrefix(name, "%") || name == "%%lenient-parse" {
			continue
		}
		rs := &ruleSet{name: name}
		for _, item := range list {
			pair, ok := item.([]any)
			if !ok || len(pair) != 2 {
				return nil, fmt.Errorf("%s: a rule is not a [base, body] pair", name)
			}
			desc, _ := pair[0].(string)
			body, _ := pair[1].(string)
			base, radix, whole, err := parseBase(desc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			if !whole {
				continue
			}
			rs.rules = append(rs.rules, &rule{base: base, divisor: divisorOf(base, radix), body: cleanBody(body), set: rs})
		}
		sort.SliceStable(rs.rules, func(i, j int) bool { return rs.rules[i].base < rs.rules[j].base })
		for i := 1; i < len(rs.rules); i++ {
			rs.rules[i].prev = rs.rules[i-1]
		}
		r.sets[name] = rs
	}
	return r, nil
}

// parseBase reads a rule's base value: "100", "100000/1000" (radix 1000),
// "11000000/1,000". whole is false for the negative, fraction, infinity and
// not-a-number rules ("-x", "x.x", "0.x", "Inf", "NaN").
func parseBase(desc string) (base, radix int64, whole bool, err error) {
	if desc == "" || desc[0] < '0' || desc[0] > '9' {
		return 0, 0, false, nil
	}
	b, rad, hasRadix := strings.Cut(desc, "/")
	if strings.ContainsAny(b, ".x") {
		return 0, 0, false, nil
	}
	if base, err = strconv.ParseInt(strings.ReplaceAll(b, ",", ""), 10, 64); err != nil {
		return 0, 0, false, fmt.Errorf("base value %q: %w", desc, err)
	}
	radix = 10
	if hasRadix {
		if radix, err = strconv.ParseInt(strings.ReplaceAll(rad, ",", ""), 10, 64); err != nil || radix < 2 {
			return 0, 0, false, fmt.Errorf("radix in %q", desc)
		}
	}
	return base, radix, true, nil
}

func divisorOf(base, radix int64) int64 {
	d := int64(1)
	for d <= base/radix {
		d *= radix
	}
	return d
}

// cleanBody drops the closing ';' and the apostrophe that keeps a leading
// space.
func cleanBody(body string) string {
	body = strings.TrimSuffix(strings.TrimSpace(body), ";")
	return strings.TrimPrefix(body, "'")
}

// format spells n with the named rule set.
func (r *rbnf) format(set string, n int64) (string, error) {
	return r.formatSet(set, n, 0)
}

func (r *rbnf) formatSet(set string, n int64, depth int) (string, error) {
	rs, ok := r.sets[set]
	if !ok {
		return "", fmt.Errorf("unknown rule set %s", set)
	}
	if n < 0 {
		return "", fmt.Errorf("%s: negative number %d", set, n)
	}
	i := sort.Search(len(rs.rules), func(i int) bool { return rs.rules[i].base > n }) - 1
	if i < 0 {
		return "", errNoRule
	}
	ru := rs.rules[i]
	if ru.prev != nil && ru.rollsBack(n) {
		ru = ru.prev
	}
	return r.apply(ru, n, depth)
}

func (ru *rule) rollsBack(n int64) bool {
	return strings.Contains(ru.body, "→") && n%ru.divisor == 0 && ru.base%ru.divisor != 0
}

func (r *rbnf) apply(ru *rule, n int64, depth int) (string, error) {
	if depth > maxDepth {
		return "", fmt.Errorf("%s: substitutions nest deeper than %d", ru.set.name, maxDepth)
	}
	text, err := optional(ru.body, n%ru.divisor != 0)
	if err != nil {
		return "", fmt.Errorf("%s %d: %w", ru.set.name, ru.base, err)
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		rest := text[i:]
		var (
			s   string
			end int
			err error
		)
		switch {
		case strings.HasPrefix(rest, "→→→"):
			if ru.prev == nil {
				return "", fmt.Errorf("%s %d: →→→ with no rule before it", ru.set.name, ru.base)
			}
			s, err = r.apply(ru.prev, n%ru.divisor, depth+1)
			end = len("→→→")
		case strings.HasPrefix(rest, "→"):
			s, end, err = r.substitute(ru, rest, "→", n%ru.divisor, depth)
		case strings.HasPrefix(rest, "←"):
			s, end, err = r.substitute(ru, rest, "←", n/ru.divisor, depth)
		case strings.HasPrefix(rest, "="):
			s, end, err = r.substitute(ru, rest, "=", n, depth)
		case strings.HasPrefix(rest, "$("):
			s, end, err = r.plural(rest, n/ru.divisor)
		default:
			b.WriteByte(text[i])
			i++
			continue
		}
		if err != nil {
			return "", err
		}
		b.WriteString(s)
		i += end
	}
	return b.String(), nil
}

// substitute formats v for the substitution at the start of s, delimited by
// mark ("→%name→", "←←", "=#,##0="), and returns its length in s.
func (r *rbnf) substitute(ru *rule, s, mark string, v int64, depth int) (string, int, error) {
	stop := strings.Index(s[len(mark):], mark)
	if stop < 0 {
		return "", 0, fmt.Errorf("%s %d: unclosed %s in %q", ru.set.name, ru.base, mark, ru.body)
	}
	desc := s[len(mark) : len(mark)+stop]
	end := len(mark) + stop + len(mark)
	switch {
	case desc == "" && mark != "=":
		out, err := r.formatSet(ru.set.name, v, depth+1)
		return out, end, err
	case strings.HasPrefix(desc, "%"):
		out, err := r.formatSet(desc, v, depth+1)
		return out, end, err
	case strings.HasPrefix(desc, "#") || strings.HasPrefix(desc, "0"):
		return strconv.FormatInt(v, 10), end, nil
	}
	return "", 0, fmt.Errorf("%s %d: substitution %q not supported", ru.set.name, ru.base, s[:end])
}

// plural picks the text of "$(cardinal,one{…}other{…})$" for v and returns
// the pattern's length in s.
func (r *rbnf) plural(s string, v int64) (string, int, error) {
	stop := strings.Index(s, ")$")
	if stop < 0 {
		return "", 0, fmt.Errorf("unclosed plural in %q", s)
	}
	kind, forms, ok := strings.Cut(s[2:stop], ",")
	if !ok {
		return "", 0, fmt.Errorf("plural without forms in %q", s)
	}
	var rules pluralRules
	switch kind {
	case "cardinal":
		rules = r.cardinal
	case "ordinal":
		rules = r.ordinal
	default:
		return "", 0, fmt.Errorf("plural kind %q", kind)
	}
	byCat := map[string]string{}
	for forms != "" {
		cat, rest, ok := strings.Cut(forms, "{")
		text, after, ok2 := strings.Cut(rest, "}")
		if !ok || !ok2 {
			return "", 0, fmt.Errorf("bad plural forms in %q", s)
		}
		byCat[strings.TrimSpace(cat)] = text
		forms = after
	}
	text, ok := byCat[rules.category(v)]
	if !ok {
		text = byCat["other"]
	}
	return text, stop + len(")$"), nil
}

// optional resolves the bracketed parts of a rule body: "[a]" is a when
// nonZero, else nothing; "[a|b]" is a when nonZero, else b.
func optional(body string, nonZero bool) (string, error) {
	var b strings.Builder
	for {
		open := strings.IndexByte(body, '[')
		if open < 0 {
			b.WriteString(body)
			return b.String(), nil
		}
		stop := strings.IndexByte(body[open:], ']')
		if stop < 0 {
			return "", fmt.Errorf("unclosed [ in %q", body)
		}
		b.WriteString(body[:open])
		inner := body[open+1 : open+stop]
		then, otherwise, _ := strings.Cut(inner, "|")
		if nonZero {
			b.WriteString(then)
		} else {
			b.WriteString(otherwise)
		}
		body = body[open+stop+1:]
	}
}
