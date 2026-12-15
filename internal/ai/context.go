package ai

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"openloc/internal/jsonutil"
	"openloc/internal/segmentprompt"
)

// Document context: segments of the file sent beside a batch as read-only
// context, so the model reads a segment in its place in the document instead
// of on its own. It travels as its own user message before the batch, which
// keeps the batch format (and every prompt written against it) unchanged, and
// lets the whole-file block be cached by the provider (cache.go).

// MaxFileContextChars caps one whole-file block. A file over it is sent in
// sections (context_sections.go): past this size a block would crowd the
// model's context window on every request.
const MaxFileContextChars = 200_000

// MaxNeighborContextChars caps the nearby-segments block of one request. Over
// it, the segments farthest from the batch are left out first.
const MaxNeighborContextChars = 20_000

// ContextSegment is one segment of the job as document context. ID uses the
// same scheme as the batch, so the model can find the segments it is asked
// about in the document.
type ContextSegment struct {
	ID          string `json:"id"`
	Source      string `json:"source,omitempty"`
	Translation string `json:"translation,omitempty"`
	// Origin is where the translation came from: ice, exact, fuzzy, mt, ape
	// or imported; empty once a person changed the text, or with no
	// translation.
	Origin   string `json:"origin,omitempty"`
	Approved bool   `json:"approved,omitempty"`
	// InBatch marks a nearby-segments entry that stands for a segment of the
	// batch: its text is in the batch message, so the entry carries only its
	// id and place.
	InBatch bool `json:"in_batch,omitempty"`
}

// Document is the read-only context a run sends beside each batch. The zero
// value sends none.
type Document struct {
	Mode          string
	NeighborCount int
	// Segments is the whole job in document order.
	Segments []ContextSegment

	index map[string]int
	// sections are the whole-file blocks, built once per run (one for a file
	// within MaxFileContextChars); sectionIdx is each segment's section.
	sections   []section
	sectionIdx []int
}

// cacheWarmup sends the first request of a whole-file section alone. A cache
// entry exists only once the first reply starts, so requests sent before that
// would each write the same prefix again, at the cache-write price.
type cacheWarmup struct {
	mu      sync.Mutex
	claimed bool
	ready   chan struct{}
}

func newCacheWarmup() *cacheWarmup { return &cacheWarmup{ready: make(chan struct{})} }

// sectionWarmups holds a section's warm-up per batch size. The cached prefix
// ends with the section block but starts with the request's reply schema,
// which names one key per segment: a batch of another size (a file's last
// short batch, a one-segment retry) has a prefix of its own, and needs its own
// warm-up or its parallel requests each write it.
type sectionWarmups struct {
	mu     sync.Mutex
	bySize map[int]*cacheWarmup
}

func newSectionWarmups() *sectionWarmups {
	return &sectionWarmups{bySize: map[int]*cacheWarmup{}}
}

// forSize is the warm-up of the section's batches of n segments.
func (s *sectionWarmups) forSize(n int) *cacheWarmup {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.bySize[n]
	if !ok {
		w = newCacheWarmup()
		s.bySize[n] = w
	}
	return w
}

// claim makes the caller the section's warm-up when nobody is yet; first
// reports it. Every other caller gets ready, closed once the warm-up request
// is over, and waits on it. A nil warm-up (nothing cached) waits for nothing.
func (w *cacheWarmup) claim() (first bool, ready <-chan struct{}) {
	if w == nil {
		return false, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.claimed {
		return false, w.ready
	}
	w.claimed = true
	return true, w.ready
}

// finish ends the warm-up, failed or not: a later caller must not queue
// behind a request that is over.
func (w *cacheWarmup) finish() { close(w.ready) }

// PlanDocument builds a run's Document from the prompt's settings and the
// job's segments. A whole file over MaxFileContextChars is split into
// sections; Sections reports how many.
func PlanDocument(c segmentprompt.Context, segs []ContextSegment) Document {
	if c.Mode == segmentprompt.DocumentNone || c.Mode == "" || len(segs) == 0 {
		return Document{}
	}
	doc := Document{Mode: c.Mode, NeighborCount: max(c.NeighborCount, 1), Segments: segs}
	doc.index = make(map[string]int, len(segs))
	for i, s := range segs {
		doc.index[s.ID] = i
	}
	if c.Mode == segmentprompt.DocumentFile {
		doc.sections, doc.sectionIdx = planSections(segs)
	}
	return doc
}

// active reports whether the run sends any document context.
func (d Document) active() bool {
	return d.Mode == segmentprompt.DocumentFile || d.Mode == segmentprompt.DocumentNeighbors
}

// cacheable reports whether the block is the same on every request of the
// run, which is what makes caching it pay off. A neighbors block changes per
// batch, so marking it would buy cache writes that are never read.
func (d Document) cacheable() bool { return d.Mode == segmentprompt.DocumentFile }

// blockFor is the context message for one batch, "" when there is none.
func (d Document) blockFor(batch []batchItem) string {
	switch d.Mode {
	case segmentprompt.DocumentFile:
		if s := d.sectionOfBatch(batch); s >= 0 {
			return d.sections[s].block
		}
		return ""
	case segmentprompt.DocumentNeighbors:
		return d.neighborsBlock(batch)
	}
	return ""
}

// neighborsBlock is the nearby-segments message for one batch: up to
// NeighborCount segments on each side of every batch segment, so a batch whose
// segments are far apart gets a window around each, not the stretch between
// them. The batch's own segments appear only as in_batch placeholders.
func (d Document) neighborsBlock(batch []batchItem) string {
	inBatch := make(map[int]bool, len(batch))
	for _, it := range batch {
		if i, ok := d.index[it.ID]; ok {
			inBatch[i] = true
		}
	}
	// dist is each candidate's distance to the nearest batch segment.
	dist := map[int]int{}
	for b := range inBatch {
		for k := 1; k <= d.NeighborCount; k++ {
			for _, i := range []int{b - k, b + k} {
				if i < 0 || i >= len(d.Segments) || inBatch[i] {
					continue
				}
				if old, seen := dist[i]; !seen || k < old {
					dist[i] = k
				}
			}
		}
	}
	// Nearest first, then document order, until the budget is spent.
	cands := make([]int, 0, len(dist))
	for i := range dist {
		cands = append(cands, i)
	}
	slices.SortFunc(cands, func(a, b int) int {
		return cmp.Or(cmp.Compare(dist[a], dist[b]), cmp.Compare(a, b))
	})
	keep := make(map[int]bool, len(cands))
	budget := MaxNeighborContextChars
	for _, i := range cands {
		n := len(d.Segments[i].Source) + len(d.Segments[i].Translation)
		if n > budget {
			continue
		}
		budget -= n
		keep[i] = true
	}
	// The batch alone, with nothing around it, is no context at all.
	if len(keep) == 0 {
		return ""
	}
	segs := make([]ContextSegment, 0, len(keep)+len(inBatch))
	for i, s := range d.Segments {
		switch {
		case inBatch[i]:
			segs = append(segs, ContextSegment{ID: s.ID, InBatch: true})
		case keep[i]:
			segs = append(segs, s)
		}
	}
	return renderContextBlock(segs)
}

// renderContextBlock writes segs as {"document_context":[…]}, one segment per
// line like the batch. The batch's own segments stay in the list, as full
// entries or in_batch placeholders: their place among the others is the point.
func renderContextBlock(segs []ContextSegment) string {
	var b strings.Builder
	b.WriteString("{\"document_context\":[\n")
	for i, s := range segs {
		if i > 0 {
			b.WriteString(",\n")
		}
		item, err := jsonutil.MarshalNoEscape(s)
		if err != nil {
			continue
		}
		b.WriteString("  ")
		b.Write(item)
	}
	b.WriteString("\n]}")
	return b.String()
}

// documentInstruction is the system-prompt line that tells the model what the
// context message is. Platform-owned, like the output contract.
const documentInstruction = "\n\nA request may start with read-only context: segments of the same document, in document order, under \"document_context\". The segments you are asked about appear there too, with the same id; an entry with \"in_batch\": true stands for one of them and carries no text. Use the context for meaning, terminology and consistency, but return results only for the segments in the batch, which always comes last."

// PreviewDocumentBlock is a sample context message for the prompt preview, ""
// for a prompt that sends none.
func PreviewDocumentBlock(mode string) string {
	if mode != segmentprompt.DocumentFile && mode != segmentprompt.DocumentNeighbors {
		return ""
	}
	current := ContextSegment{ID: "1", Source: "<source text>"}
	if mode == segmentprompt.DocumentNeighbors {
		current = ContextSegment{ID: "1", InBatch: true}
	}
	return renderContextBlock([]ContextSegment{
		{ID: "0", Source: "<previous source>", Translation: "<previous translation>", Origin: "ice", Approved: true},
		current,
		{ID: "2", Source: "<next source>", Translation: "<next translation>", Origin: "fuzzy"},
	})
}
