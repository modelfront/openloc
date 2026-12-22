package parser

import (
	"context"
	"errors"
	"slices"
	"sort"

	"openloc/internal/segmentation"
)

// IDML parses InDesign Markup Language packages (.idml), the interchange
// format InDesign saves with File > Save As. A closed InDesign document
// (.indd) is not read: only Adobe software can.
//
// It translates the stories of the document in reading order: the stories
// placed on spreads, then on master spreads, then any story placed nowhere.
// Options can leave out the stories placed only on master spreads.
// Text on hidden layers, in hidden page items, in hidden conditions and in
// InDesign notes is left as it is. Tables, footnotes and anchored frames
// follow the paragraph that holds them.
//
// Each paragraph splits into sentences. Export rebuilds a paragraph style
// range only when one of its sentences has a translation and copies every
// other byte and part of the package as it is. Keys are the story part, the
// element path of the paragraph style range and the paragraph's place in it.
type IDML struct {
	// Segmenter splits a paragraph into sentences; nil is the conservative
	// built-in set.
	Segmenter *segmentation.Segmenter
	// Options are the file's filter options; nil is DefaultIDMLOptions.
	Options *IDMLOptions
}

var (
	ErrIDMLTooLarge  = errors.New("idml: document is too large when unzipped")
	ErrIDMLMalformed = errors.New("idml: malformed InDesign Markup Language package")
	ErrIDMLEmpty     = errors.New("idml: no translatable text found")
)

var idmlErrors = ooxmlErrors{
	// An IDML package is never encrypted; an OLE file is simply not one.
	encrypted:   ErrIDMLMalformed,
	tooLarge:    ErrIDMLTooLarge,
	malformed:   ErrIDMLMalformed,
	panicAction: "idml-panic",
}

func recoverIDML(ctx context.Context, op string, err *error) {
	if rec := recover(); rec != nil {
		ooxmlPanicError(ctx, rec, op, idmlErrors, err)
	}
}

var _ SentenceJoiner = IDML{}

func (p IDML) Parse(content []byte) (_ []Segment, err error) {
	defer recoverIDML(context.Background(), "idml", &err)
	_, units, err := p.collect(content)
	if err != nil {
		return nil, err
	}
	var segments []Segment
	for _, u := range units {
		for i, s := range u.unit.sentences() {
			segments = append(segments, Segment{
				Key:      u.unit.sentenceKey(i),
				Text:     s.text,
				RichText: s.rich,
				Position: len(segments),
				Context:  u.unit.context,
			})
		}
	}
	if len(segments) == 0 {
		return nil, ErrIDMLEmpty
	}
	return segments, nil
}

// collect opens the package and returns its paragraphs with text, in
// reading order. Parse, Reconstruct and SentenceBlocks all go through here,
// which keeps their keys in lockstep.
func (p IDML) collect(content []byte) (*idmlPackage, []*idmlPara, error) {
	pkg, err := openIDML(content)
	if err != nil {
		return nil, nil, err
	}
	c := &idmlCollector{pkg: pkg, seg: segmenterOr(p.Segmenter), visited: map[string]bool{}}
	if err := c.run(p.parentPages()); err != nil {
		return nil, nil, err
	}
	return pkg, c.units, nil
}

func (p IDML) Reconstruct(original []byte, translations map[string]string) (_ []byte, err error) {
	defer recoverIDML(context.Background(), "idml reconstruct", &err)
	pkg, units, err := p.collect(original)
	if err != nil {
		return nil, err
	}
	ranges := numberedRanges(translations)
	var groups []*idmlGroup
	for _, u := range units {
		// A run of sentences joined in the editor is one sentence here, over
		// their combined range.
		runs := runsByStart(ranges[u.unit.key], len(u.unit.sentences()))
		sentences, trans, has := u.unit.withRuns(translations, runs)
		if !slices.Contains(has, true) {
			continue
		}
		u.unit.para.sentences, u.trans, u.has = sentences, trans, has
		if !u.group.translated {
			u.group.translated = true
			groups = append(groups, u.group)
		}
	}
	// Each part's translated groups in source order, so an object finds the
	// groups inside it without scanning the others.
	byPart := map[string][]*idmlGroup{}
	for _, g := range groups {
		byPart[g.part] = append(byPart[g.part], g)
	}
	for _, gs := range byPart {
		sort.Slice(gs, func(i, j int) bool { return gs[i].node.outerStart < gs[j].node.outerStart })
	}
	// Inner groups first, so an outer group that copies a table or a
	// footnote copies it translated.
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].depth > groups[j].depth })
	for _, g := range groups {
		src, gs := pkg.docs[g.part].src, byPart[g.part]
		g.rebuilt = g.rebuild(src, func(n *xmlNode) string { return spliceGroups(src, gs, n) })
	}
	changed := make(map[string][]byte, len(byPart))
	for part, gs := range byPart {
		edits := make([]spliceEdit, len(gs))
		for i, g := range gs {
			edits[i] = spliceEdit{rng: TextRange{Start: g.node.outerStart, End: g.node.outerEnd}, text: g.rebuilt}
		}
		// splice skips an edit inside an earlier one: the outer edit
		// already carries it.
		changed[part] = []byte(splice(pkg.docs[part].src, edits))
	}
	return pkg.rewrite(changed)
}

// SentenceBlocks lists the paragraphs that split into sentences.
func (p IDML) SentenceBlocks(original []byte) (_ []SentenceBlock, err error) {
	defer recoverIDML(context.Background(), "idml sentence blocks", &err)
	_, units, err := p.collect(original)
	if err != nil {
		return nil, err
	}
	pu := make([]*pptxUnit, len(units))
	for i, u := range units {
		pu[i] = u.unit
	}
	return unitSentenceBlocks(pu), nil
}

// spliceGroups returns n's source markup with the groups inside it rebuilt.
// gs is sorted by start; the groups inside n are rebuilt already, being
// deeper.
func spliceGroups(src string, gs []*idmlGroup, n *xmlNode) string {
	var inner []spliceEdit
	for i := sort.Search(len(gs), func(i int) bool { return gs[i].node.outerStart >= n.outerStart }); i < len(gs) && gs[i].node.outerStart < n.outerEnd; i++ {
		g := gs[i]
		inner = append(inner, spliceEdit{
			rng:  TextRange{Start: g.node.outerStart - n.outerStart, End: g.node.outerEnd - n.outerStart},
			text: g.rebuilt,
		})
	}
	return splice(src[n.outerStart:n.outerEnd], inner)
}
