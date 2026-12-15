package placeable

import (
	"context"
	"sort"
	"strings"

	"openloc/internal/inlinetag"
)

// HistoryDetail is the translation history `details` key that records how
// many placeables a TM fill or insert swapped for the segment's.
const HistoryDetail = "placeables_replaced"

// Adapted is a TM match's target with the placeables of the segment being
// translated. Replaced is how many placeables changed; 0 means the target is
// the match's own.
type Adapted struct {
	Text     string
	RichText string
	Replaced int
}

// Adapt fits a TM match's target to a segment whose source differs from the
// match's source only in placeables and termbase terms: each placeable the
// segment writes differently is replaced in the target with the segment's
// text, and each term with the segment's term's one approved translation.
// lang is the source language; terms may be nil. Terms are whole words by the
// shared word rule (internal/wordseg), which segments text without spaces
// under ctx.
//
// Nothing changes when the two sources differ outside their placeables and
// terms, or have a different number or kind of them. A single value is left
// as the match has it when it is not in the target exactly once, plain and
// rich alike, or, for a term, when the term names more than one concept or
// its new concept has no single approved translation: a guess would put a
// wrong value into a translation that looks finished. The other values are
// still replaced.
func Adapt(ctx context.Context, matchSource, segmentSource, lang, target, targetRich string, terms *Terms) Adapted {
	unchanged := Adapted{Text: target, RichText: targetRich}
	swaps, ok := changed(ctx, matchSource, segmentSource, lang, terms)
	if !ok {
		return unchanged
	}
	// Keep the swaps whose value is once in the target and once in the rich
	// target's text runs. A placeable or term never spans a tag in the plain
	// target either.
	keep := make([]bool, len(swaps))
	for i, at := range locate(target, swaps) {
		keep[i] = len(at) == 1
	}
	if targetRich != "" {
		seen := make([]int, len(swaps))
		inlinetag.MapText(targetRich, func(run string) string {
			for i, at := range locate(run, swaps) {
				seen[i] += len(at)
			}
			return run
		})
		for i, n := range seen {
			keep[i] = keep[i] && n == 1
		}
	}
	var kept []swap
	for i, sw := range swaps {
		if keep[i] {
			kept = append(kept, sw)
		}
	}
	if len(kept) == 0 {
		return unchanged
	}
	text, ok := replaceAt(target, kept, locate(target, kept))
	if !ok {
		return unchanged
	}
	rich := targetRich
	if targetRich != "" {
		rich = inlinetag.MapText(targetRich, func(run string) string {
			out, fits := replaceAt(run, kept, locate(run, kept))
			if !fits {
				ok = false
				return run
			}
			return out
		})
		if !ok {
			return unchanged
		}
	}
	return Adapted{Text: text, RichText: rich, Replaced: len(kept)}
}

// span is a byte range [start, end) of a text.
type span struct{ start, end int }

// swap is one value to change in a match's target: find says where the
// match's value is in a target text, to what the segment's value is there.
type swap struct {
	find func(s string) []span
	to   func(found string) string
}

// unit is a placeable or a term of a source text.
type unit struct {
	span
	kind     string
	text     string
	concepts []int64 // a term's concepts
}

const kindTerm = "term"

// units returns s's placeables and the terms that overlap none of them, in
// text order.
func units(ctx context.Context, s, lang string, terms *Terms) []unit {
	ps := Find(s, lang)
	out := make([]unit, 0, len(ps))
	for _, p := range ps {
		out = append(out, unit{span: span{p.Start, p.End}, kind: string(p.Kind), text: p.Text})
	}
	for _, t := range terms.spans(ctx, s) {
		overlaps := false
		for _, p := range ps {
			if t.start < p.End && p.Start < t.end {
				overlaps = true
				break
			}
		}
		if !overlaps {
			out = append(out, unit{span: t.span, kind: kindTerm, text: s[t.start:t.end], concepts: t.concepts})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

// changed returns a swap for each placeable or term of matchSource that
// segmentSource writes differently, leaving out a changed term that cannot be
// swapped. ok is false when the two sources are not the same text apart from
// them.
func changed(ctx context.Context, matchSource, segmentSource, lang string, terms *Terms) (swaps []swap, ok bool) {
	mu, su := units(ctx, matchSource, lang, terms), units(ctx, segmentSource, lang, terms)
	if len(mu) != len(su) || skeleton(matchSource, mu) != skeleton(segmentSource, su) {
		return nil, false
	}
	for i := range mu {
		old, cur := mu[i], su[i]
		if old.kind != kindTerm {
			if old.text != cur.text {
				p := Placeable{Kind: Kind(old.kind), Text: old.text}
				to := cur.text
				swaps = append(swaps, swap{
					find: func(s string) []span {
						at := occurrences(s, p)
						out := make([]span, len(at))
						for j, a := range at {
							out[j] = span{a, a + len(p.Text)}
						}
						return out
					},
					to: func(string) string { return to },
				})
			}
			continue
		}
		if strings.EqualFold(old.text, cur.text) {
			continue
		}
		if sw, ok := terms.termSwap(ctx, termSpan{old.span, old.concepts}, termSpan{cur.span, cur.concepts}); ok {
			swaps = append(swaps, sw)
		}
	}
	return swaps, true
}

// skeleton is s with each unit written as its kind, so two texts that differ
// only in their placeables' and terms' values have the same skeleton.
func skeleton(s string, us []unit) string {
	var b []byte
	last := 0
	for _, u := range us {
		b = append(b, s[last:u.start]...)
		b = append(b, "\x00"+u.kind+"\x00"...)
		last = u.end
	}
	b = append(b, s[last:]...)
	return string(b)
}

// locate returns where each swap's value is in s.
func locate(s string, swaps []swap) [][]span {
	found := make([][]span, len(swaps))
	for i, sw := range swaps {
		found[i] = sw.find(s)
	}
	return found
}

// replaceAt applies each swap found exactly once in s at that place and
// leaves the others. ok is false when two of them are at the same place.
func replaceAt(s string, swaps []swap, found [][]span) (string, bool) {
	type edit struct {
		span
		text string
	}
	var edits []edit
	for i, at := range found {
		if len(at) == 1 {
			edits = append(edits, edit{at[0], swaps[i].to(s[at[0].start:at[0].end])})
		}
	}
	// Apply from the end so earlier offsets stay valid.
	sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for i := 1; i < len(edits); i++ {
		if edits[i].end > edits[i-1].start {
			return "", false
		}
	}
	for _, e := range edits {
		s = s[:e.start] + e.text + s[e.end:]
	}
	return s, true
}
