package parser

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// XMLLimitScan describes a generic XML file for the upload's character limit
// question: the attributes and tags that could hold the limit.
type XMLLimitScan struct {
	// Candidates are the attributes and tags whose values are whole numbers,
	// the likely ones first.
	Candidates []XMLLimitCandidate `json:"candidates"`
	// Suggested is the first likely candidate; nil when no name suggests a
	// limit, so the upload has nothing to ask.
	Suggested *XMLLimit `json:"suggested,omitempty"`

	// present are the names the caller asked about that the file has.
	present map[XMLLimit]bool
}

// XMLLimitCandidate is an attribute or a tag whose values are whole numbers.
type XMLLimitCandidate struct {
	XMLLimit
	// Count is how many of its values are a limit: a whole number above 0.
	Count int `json:"count"`
	// Samples are a few of those values, as numbers.
	Samples []string `json:"samples"`
	// Likely: the name suggests a character limit (likelyLimitName).
	Likely bool `json:"likely"`
}

// Has reports whether the file has the attribute or tag l names, with any
// value. Only for a limit passed to ScanXMLLimit.
func (s XMLLimitScan) Has(l XMLLimit) bool { return s.present[l.Normalized()] }

const (
	// maxLimitCandidates caps the candidates a scan returns.
	maxLimitCandidates = 20
	// maxLimitNames caps the distinct names a scan counts per kind: a file
	// built to have millions of names costs no more memory than this.
	maxLimitNames = 1000
	// maxLimitSamples is how many values a candidate shows.
	maxLimitSamples = 3
	// maxLimitText is the most bytes of an element's text the scan keeps: a
	// longer text is not a limit.
	maxLimitText = 64
)

// limitWords are the words of a name that suggest a character limit, with
// their rank (0 is strongest): a whole word, or one of the usual spellings
// that join two words without a separator.
var limitWords = map[string]int{
	"max": 0, "maximum": 0, "limit": 0,
	"maxlen": 0, "maxlength": 0, "maxchars": 0, "maxsize": 0, "maxwidth": 0, "charlimit": 0,
	"len": 1, "length": 1, "size": 1,
	"textlen": 1, "textlength": 1, "strlen": 1,
}

// likelyLimitName reports whether an attribute or element name suggests a
// character limit, and how strongly (0 is strongest). A word of the name
// decides (nameWords), never letters inside another word: maxLength,
// max_len, charLimit and size do, calendarId, filename and resize do not. A
// name with the word min or minimum never does.
func likelyLimitName(name string) (rank int, ok bool) {
	for _, w := range nameWords(name) {
		if w == "min" || w == "minimum" {
			return 0, false
		}
		if r, found := limitWords[w]; found && (!ok || r < rank) {
			rank, ok = r, true
		}
	}
	return rank, ok
}

// nameWords splits a name into its lower-cased words: at every character
// that is not a letter (":", "_", "-", ".", a digit) and where the case
// changes (maxLength, XMLMaxLen).
func nameWords(name string) []string {
	var words []string
	runes := []rune(name)
	start := -1
	flush := func(end int) {
		if start >= 0 && end > start {
			words = append(words, strings.ToLower(string(runes[start:end])))
		}
		start = -1
	}
	for i, r := range runes {
		if !unicode.IsLetter(r) {
			flush(i)
			continue
		}
		if start >= 0 && unicode.IsUpper(r) {
			prevLower := unicode.IsLower(runes[i-1])
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if prevLower || nextLower {
				flush(i)
			}
		}
		if start < 0 {
			start = i
		}
	}
	flush(len(runes))
	return words
}

// limitStat counts the values of one attribute or tag name.
type limitStat struct {
	// values are the non-empty ones, numbers those that are a whole number
	// (zero included) and limits those above 0.
	values, numbers, limits int
	samples                 []string
}

func (s *limitStat) add(value string) {
	s.values++
	if !limitValueRe.MatchString(value) {
		return
	}
	s.numbers++
	n := limitValue(value)
	if n == 0 {
		return
	}
	s.limits++
	if sample := strconv.Itoa(n); len(s.samples) < maxLimitSamples && !containsString(s.samples, sample) {
		s.samples = append(s.samples, sample)
	}
}

// candidate reports a name whose values are mostly whole numbers, with at
// least one limit among them.
func (s *limitStat) candidate() bool { return s.limits > 0 && s.numbers*2 >= s.values }

// limitScanFrame is an open element of the scan.
type limitScanFrame struct {
	name string
	// children counts the element's child elements so far.
	children int
	// text is the element's own text, up to maxLimitText bytes; long is set
	// once it holds more.
	text []byte
	long bool
	// first is the text of the element's first child when that child is a
	// leaf, held until a second child shows that it has a sibling.
	first *limitLeaf
}

type limitLeaf struct{ name, text string }

// limitScanner collects the scan's counts.
type limitScanner struct {
	stats   map[XMLLimit]*limitStat
	names   map[string]int // kind → distinct names counted
	always  map[XMLLimit]bool
	present map[XMLLimit]bool
}

func (sc *limitScanner) add(kind, name, value string) {
	key := XMLLimit{Kind: kind, Name: name}
	if sc.always[key] {
		sc.present[key] = true
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	st := sc.stats[key]
	if st == nil {
		if sc.names[kind] >= maxLimitNames && !sc.always[key] {
			return
		}
		sc.names[kind]++
		st = &limitStat{}
		sc.stats[key] = st
	}
	st.add(value)
}

// ScanXMLLimit reads a generic XML file as a stream, without building its
// tree, and returns the attributes and tags that could hold a character
// limit. An attribute counts on any element. A tag counts when it holds only
// text and has an element next to it under the same parent. also are limits
// the caller asks about by name (a filter profile's): Has answers for them.
func ScanXMLLimit(content []byte, also ...XMLLimit) (XMLLimitScan, error) {
	sc := &limitScanner{
		stats: map[XMLLimit]*limitStat{}, names: map[string]int{},
		always: map[XMLLimit]bool{}, present: map[XMLLimit]bool{},
	}
	for _, l := range also {
		if l = l.Normalized(); !l.IsZero() {
			sc.always[l] = true
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(content))
	dec.Entity = xml.HTMLEntity
	var stack []*limitScanFrame
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return XMLLimitScan{}, fmt.Errorf("xml limit scan: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) >= maxXMLDepth {
				return XMLLimitScan{}, ErrXMLTooDeep
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children++
				if parent.first != nil {
					sc.add(XMLLimitTag, parent.first.name, parent.first.text)
					parent.first = nil
				}
			}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				sc.add(XMLLimitAttribute, a.Name.Local, a.Value)
			}
			stack = append(stack, &limitScanFrame{name: t.Name.Local})
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			text := []byte(t)
			if len(top.text) == 0 {
				text = bytes.TrimLeft(text, " \t\r\n")
			}
			if len(top.text)+len(text) > maxLimitText {
				top.long = true
				continue
			}
			top.text = append(top.text, text...)
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			leaf := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if leaf.children > 0 || len(stack) == 0 {
				continue
			}
			text := string(leaf.text)
			if leaf.long {
				// Too long to be a number: it still counts as a value.
				text = "…"
			}
			if parent := stack[len(stack)-1]; parent.children >= 2 {
				sc.add(XMLLimitTag, leaf.name, text)
			} else {
				parent.first = &limitLeaf{name: leaf.name, text: text}
			}
		}
	}
	return sc.result(), nil
}

func (sc *limitScanner) result() XMLLimitScan {
	out := XMLLimitScan{Candidates: []XMLLimitCandidate{}, present: sc.present}
	ranks := map[XMLLimit]int{}
	for key, st := range sc.stats {
		if !st.candidate() {
			continue
		}
		rank, likely := likelyLimitName(key.Name)
		ranks[key] = rank
		out.Candidates = append(out.Candidates, XMLLimitCandidate{XMLLimit: key, Count: st.limits, Samples: st.samples, Likely: likely})
	}
	sort.Slice(out.Candidates, func(i, j int) bool {
		a, b := out.Candidates[i], out.Candidates[j]
		switch {
		case a.Likely != b.Likely:
			return a.Likely
		case ranks[a.XMLLimit] != ranks[b.XMLLimit]:
			return ranks[a.XMLLimit] < ranks[b.XMLLimit]
		case a.Count != b.Count:
			return a.Count > b.Count
		case a.Kind != b.Kind:
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	if len(out.Candidates) > maxLimitCandidates {
		out.Candidates = out.Candidates[:maxLimitCandidates]
	}
	if len(out.Candidates) > 0 && out.Candidates[0].Likely {
		first := out.Candidates[0].XMLLimit
		out.Suggested = &first
	}
	return out
}
