package main

import (
	"fmt"
	"strconv"
	"strings"
)

// pluralRules picks a CLDR plural category ("one", "few", "other"…) for a
// whole number. It reads the rule syntax of CLDR's plurals.json and
// ordinals.json: "n % 10 = 2..4 and n % 100 != 12..14". For a whole number
// every fraction operand (v, w, f, t, c, e) is 0 and n and i are the number.
type pluralRules []pluralRule

type pluralRule struct {
	category string
	cond     [][]relation // or of ands; empty is always true
}

type relation struct {
	operand string
	mod     int64 // 0: none
	negate  bool
	ranges  [][2]int64
}

// pluralCategories is the order rules are tried in; "other" comes last and
// always applies.
var pluralCategories = []string{"zero", "one", "two", "few", "many", "other"}

// parsePluralRules reads one locale's rules, keyed "pluralRule-count-<category>".
func parsePluralRules(m map[string]any) (pluralRules, error) {
	var out pluralRules
	for _, cat := range pluralCategories {
		src, ok := m["pluralRule-count-"+cat].(string)
		if !ok {
			continue
		}
		cond, err := parseCondition(src)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", cat, src, err)
		}
		out = append(out, pluralRule{category: cat, cond: cond})
	}
	return out, nil
}

func parseCondition(src string) ([][]relation, error) {
	if i := strings.IndexByte(src, '@'); i >= 0 {
		src = src[:i] // the samples
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return nil, nil
	}
	var out [][]relation
	for _, and := range strings.Split(src, " or ") {
		var rels []relation
		for _, rel := range strings.Split(and, " and ") {
			r, err := parseRelation(strings.TrimSpace(rel))
			if err != nil {
				return nil, err
			}
			rels = append(rels, r)
		}
		out = append(out, rels)
	}
	return out, nil
}

func parseRelation(src string) (relation, error) {
	var r relation
	op := "="
	i := strings.Index(src, "!=")
	if i >= 0 {
		op, r.negate = "!=", true
	} else if i = strings.IndexByte(src, '='); i < 0 {
		return r, fmt.Errorf("no = or != in %q", src)
	}
	expr, list := strings.TrimSpace(src[:i]), strings.TrimSpace(src[i+len(op):])
	operand, mod, hasMod := strings.Cut(expr, "%")
	r.operand = strings.TrimSpace(operand)
	switch r.operand {
	case "n", "i", "v", "w", "f", "t", "c", "e":
	default:
		return r, fmt.Errorf("unknown operand %q", r.operand)
	}
	if hasMod {
		m, err := strconv.ParseInt(strings.TrimSpace(mod), 10, 64)
		if err != nil || m <= 0 {
			return r, fmt.Errorf("bad modulus in %q", src)
		}
		r.mod = m
	}
	for _, item := range strings.Split(list, ",") {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(item), "..")
		a, err := strconv.ParseInt(lo, 10, 64)
		if err != nil {
			return r, fmt.Errorf("bad value in %q", src)
		}
		b := a
		if isRange {
			if b, err = strconv.ParseInt(hi, 10, 64); err != nil {
				return r, fmt.Errorf("bad range in %q", src)
			}
		}
		r.ranges = append(r.ranges, [2]int64{a, b})
	}
	return r, nil
}

// category returns the plural category of the whole number n.
func (p pluralRules) category(n int64) string {
	for _, rule := range p {
		if rule.matches(n) {
			return rule.category
		}
	}
	return "other"
}

func (r pluralRule) matches(n int64) bool {
	if len(r.cond) == 0 {
		return true
	}
	for _, and := range r.cond {
		ok := true
		for _, rel := range and {
			if !rel.holds(n) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (r relation) holds(n int64) bool {
	v := int64(0) // fraction operands of a whole number
	if r.operand == "n" || r.operand == "i" {
		v = n
	}
	if r.mod > 0 {
		v %= r.mod
	}
	in := false
	for _, rg := range r.ranges {
		if v >= rg[0] && v <= rg[1] {
			in = true
			break
		}
	}
	return in != r.negate
}
