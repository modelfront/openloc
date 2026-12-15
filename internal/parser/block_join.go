package parser

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

// A join across blocks puts the end of one block and the start of the
// blocks after it into one segment: the fix for a sentence a scan (OCR)
// broke over several paragraphs. Only formats whose parser says where each
// block sits (Segment.Block) take part. Its translation is stored under a
// range key "<first sentence key>..<last sentence key>". Export makes the
// blocks it touches one: the first block's earlier sentences, the
// translation, then the sentences it leaves of its last block, in the first
// block; the other blocks are removed.

// BlockInfo is where a block sits in its file, for a join across blocks.
type BlockInfo struct {
	// Container is the part of the file the block is in (the body, one table
	// cell, a header); blocks join only inside one.
	Container string
	// Style is the block's paragraph style; blocks join only with the same.
	Style string
	// Prev is the key of the block right before this one in its container,
	// "" when anything else (a table, a section break) sits between them.
	Prev string
}

// ErrBlockBoundary is a run of sentences over blocks that cannot become
// one: a block of another container or style, something between two blocks,
// or a format whose blocks do not join.
var ErrBlockBoundary = errors.New("parser: these blocks cannot be joined")

// crossRangeSep separates the two sentence keys of a range over blocks.
const crossRangeSep = ".."

func crossRangeKey(first, last string) string {
	return first + crossRangeSep + last
}

// splitCrossRangeKey returns the first and last sentence keys of a range key
// over blocks.
func splitCrossRangeKey(key string) (first, last string, ok bool) {
	first, last, ok = strings.Cut(key, crossRangeSep)
	return first, last, ok && first != "" && last != ""
}

// BlockJoiner is a parser whose neighbour blocks a join can put together.
type BlockJoiner interface {
	FileSentences(original []byte) (FileSentences, error)
}

// FileSentences is every sentence of a file in file order, with the block
// each belongs to.
type FileSentences struct {
	blocks []fileBlock
	keys   map[string]int // sentence key to its index
	total  int
}

type fileBlock struct {
	seg   Segment
	plan  sentencePlan
	split bool // the block splits into sentences, keyed "<block>#<n>"
	start int  // index of its first sentence
	chips int  // highest chip id of the block's rich text
}

func (b fileBlock) sentenceKey(k int) string {
	if !b.split {
		return b.seg.Key
	}
	return sentenceKey(b.seg.Key, k)
}

func (b fileBlock) gaps() []string {
	if len(b.plan.richGaps) > 0 {
		return b.plan.richGaps
	}
	return b.plan.plainGaps
}

// FileSentences lists the file's sentences. A format whose blocks carry no
// BlockInfo lists none.
func (s sentenceSegmenter) FileSentences(original []byte) (FileSentences, error) {
	blocks, err := s.inner.Parse(original)
	if err != nil {
		return FileSentences{}, err
	}
	plans, err := s.plans(blocks)
	if err != nil {
		return FileSentences{}, err
	}
	return newFileSentences(blocks, plans), nil
}

func newFileSentences(blocks []Segment, plans map[string]sentencePlan) FileSentences {
	fs := FileSentences{keys: map[string]int{}}
	for _, b := range blocks {
		if b.Block == nil {
			return FileSentences{}
		}
		plan, split := plans[b.Key]
		if !split {
			plan = wholePlan(b)
		}
		fb := fileBlock{seg: b, plan: plan, split: split, start: fs.total, chips: maxChipID(b.RichText)}
		for k := range plan.parts {
			fs.keys[fb.sentenceKey(k)] = fs.total + k
		}
		fs.total += len(plan.parts)
		fs.blocks = append(fs.blocks, fb)
	}
	return fs
}

// wholePlan is the plan of a block that stays one sentence.
func wholePlan(b Segment) sentencePlan {
	part := sentencePart{text: b.Text}
	plan := sentencePlan{parts: []sentencePart{part}, plainGaps: []string{"", ""}}
	if richToken.MatchString(b.RichText) {
		plan.parts[0].rich, plan.parts[0].sourceRich = b.RichText, b.RichText
		plan.richGaps = []string{"", ""}
	}
	return plan
}

// Locate returns the sentences a key names, as indexes i..j: a sentence's
// key, a block's key, a range key of one block, or a range key over blocks.
func (f FileSentences) Locate(key string) (i, j int, ok bool) {
	if k, ok := f.keys[key]; ok {
		return k, k, true
	}
	if first, last, ok := splitCrossRangeKey(key); ok {
		i, ok1 := f.keys[first]
		j, ok2 := f.keys[last]
		return i, j, ok1 && ok2 && i < j
	}
	if m := numberedRangeRe.FindStringSubmatch(key); m != nil {
		i, ok1 := f.keys[m[1]+"#"+m[2]]
		j, ok2 := f.keys[m[1]+"#"+m[3]]
		return i, j, ok1 && ok2 && i < j
	}
	return 0, 0, false
}

// block returns the index of the block sentence k belongs to.
func (f FileSentences) block(k int) int {
	return sort.Search(len(f.blocks), func(b int) bool { return f.blocks[b].start > k }) - 1
}

// SameBlock reports whether sentences i and j are of one block.
func (f FileSentences) SameBlock(i, j int) bool {
	return f.block(i) == f.block(j)
}

// Range is sentences i..j as one segment. Within one block it is
// SentenceBlock.Range. Over two or more blocks its Rich numbers the chips of
// every block after the first after the ones before it, from the first
// sentence's chips, and the error is ErrBlockBoundary when the blocks may not
// be joined.
func (f FileSentences) Range(i, j int) (SentenceRange, error) {
	if i >= 0 && j < f.total && i < j && f.SameBlock(i, j) {
		blk := f.blocks[f.block(i)]
		r := blk.plan.run(i-blk.start, j-blk.start)
		r.Key = numberedRangeKey(blk.seg.Key, i-blk.start, j-blk.start)
		return r, nil
	}
	r, _, err := f.crossRange(i, j)
	return r, err
}

// crossRange is Range, and what renumbering its chips from 1 subtracted.
func (f FileSentences) crossRange(i, j int) (SentenceRange, int, error) {
	if i < 0 || j >= f.total || i >= j {
		return SentenceRange{}, 0, ErrBlockBoundary
	}
	a, b := f.block(i), f.block(j)
	if a == b || !f.chained(a, b) {
		return SentenceRange{}, 0, ErrBlockBoundary
	}
	pieces := make([]Piece, 0, j-i+1)
	bases := make([]int, 0, j-i+1)
	shift := 0 // chip ids of the blocks before, from block a
	for m := a; m <= b; m++ {
		blk := f.blocks[m]
		gaps := blk.gaps()
		from, to := 0, len(blk.plan.parts)-1
		if m == a {
			from = i - blk.start
		}
		if m == b {
			to = j - blk.start
		}
		for k := from; k <= to; k++ {
			part := blk.plan.parts[k]
			p := Piece{Text: part.text, Rich: part.rich, ChipBase: part.idBase + shift}
			switch {
			case k > from:
				p.Gap = gaps[k]
			case m > a:
				p.Gap = " "
			}
			pieces = append(pieces, p)
			bases = append(bases, p.ChipBase)
		}
		shift += blk.chips
	}
	text, rich := JoinPieces(pieces)
	base := 0
	if rich != "" {
		rich, base = renumberChipIDs(rich)
	}
	offsets := make([]int, len(bases))
	for k, c := range bases {
		offsets[k] = c - base
	}
	key := crossRangeKey(f.blocks[a].sentenceKey(i-f.blocks[a].start), f.blocks[b].sentenceKey(j-f.blocks[b].start))
	return SentenceRange{Key: key, Text: text, Rich: rich, Offsets: offsets}, base, nil
}

// chained reports whether blocks a..b follow each other with nothing
// between them, in one container, with one style.
func (f FileSentences) chained(a, b int) bool {
	first := f.blocks[a].seg.Block
	for m := a + 1; m <= b; m++ {
		cur := f.blocks[m].seg.Block
		if cur.Prev == "" || cur.Prev != f.blocks[m-1].seg.Key ||
			cur.Container != first.Container || cur.Style != first.Style {
			return false
		}
	}
	return true
}

// BlockJoin is how export writes one range over blocks: the translation of
// Into carries the chips of From too (numbered after Into's, block by block),
// and the blocks in From go.
type BlockJoin struct {
	Into string   `json:"into"`
	From []string `json:"from"`
}

// blockWriter is an inner parser that can write joins over blocks.
type blockWriter interface {
	reconstructBlocks(original []byte, translations map[string]string, joins []BlockJoin) ([]byte, error)
}

// crossExport is what export does with one range over blocks.
type crossExport struct {
	key        string
	head, tail int // first and last block
	from, to   int // first sentence in the head, last in the tail
	base       int // added to the translation's chip ids
}

// errUnplacedRange is a range over blocks export cannot write: the file no
// longer chains those blocks the way it did at the join.
var errUnplacedRange = &ExportError{Msg: "A segment joined across paragraphs no longer matches the file. Split it and join it again, then download the file."}

// crossExports finds the ranges over blocks among translations, in file
// order. A range that does not chain, or overlaps one found earlier, fails
// the export: writing the file without it would drop its translation.
func (f FileSentences) crossExports(translations map[string]string) ([]crossExport, error) {
	var keys []string
	for k := range translations {
		if _, _, ok := splitCrossRangeKey(k); ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []crossExport
	covered := make([]bool, f.total)
	for _, k := range keys {
		i, j, ok := f.Locate(k)
		if !ok {
			return nil, errUnplacedRange
		}
		_, base, err := f.crossRange(i, j)
		if err != nil || slices.Contains(covered[i:j+1], true) {
			return nil, errUnplacedRange
		}
		for n := i; n <= j; n++ {
			covered[n] = true
		}
		a, b := f.block(i), f.block(j)
		out = append(out, crossExport{
			key: k, head: a, tail: b,
			from: i - f.blocks[a].start, to: j - f.blocks[b].start, base: base,
		})
	}
	slices.SortFunc(out, func(x, y crossExport) int { return x.head - y.head })
	return out, nil
}
