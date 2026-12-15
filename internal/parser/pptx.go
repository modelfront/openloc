package parser

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"openloc/internal/logging"
	"openloc/internal/segmentation"
)

// PPTX parses PowerPoint presentations (.pptx).
//
// It translates the text of slides — text boxes and placeholders, tables,
// grouped shapes, SmartArt — the speaker notes, and alt text. Hidden slides
// count like any other. Charts, slide masters and layouts and embedded
// objects are left as they are. Slide comments are not translated; Parse
// reads them into the notes of the segments they are about (pptx_comments.go).
//
// Each paragraph splits into sentences. Export rebuilds a paragraph only
// when one of its sentences has a translation and copies every other part of
// the package byte for byte, so the deck keeps everything this parser does
// not touch. Keys are the part name plus the element path, which are stable
// for the same file.
type PPTX struct {
	// Segmenter splits a paragraph or an alt text into sentences; nil is the
	// conservative built-in set.
	Segmenter *segmentation.Segmenter
}

var (
	ErrPPTXLegacy    = errors.New("pptx: PowerPoint 97-2003 presentations are not supported")
	ErrPPTXEncrypted = errors.New("pptx: password-protected or encrypted presentations are not supported")
	ErrPPTXTooLarge  = errors.New("pptx: presentation is too large when unzipped")
	ErrPPTXMalformed = errors.New("pptx: malformed presentation")
	ErrPPTXEmpty     = errors.New("pptx: no translatable text found")
)

// pptxErrors are the PPTX sentinels for the shared OOXML checks.
var pptxErrors = ooxmlErrors{
	encrypted:   ErrPPTXEncrypted,
	tooLarge:    ErrPPTXTooLarge,
	malformed:   ErrPPTXMalformed,
	panicAction: "pptx-panic",
}

// recoverPPTX turns a panic into an error wrapping ErrPPTXMalformed and
// reports it with ctx's scope. Use it as `defer recoverPPTX(ctx, op, &err)`
// in a function with a named error result.
func recoverPPTX(ctx context.Context, op string, err *error) {
	if rec := recover(); rec != nil {
		ooxmlPanicError(ctx, rec, op, pptxErrors, err)
	}
}

var _ LangAwareReconstructor = PPTX{}

func (p PPTX) Parse(content []byte) (_ []Segment, err error) {
	defer recoverPPTX(context.Background(), "pptx", &err)
	pkg, err := openPPTX(content)
	if err != nil {
		return nil, err
	}
	units, err := collectPPTX(pkg, segmenterOr(p.Segmenter), true)
	if err != nil {
		return nil, err
	}
	var segments []Segment
	for _, u := range units {
		for i, s := range u.sentences() {
			segments = append(segments, Segment{
				Key:      u.sentenceKey(i),
				Text:     s.text,
				RichText: s.rich,
				Position: len(segments),
				Context:  u.context,
				Notes:    u.notes,
			})
		}
	}
	if len(segments) == 0 {
		return nil, ErrPPTXEmpty
	}
	return segments, nil
}

// Reconstruct writes translations without knowing the job's languages, so
// run languages stay as they are. The export uses ReconstructForLang.
func (p PPTX) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	out, _, err := p.reconstruct(context.Background(), original, translations, ExportLangs{})
	return out, err
}

// ReconstructForLang writes translations and marks translated text that was
// in the source language with the target language.
func (p PPTX) ReconstructForLang(ctx context.Context, original []byte, translations map[string]string, langs ExportLangs) ([]byte, error) {
	out, unmirrored, err := p.reconstruct(ctx, original, translations, langs)
	if err == nil && unmirrored > 0 {
		logging.Warn(ctx, nil, "SmartArt drawing paragraphs kept their source text", "pptx-smartart-unmirrored",
			slog.Int("paragraphs", unmirrored))
	}
	return out, err
}

// reconstruct rebuilds the deck. unmirrored counts the SmartArt drawing
// paragraphs of translated diagrams that keep their source text.
func (p PPTX) reconstruct(ctx context.Context, original []byte, translations map[string]string, langs ExportLangs) (_ []byte, unmirrored int, err error) {
	defer recoverPPTX(ctx, "pptx reconstruct", &err)
	pkg, err := openPPTX(original)
	if err != nil {
		return nil, 0, err
	}
	units, err := collectPPTX(pkg, segmenterOr(p.Segmenter), false)
	if err != nil {
		return nil, 0, err
	}

	edits := map[string][]spliceEdit{}
	ranges := numberedRanges(translations)
	for _, u := range units {
		// A run of sentences joined in the editor is one sentence here, over
		// their combined range.
		runs := runsByStart(ranges[u.key], len(u.sentences()))
		sentences, trans, has := u.withRuns(translations, runs)
		if !slices.Contains(has, true) {
			continue
		}
		if u.alt != nil {
			u.alt.sentences = sentences
			edits[u.part] = append(edits[u.part], spliceEdit{rng: u.alt.valueRange, text: u.alt.rebuild(trans, has)})
			continue
		}
		u.para.sentences = sentences
		edits[u.part] = append(edits[u.part], paragraphEdit(u.para, trans, has, langs))
		for _, m := range u.mirrors {
			if len(runs) > 0 {
				m.para.sentences = mirrorRuns(m.para, runs)
			}
			edits[m.part] = append(edits[m.part], paragraphEdit(m.para, trans, has, langs))
		}
		unmirrored += u.unmirrored
	}

	changed := make(map[string][]byte, len(edits))
	for part, e := range edits {
		changed[part] = []byte(splice(pkg.docs[part].src, e))
	}
	out, err := pkg.rewrite(changed)
	if err != nil {
		return nil, 0, err
	}
	return out, unmirrored, nil
}

func paragraphEdit(p *pptxParagraph, trans []string, has []bool, langs ExportLangs) spliceEdit {
	return spliceEdit{
		rng:  TextRange{Start: p.node.outerStart, End: p.node.outerEnd},
		text: p.rebuild(trans, has, langs),
	}
}
