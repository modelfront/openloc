package ai

import (
	"sync"

	"openloc/internal/jsonutil"
	"openloc/internal/segmentprompt"
)

// Whole-file context in sections. A file whose block fits MaxFileContextChars
// is one section: the whole file, the same bytes on every request. A bigger
// file is cut into balanced sections that each fit; a batch gets the section
// it sits in, so every batch of one section sends the same bytes and the
// provider cache still works, section by section.

// sectionOverlap is how many segments of the sections around it a section
// block repeats on each side, so a batch at a section's edge still sees what
// comes just before and after it.
const sectionOverlap = 3

// sectionFill is the share of MaxFileContextChars a section's own segments
// aim for, leaving room for the overlap.
const sectionFill = 0.9

type section struct {
	block string
	// warmups are shared by every copy of the Document, so they cover the
	// run's parallel calls too.
	warmups *sectionWarmups
}

// planSections cuts segs into sections and renders each block once.
func planSections(segs []ContextSegment) ([]section, []int) {
	sizes := make([]int, len(segs))
	total := len(renderContextBlock(nil))
	for i, s := range segs {
		item, err := jsonutil.MarshalNoEscape(s)
		if err == nil {
			sizes[i] = len(item) + len(",\n  ")
		}
		total += sizes[i]
	}
	idx := make([]int, len(segs))
	if total <= MaxFileContextChars {
		return []section{{block: renderContextBlock(segs), warmups: newSectionWarmups()}}, idx
	}
	budget := int(MaxFileContextChars * sectionFill)
	// share is the even size of the sections the text from here on needs.
	share := func(rem int) int { return rem / ((rem + budget - 1) / budget) }

	var sections []section
	from, filled := 0, 0
	cut := func(to int) {
		lo, hi := max(from-sectionOverlap, 0), min(to+sectionOverlap, len(segs))
		for i := from; i < to; i++ {
			idx[i] = len(sections)
		}
		sections = append(sections, section{block: renderContextBlock(segs[lo:hi]), warmups: newSectionWarmups()})
		from, filled = to, 0
	}
	// A section is cut just under an even share of what is left, and the share
	// is worked out again after every cut: a cut that stops short of its share
	// spreads the difference over the sections after it, so the last one is
	// never a stray segment or two, and a section that can hold all that is
	// left takes it.
	rest := total
	target := share(rest)
	for i, n := range sizes {
		if i > from && filled+n > target && filled+rest > budget {
			cut(i)
			target = share(rest)
		}
		filled += n
		rest -= n
	}
	cut(len(segs))
	return sections, idx
}

// Sections is how many whole-file blocks the run sends: 1 for a file within
// MaxFileContextChars, more for a bigger one, 0 in the other modes.
func (d Document) Sections() int { return len(d.sections) }

// sectionOf is the section of the segment with the given id, -1 for an id the
// document does not know or a mode without sections.
func (d Document) sectionOf(id string) int {
	i, ok := d.index[id]
	if !ok || len(d.sections) == 0 {
		return -1
	}
	return d.sectionIdx[i]
}

// sectionOfBatch is the section of the batch's first known segment.
func (d Document) sectionOfBatch(batch []batchItem) int {
	for _, it := range batch {
		if s := d.sectionOf(it.ID); s >= 0 {
			return s
		}
	}
	return -1
}

// warmupFor is the warm-up of the batch's section for the batch's size; nil
// when nothing is cached.
func (d Document) warmupFor(batch []batchItem) *cacheWarmup {
	if d.Mode != segmentprompt.DocumentFile {
		return nil
	}
	if s := d.sectionOfBatch(batch); s >= 0 {
		return d.sections[s].warmups.forSize(len(batch))
	}
	return nil
}

// splitBySection cuts every batch where its segments change section, so each
// request's block holds all of its segments. A file in one section is
// returned as it is.
func (d Document) splitBySection(batches [][]batchItem) [][]batchItem {
	if len(d.sections) < 2 {
		return batches
	}
	out := make([][]batchItem, 0, len(batches))
	for _, b := range batches {
		start, cur := 0, d.sectionOf(b[0].ID)
		for i := 1; i < len(b); i++ {
			if s := d.sectionOf(b[i].ID); s >= 0 && s != cur {
				if cur >= 0 {
					out = append(out, b[start:i])
					start = i
				}
				cur = s
			}
		}
		out = append(out, b[start:])
	}
	return out
}

// sectionStarts lets one batch of each section take a concurrency slot before
// any other batch of the call does. A section's batches of other sizes have
// warm-ups of their own, so a split file can have more warm-ups than slots;
// without this a section could wait for another section's warm-ups.
type sectionStarts struct {
	mu      sync.Mutex
	pending int
	opened  map[int]bool
	all     chan struct{}
}

func newSectionStarts(d Document, batches [][]batchItem) *sectionStarts {
	st := &sectionStarts{opened: map[int]bool{}, all: make(chan struct{})}
	for _, b := range batches {
		if d.warmupFor(b) == nil {
			continue
		}
		if s := d.sectionOfBatch(b); !st.opened[s] {
			st.opened[s] = true
			st.pending++
		}
	}
	clear(st.opened)
	if st.pending == 0 {
		close(st.all)
	}
	return st
}

// claim claims the batch's warm-up w, as cacheWarmup.claim does, and makes the
// first batch of section s to get here the section's lead when it is the
// warm-up's first request. Both happen under one lock, so the batch that sends
// a section's first request is always its lead. A section's first batch that
// finds its warm-up claimed by an earlier call counts the section as begun at
// once. A lead must call started exactly once, when it holds a slot.
func (st *sectionStarts) claim(s int, w *cacheWarmup) (lead, first bool, ready <-chan struct{}) {
	st.mu.Lock()
	defer st.mu.Unlock()
	first, ready = w.claim()
	if w == nil || st.opened[s] {
		return false, first, ready
	}
	st.opened[s] = true
	if !first {
		st.startedLocked()
	}
	return first, first, ready
}

// started counts one section as begun; the last one lets every other batch go.
func (st *sectionStarts) started() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.startedLocked()
}

func (st *sectionStarts) startedLocked() {
	st.pending--
	if st.pending == 0 {
		close(st.all)
	}
}
