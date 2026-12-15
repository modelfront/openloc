package placeable

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"openloc/internal/wordseg"
)

// Terms are the termbase terms Adapt may swap: each source term with the
// concepts it names, and each concept's approved target terms. A nil *Terms
// holds none. Not safe for concurrent use.
type Terms struct {
	// Source terms are keyed by the shared fold (wordseg.Fold), so two that
	// fold alike (ｇａｔｅ, Gate) are one term with the concepts of both.
	concepts map[string][]int64
	// sources holds one spelling per key, for wordseg.NewKeys, which folds it
	// once more to the same key (a second fold is not always the first).
	sources []string
	targets map[int64][]string // concept → approved target terms
	keys    *wordseg.Keys      // sources indexed, on first use after an Add
}

// Add records that source names concept and, when approved, that target is
// one of the concept's approved translations. A term whose target is not
// approved still marks its source text as a term, so a swap never treats it
// as plain text.
func (t *Terms) Add(concept int64, source, target string, approved bool) {
	if t.concepts == nil {
		t.concepts, t.targets = make(map[string][]int64), make(map[int64][]string)
	}
	source = strings.TrimSpace(source)
	key := wordseg.Fold(source).Text
	if key == "" {
		return
	}
	if _, known := t.concepts[key]; !known {
		t.sources = append(t.sources, source)
		t.keys = nil
	}
	if !containsID(t.concepts[key], concept) {
		t.concepts[key] = append(t.concepts[key], concept)
	}
	if target = strings.TrimSpace(target); approved && target != "" && !containsFold(t.targets[concept], target) {
		t.targets[concept] = append(t.targets[concept], target)
	}
}

// termSpan is a source term found in a text.
type termSpan struct {
	span
	concepts []int64
}

// spans returns the source terms in s as whole words by the shared word rule,
// in one pass over s, leaving out one with Hangul right after it (hangulAfter).
// Where two overlap, the one that starts first wins, then the longer one.
func (t *Terms) spans(ctx context.Context, s string) []termSpan {
	if t == nil || len(t.concepts) == 0 {
		return nil
	}
	if t.keys == nil {
		t.keys = wordseg.NewKeys(t.sources)
	}
	var all []termSpan
	for _, m := range wordseg.Prepare(ctx, s).FindKeys(t.keys) {
		if !hangulAfter(s, m.End) {
			all = append(all, termSpan{span{m.Start, m.End}, t.concepts[m.Key]})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].start != all[j].start {
			return all[i].start < all[j].start
		}
		return all[i].end > all[j].end
	})
	out := all[:0]
	for _, ts := range all {
		if len(out) == 0 || ts.start >= out[len(out)-1].end {
			out = append(out, ts)
		}
	}
	return out
}

// termSwap is the swap that writes the segment's term for the match's: the
// match's concept has its approved target terms in the target, and the
// segment's concept has exactly one approved target term to write instead.
// ok is false when there is nothing to swap: two synonyms of one concept share
// their translation, or a span names more than one concept, or the targets
// are not there to swap.
func (t *Terms) termSwap(ctx context.Context, old, cur termSpan) (sw swap, ok bool) {
	if len(old.concepts) != 1 || len(cur.concepts) != 1 || old.concepts[0] == cur.concepts[0] {
		return swap{}, false
	}
	olds, news := t.targets[old.concepts[0]], t.targets[cur.concepts[0]]
	if len(olds) == 0 || len(news) != 1 {
		return swap{}, false
	}
	return swap{
		find: func(s string) []span {
			text := wordseg.Prepare(ctx, s)
			var at []span
			for _, o := range olds {
				at = append(at, targetOccurrences(text, s, o)...)
			}
			return at
		},
		to: func(found string) string {
			for _, o := range olds {
				if strings.EqualFold(o, found) {
					return matchFirstCase(o, found, news[0])
				}
			}
			return news[0]
		},
	}, true
}

// targetOccurrences returns where find is in s, prepared as text, as a whole
// word by the shared word rule, without overlaps, leaving out one with Hangul
// right after it (hangulAfter).
func targetOccurrences(text *wordseg.Text, s, find string) []span {
	var at []span
	for _, r := range text.Find(find) {
		if !hangulAfter(s, r.End) {
			at = append(at, span{r.Start, r.End})
		}
	}
	return at
}

// hangulAfter reports whether Hangul follows s[:end]. The shared word rule lets
// it follow a match (a Korean particle, 프린터를), but it may as well be the
// rest of a longer word (윈도우창), and a particle depends on the word's last
// syllable (스캐너를, 파일을): a swap there would write a wrong word, so such
// a term is not one to swap, in the source or the target.
func hangulAfter(s string, end int) bool {
	r, _ := utf8.DecodeRuneInString(s[end:])
	return unicode.Is(unicode.Hangul, r)
}

// matchFirstCase upper-cases term's first letter when the target wrote the
// old term, stored in lower case, with an upper-case first letter, as at the
// start of a sentence. A term stored with a capital ("Windows") says nothing
// about the sentence, so the new term keeps its own case ("macOS").
func matchFirstCase(stored, found, term string) string {
	s, _ := utf8.DecodeRuneInString(stored)
	f, _ := utf8.DecodeRuneInString(found)
	r, size := utf8.DecodeRuneInString(term)
	if unicode.IsLower(s) && unicode.IsUpper(f) && unicode.IsLower(r) {
		return string(unicode.ToUpper(r)) + term[size:]
	}
	return term
}

func containsID(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
